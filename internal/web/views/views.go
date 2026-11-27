// Package views contains the templ components that make up the user interface.
//
// Run `go generate ./...` after changing a .templ file.
package views

//go:generate go tool templ generate

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

// Page holds what the layout needs on every page.
type Page struct {
	User         store.User
	Title        string
	AssetVersion string
}

// ItemsView is the data of the polled item list on a list page.
type ItemsView struct {
	List    store.List
	Trip    store.Trip
	Items   []store.Item
	Staples []store.Staple
	// OnList holds the ids of staples that are already on the trip, unchecked.
	OnList map[int64]bool
}

// UndoView is the data of the undo toast shown after checking off an item.
type UndoView struct {
	ListID int64
	Item   store.Item
}

// StapleReturn is the page to go back to after adding a staple.
type StapleReturn string

const (
	ReturnSettings StapleReturn = "settings"
	ReturnHistory  StapleReturn = "history"
)

type locationKey struct{}

// WithLocation returns a context whose times are shown in loc.
func WithLocation(ctx context.Context, loc *time.Location) context.Context {
	return context.WithValue(ctx, locationKey{}, loc)
}

func location(ctx context.Context) *time.Location {
	if loc, ok := ctx.Value(locationKey{}).(*time.Location); ok {
		return loc
	}
	return time.Local
}

// Swedish names, since the user interface is in Swedish.
var (
	weekdays = [...]string{"sön", "mån", "tis", "ons", "tor", "fre", "lör"}
	months   = [...]string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"}
)

// date formats a time as e.g. "mån 3 feb".
func date(ctx context.Context, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(location(ctx))
	return fmt.Sprintf("%s %d %s", weekdays[t.Weekday()], t.Day(), months[t.Month()-1])
}

// clock formats the time of day as e.g. "14:05".
func clock(ctx context.Context, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(location(ctx)).Format("15:04")
}

func isoTime(t time.Time) string { return t.Format(time.RFC3339) }

// minutes formats the duration between two times as whole minutes.
func minutes(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d min", int(math.Round(to.Sub(from).Minutes())))
}

// days formats a duration as a number of days, e.g. "4,5 dagar".
func days(d time.Duration) string {
	if d <= 0 {
		return "–"
	}
	n := d.Hours() / 24
	if n < 1 {
		return "< 1 dag"
	}
	s := strings.TrimSuffix(strings.Replace(fmt.Sprintf("%.1f", n), ".", ",", 1), ",0")
	if s == "1" {
		return "1 dag"
	}
	return s + " dagar"
}

func itemCount(n int) string {
	if n == 1 {
		return "1 vara"
	}
	return fmt.Sprintf("%d varor", n)
}

// ListURL returns the path of a list, optionally followed by sub paths.
func ListURL(listID int64, parts ...any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "/lists/%d", listID)
	for _, p := range parts {
		fmt.Fprintf(&b, "/%v", p)
	}
	return b.String()
}

func asset(page Page, name string) string {
	return "/static/" + name + "?v=" + page.AssetVersion
}
