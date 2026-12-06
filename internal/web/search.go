package web

import (
	"net/http"
	"strings"

	"github.com/karatekaneen/shoppr/internal/fuzzy"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

// searchLimit is how many results a search shows.
const searchLimit = 20

// search finds lists, tasks, items and staples in a household by a fuzzy
// match on their names. Everything is matched here, so the browser only
// receives the best results.
func (s *Server) search(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	v := views.SearchView{Household: h, Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if len([]rune(v.Query)) > 100 {
		v.Query = string([]rune(v.Query)[:100])
	}
	if v.Query != "" {
		entries, err := s.store.SearchEntries(r.Context(), h.ID)
		if err != nil {
			return err
		}
		for _, m := range fuzzy.Search(v.Query, entries, func(e store.SearchEntry) string { return e.Name }, searchLimit) {
			v.Results = append(v.Results, views.SearchResult{Entry: m.Item, Segments: fuzzy.Segments(m.Item.Name, m.Indices)})
		}
	}
	if isHTMX(r) && !isBoosted(r) {
		return s.render(w, r, http.StatusOK, views.SearchResults(v))
	}
	return s.render(w, r, http.StatusOK, views.SearchPage(s.page(r, u, "Sök"), v))
}
