package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/matryer/is"
)

func TestSearch(t *testing.T) {
	is := is.New(t)
	app := newTodoApp(t)
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Havremjölk"}})
	app.post("/lists/1/staples", url.Values{"name": {"Mjölk"}})
	app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Ring rörmokaren"}})

	home := app.get("/").body
	is.True(strings.Contains(home, `href="/households/1/search"`))

	page := app.get("/households/1/search").body
	is.True(strings.Contains(page, `hx-get="/households/1/search"`))
	is.True(strings.Contains(page, "hmj")) // the hint

	// While typing, only the results come back, best first.
	resp := app.htmx(http.MethodGet, "/households/1/search?q=mjlk", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.HasPrefix(resp.body, `<section id="search-results"`))
	mjolk, havre := strings.Index(resp.body, "Standardvara på ICA"), strings.Index(resp.body, "På ICA")
	is.True(mjolk >= 0 && havre >= 0 && mjolk < havre)
	is.True(strings.Contains(resp.body, `<mark>Mj</mark>ö<mark>lk</mark>`))

	resp = app.htmx(http.MethodGet, "/households/1/search?q=rrmk", nil)
	is.True(strings.Contains(resp.body, `href="/todos/1/tasks/1"`))
	is.True(strings.Contains(resp.body, "Uppgift i Hemmet"))

	resp = app.htmx(http.MethodGet, "/households/1/search?q=zzz", nil)
	is.True(strings.Contains(resp.body, "Inget hittades"))

	// A full page load keeps the query, e.g. after a reload.
	page = app.get("/households/1/search?q=ica").body
	is.True(strings.Contains(page, `value="ica"`))
	is.True(strings.Contains(page, `href="/lists/1"`))
}
