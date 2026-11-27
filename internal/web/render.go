package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"path"

	"github.com/a-h/templ"

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

//go:embed static
var staticFS embed.FS

// render writes one or more components after each other, e.g. a main swap
// target followed by out-of-band swaps. Components are rendered into a buffer
// first so that a failure never produces a half-written response.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, components ...templ.Component) error {
	ctx := views.WithLocation(r.Context(), s.cfg.Location)
	var buf bytes.Buffer
	for _, c := range components {
		if err := c.Render(ctx, &buf); err != nil {
			return err
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Pages hold private data: browsers must revalidate and shared caches
	// must not store them.
	w.Header().Set("Cache-Control", "private, no-cache")
	w.WriteHeader(status)
	_, err := buf.WriteTo(w)
	return err
}

// page returns the layout data for a page.
func (s *Server) page(u store.User, title string) views.Page {
	return views.Page{User: u, Title: title, AssetVersion: s.assetVersion}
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
