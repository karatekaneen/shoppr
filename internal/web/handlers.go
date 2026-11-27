package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/karatekaneen/shoppr/internal/insights"
	"github.com/karatekaneen/shoppr/internal/money"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

func (s *Server) home(w http.ResponseWriter, r *http.Request, u store.User) error {
	lists, err := s.store.ListOverviews(r.Context(), u.HouseholdID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.HomePage(s.page(u, ""), lists))
}

func (s *Server) createList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.store.CreateList(r.Context(), u.HouseholdID, r.FormValue("name"))
	if err != nil {
		return err
	}
	redirect(w, r, listURL(l.ID))
	return nil
}

func listURL(listID int64) string { return views.ListURL(listID) }

// listFromPath loads the list named by the {list} path value.
func (s *Server) listFromPath(r *http.Request, u store.User) (store.List, error) {
	id, err := pathID(r, "list")
	if err != nil {
		return store.List{}, err
	}
	return s.store.List(r.Context(), u.HouseholdID, id)
}

func (s *Server) loadItemsView(r *http.Request, u store.User, l store.List) (views.ItemsView, error) {
	ctx := r.Context()
	trip, err := s.store.CurrentTrip(ctx, u.HouseholdID, l.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	items, err := s.store.Items(ctx, u.HouseholdID, trip.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	staples, err := s.store.Staples(ctx, u.HouseholdID, l.ID)
	if err != nil {
		return views.ItemsView{}, err
	}

	unchecked := map[string]bool{}
	for _, it := range items {
		if !it.Checked {
			unchecked[store.NormalizeName(it.Name)] = true
		}
	}
	onList := map[int64]bool{}
	for _, st := range staples {
		if unchecked[store.NormalizeName(st.Name)] {
			onList[st.ID] = true
		}
	}
	return views.ItemsView{List: l, Trip: trip, Items: items, Staples: staples, OnList: onList}, nil
}

func (s *Server) listPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	view, err := s.loadItemsView(r, u, l)
	if err != nil {
		return err
	}
	names, err := s.store.KnownItemNames(r.Context(), u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.ListPage(s.page(u, l.Name), view, names))
}

// renderItems responds with the items partial, optionally followed by the
// out-of-band undo toast.
func (s *Server) renderItems(w http.ResponseWriter, r *http.Request, u store.User, l store.List, undo *views.UndoView) error {
	view, err := s.loadItemsView(r, u, l)
	if err != nil {
		return err
	}
	if !isHTMX(r) {
		redirect(w, r, listURL(l.ID))
		return nil
	}
	// Every item change replaces the previous undo toast (nil clears it).
	return s.render(w, r, http.StatusOK, views.Items(view), views.Undo(undo))
}

func isConflict(err error) bool { return errors.Is(err, store.ErrConflict) }

// itemsPartial serves the polled item list. If the trip has been started,
// stopped or replaced since the page was rendered, the page is reloaded so
// that the trip controls are up to date.
func (s *Server) itemsPartial(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if !isHTMX(r) {
		redirect(w, r, listURL(l.ID))
		return nil
	}
	view, err := s.loadItemsView(r, u, l)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	if q.Get("trip") != strconv.FormatInt(view.Trip.ID, 10) || q.Get("status") != string(view.Trip.Status) {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusOK)
		return nil
	}
	w.Header().Set("Cache-Control", "no-store")
	return s.render(w, r, http.StatusOK, views.Items(view))
}

func (s *Server) addItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if _, err := s.store.AddItem(r.Context(), u.HouseholdID, l.ID, r.FormValue("name"), r.FormValue("quantity"), u.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

func (s *Server) addStapleItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	stapleID, err := pathID(r, "staple")
	if err != nil {
		return err
	}
	if _, err := s.store.AddStapleItem(r.Context(), u.HouseholdID, l.ID, stapleID, u.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

// itemFromPath loads the list and item named by the path.
func (s *Server) itemFromPath(r *http.Request, u store.User) (store.List, store.Item, error) {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return store.List{}, store.Item{}, err
	}
	itemID, err := pathID(r, "item")
	if err != nil {
		return store.List{}, store.Item{}, err
	}
	it, err := s.store.Item(r.Context(), u.HouseholdID, l.ID, itemID)
	return l, it, err
}

func (s *Server) toggleItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	checked := !it.Checked
	if err := s.store.SetItemChecked(r.Context(), u.HouseholdID, l.ID, it.ID, checked); err != nil {
		return err
	}
	var undo *views.UndoView
	if checked {
		undo = &views.UndoView{ListID: l.ID, Item: it}
	}
	return s.renderItems(w, r, u, l, undo)
}

