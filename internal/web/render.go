package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

//go:embed templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// pages lists the page templates; each is combined with the layout and partials.
var pages = []string{"home", "list", "settings", "history", "trip", "login", "error"}

// layoutData is available to every page.
type layoutData struct {
	User         store.User
	Title        string
	AssetVersion string
	Page         any
}

type renderer struct {
	pages        map[string]*template.Template
	partialSet   *template.Template
	assetVersion string
}

func newRenderer(loc *time.Location) (*renderer, error) {
	version, err := hashFS(staticFS)
	if err != nil {
		return nil, err
	}

	base, err := template.New("").Funcs(templateFuncs(loc)).ParseFS(templateFS,
		"templates/layout.html", "templates/partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse base templates: %w", err)
	}

	r := &renderer{pages: map[string]*template.Template{}, partialSet: base, assetVersion: version}
	for _, name := range pages {
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := t.ParseFS(templateFS, "templates/"+name+".html"); err != nil {
			return nil, fmt.Errorf("parse page %s: %w", name, err)
		}
		r.pages[name] = t
	}
	return r, nil
}

// page renders a full HTML page.
func (rd *renderer) page(w http.ResponseWriter, status int, name string, data layoutData) error {
	t, ok := rd.pages[name]
	if !ok {
		return fmt.Errorf("unknown page %q", name)
	}
	data.AssetVersion = rd.assetVersion
	return writeTemplate(w, status, t, "layout", data)
}

// fragment is a partial template together with its data.
type fragment struct {
	name string
	data any
}

// partials renders fragments after each other, e.g. a main swap target
// followed by out-of-band swaps.
func (rd *renderer) partials(w http.ResponseWriter, status int, fragments ...fragment) error {
	var buf bytes.Buffer
	for _, f := range fragments {
		if err := rd.partialSet.ExecuteTemplate(&buf, f.name, f.data); err != nil {
			return err
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := buf.WriteTo(w)
	return err
}

// writeTemplate renders into a buffer first so that template errors never
// produce half-written responses.
func writeTemplate(w http.ResponseWriter, status int, t *template.Template, name string, data any) error {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := buf.WriteTo(w)
	return err
}

// hashFS returns a short hash of all files, used to bust caches on deploy.
func hashFS(fsys fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(b))
		h.Write(b)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// staticAssets returns the URL paths of all static files.
func staticAssets() ([]string, error) {
	var assets []string
	err := fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		assets = append(assets, "/"+path.Clean(p))
		return nil
	})
	return assets, err
}

// Swedish names, since the user interface is in Swedish.
var (
	weekdays = [...]string{"sön", "mån", "tis", "ons", "tor", "fre", "lör"}
	months   = [...]string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"}
)

func templateFuncs(loc *time.Location) template.FuncMap {
	return template.FuncMap{
		// date formats a time as e.g. "mån 3 feb".
		"date": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			t = t.In(loc)
			return fmt.Sprintf("%s %d %s", weekdays[t.Weekday()], t.Day(), months[t.Month()-1])
		},
		// clock formats the time of day as e.g. "14:05".
		"clock": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.In(loc).Format("15:04")
		},
		// isoTime formats a time for <time datetime="...">.
		"isoTime": func(t time.Time) string { return t.Format(time.RFC3339) },
		// minutes formats the duration between two times as whole minutes.
		"minutes": func(from, to time.Time) string {
			if from.IsZero() || to.IsZero() {
				return ""
			}
			return fmt.Sprintf("%d min", int(math.Round(to.Sub(from).Minutes())))
		},
		// days formats a duration as a number of days, e.g. "4,5 dagar".
		"days": func(d time.Duration) string {
			if d <= 0 {
				return "–"
			}
			days := d.Hours() / 24
			if days < 1 {
				return "< 1 dag"
			}
			s := strings.Replace(fmt.Sprintf("%.1f", days), ".", ",", 1)
			s = strings.TrimSuffix(s, ",0")
			if s == "1" {
				return "1 dag"
			}
			return s + " dagar"
		},
	}
}