func (s *Server) uncheckItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.SetItemChecked(r.Context(), u.HouseholdID, l.ID, it.ID, false); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteItem(r.Context(), u.HouseholdID, l.ID, it.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

func (s *Server) startTrip(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	// Starting twice (e.g. both pressing at once) is harmless; just show the list.
	if _, err := s.store.StartTrip(r.Context(), u.HouseholdID, l.ID); err != nil && !isConflict(err) {
		return err
	}
	redirect(w, r, listURL(l.ID))
	return nil
}

func (s *Server) stopTrip(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	cost, err := parseCost(r.FormValue("cost"))
	if err != nil {
		return err
	}
	if _, err := s.store.StopTrip(r.Context(), u.HouseholdID, l.ID, cost); err != nil && !isConflict(err) {
		return err
	}
	redirect(w, r, listURL(l.ID))
	return nil
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	staples, err := s.store.Staples(r.Context(), u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.SettingsPage(s.page(u, "Inställningar för "+l.Name), l, staples))
}

func (s *Server) renameList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.RenameList(r.Context(), u.HouseholdID, l.ID, r.FormValue("name")); err != nil {
		return err
	}
	redirect(w, r, listURL(l.ID)+"/settings")
	return nil
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteList(r.Context(), u.HouseholdID, l.ID); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "list deleted", "list_id", l.ID, "user_id", u.ID)
	redirect(w, r, "/")
	return nil
}

// stapleReturnURL picks where to go after changing staples. Only known pages
// are allowed so the form value cannot redirect elsewhere.
func stapleReturnURL(r *http.Request, listID int64) string {
	if views.StapleReturn(r.FormValue("return")) == views.ReturnStats {
		return listURL(listID) + "/stats"
	}
	return listURL(listID) + "/settings"
}

func (s *Server) addStaple(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.AddStaple(r.Context(), u.HouseholdID, l.ID, r.FormValue("name")); err != nil {
		return err
	}
	redirect(w, r, stapleReturnURL(r, l.ID))
	return nil
}

func (s *Server) deleteStaple(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	stapleID, err := pathID(r, "staple")
	if err != nil {
		return err
	}
	if err := s.store.DeleteStaple(r.Context(), u.HouseholdID, l.ID, stapleID); err != nil {
		return err
	}
	redirect(w, r, stapleReturnURL(r, l.ID))
	return nil
}

func (s *Server) historyPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	trips, err := s.store.FinishedTrips(r.Context(), u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.HistoryPage(s.page(u, "Historik för "+l.Name), l, trips))
}

func (s *Server) statsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	ctx := r.Context()
	trips, err := s.store.FinishedTrips(ctx, u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	items, err := s.store.ItemStats(ctx, u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	suggestions, err := s.store.StapleSuggestions(ctx, u.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	summary := insights.Summarize(trips, s.cfg.Location, time.Now())
	page := s.page(u, "Statistik för "+l.Name)
	return s.render(w, r, http.StatusOK, views.StatsPage(page, l, summary, items, suggestions))
}

// parseCost reads an optional amount in kronor and returns it in öre.
func parseCost(value string) (*int64, error) {
	ore, ok, err := money.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", store.ErrInvalid, err)
	}
	if !ok {
		return nil, nil
	}
	return &ore, nil
}

func (s *Server) setTripCost(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	tripID, err := pathID(r, "trip")
	if err != nil {
		return err
	}
	cost, err := parseCost(r.FormValue("cost"))
	if err != nil {
		return err
	}
	if err := s.store.SetTripCost(r.Context(), u.HouseholdID, l.ID, tripID, cost); err != nil {
		return err
	}
	redirect(w, r, views.ListURL(l.ID, "history", tripID))
	return nil
}

func (s *Server) tripPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	tripID, err := pathID(r, "trip")
	if err != nil {
		return err
	}
	trip, err := s.store.Trip(r.Context(), u.HouseholdID, l.ID, tripID)
	if err != nil {
		return err
	}
	if trip.Status != store.TripFinished {
		redirect(w, r, listURL(l.ID))
		return nil
	}
	items, err := s.store.Items(r.Context(), u.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.TripPage(s.page(u, l.Name), l, trip, items))
}
