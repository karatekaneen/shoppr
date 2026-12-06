package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/karatekaneen/shoppr/internal/insights"
	"github.com/karatekaneen/shoppr/internal/money"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

func (s *Server) home(w http.ResponseWriter, r *http.Request, u store.User) error {
	ctx := r.Context()
	h, err := s.store.CurrentHousehold(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		// Without a household there is nothing to show but how to get one.
		return s.householdsPage(w, r, u)
	}
	if err != nil {
		return err
	}
	view := views.HomeView{HouseholdLists: views.HouseholdLists{Household: h}}
	if view.Invitations, err = s.store.PendingInvitations(ctx, u.ID); err != nil {
		return err
	}
	if view.MyTasks, err = s.myTasks(r, u, h.ID); err != nil {
		return err
	}
	if view.Lists, err = s.store.ListOverviews(ctx, h.ID); err != nil {
		return err
	}
	if view.Todos, err = s.todoOverviews(r, h.ID); err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.HomePage(s.page(r, u, h.Name), view))
}

func listURL(listID int64) string { return views.ListURL(listID) }

// listFromPath loads the list named by the {list} path value, provided it
// belongs to an active household the user is a member of.
func (s *Server) listFromPath(r *http.Request, u store.User) (store.List, store.Household, error) {
	id, err := pathID(r, "list")
	if err != nil {
		return store.List{}, store.Household{}, err
	}
	return s.store.ListForUser(r.Context(), u.ID, id)
}

// listPage returns the layout data for a page that belongs to a list.
func (s *Server) listPage(r *http.Request, u store.User, h store.Household, title string) views.Page {
	p := s.page(r, u, title)
	p.Household = h
	return p
}

func (s *Server) loadItemsView(r *http.Request, u store.User, l store.List) (views.ItemsView, error) {
	ctx := r.Context()
	trip, err := s.store.CurrentTrip(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	items, err := s.store.Items(ctx, l.HouseholdID, trip.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	staples, err := s.store.Staples(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	order, err := s.store.LearnStoreOrder(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return views.ItemsView{}, err
	}
	sorted := sortByStoreOrder(items, order)
	lists, err := s.store.Lists(ctx, l.HouseholdID)
	if err != nil {
		return views.ItemsView{}, err
	}
	targets := slices.DeleteFunc(lists, func(other store.List) bool { return other.ID == l.ID })

	var due map[int64]bool
	if trip.Status == store.TripPlanned && len(staples) > 0 {
		stats, err := s.store.ItemStats(ctx, l.HouseholdID, l.ID)
		if err != nil {
			return views.ItemsView{}, err
		}
		due = insights.DueStaples(staples, stats, time.Now())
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
	return views.ItemsView{
		List: l, Trip: trip, Items: items, Staples: staples, OnList: onList,
		Due: due, StoreOrder: sorted, MoveTargets: targets,
	}, nil
}

// sortByStoreOrder sorts unchecked items by the learned store order: known
// items in the order they are usually picked up, then new items in the order
// they were added. Checked items keep their place at the end. It reports
// whether any unchecked item had a known place.
func sortByStoreOrder(items []store.Item, order store.StoreOrder) bool {
	var names []string
	for _, it := range items {
		if !it.Checked {
			names = append(names, it.Name)
		}
	}
	rank := order.Rank(names)
	if len(rank) == 0 {
		return false
	}
	slices.SortStableFunc(items, func(a, b store.Item) int {
		if a.Checked != b.Checked {
			if a.Checked {
				return 1
			}
			return -1
		}
		if a.Checked {
			return 0
		}
		ra, okA := rank[store.NormalizeName(a.Name)]
		rb, okB := rank[store.NormalizeName(b.Name)]
		switch {
		case okA && okB:
			return cmp.Compare(ra, rb)
		case okA:
			return -1
		case okB:
			return 1
		}
		return 0
	})
	return true
}

func (s *Server) listView(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	view, err := s.loadItemsView(r, u, l)
	if err != nil {
		return err
	}
	names, err := s.store.KnownItemNames(r.Context(), l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	if view.TodoLists, err = s.store.TodoLists(r.Context(), l.HouseholdID); err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.ListPage(s.listPage(r, u, h, l.Name), view, names))
}

// renderItems tells other browsers showing the list that it changed and
// responds with the items partial, followed by an out-of-band toast. A nil
// toast clears the previous one.
func (s *Server) renderItems(w http.ResponseWriter, r *http.Request, u store.User, l store.List, toast templ.Component) error {
	s.events.publish(listTopic(l.ID))
	view, err := s.loadItemsView(r, u, l)
	if err != nil {
		return err
	}
	if !isHTMX(r) {
		redirect(w, r, listURL(l.ID))
		return nil
	}
	if toast == nil {
		toast = views.Toast(nil)
	}
	return s.render(w, r, http.StatusOK, views.Items(view), toast)
}

func isConflict(err error) bool { return errors.Is(err, store.ErrConflict) }

// itemsPartial serves the polled item list. If the trip has been started,
// stopped or replaced since the page was rendered, the page is reloaded so
// that the trip controls are up to date.
func (s *Server) itemsPartial(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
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
	return s.render(w, r, http.StatusOK, views.Items(view))
}

func (s *Server) addItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if _, err := s.store.AddItem(r.Context(), l.HouseholdID, l.ID, r.FormValue("name"), r.FormValue("quantity"), u.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

func (s *Server) addStapleItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	stapleID, err := pathID(r, "staple")
	if err != nil {
		return err
	}
	if _, err := s.store.AddStapleItem(r.Context(), l.HouseholdID, l.ID, stapleID, u.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

// itemFromPath loads the list and item named by the path.
func (s *Server) itemFromPath(r *http.Request, u store.User) (store.List, store.Item, error) {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return store.List{}, store.Item{}, err
	}
	itemID, err := pathID(r, "item")
	if err != nil {
		return store.List{}, store.Item{}, err
	}
	it, err := s.store.Item(r.Context(), l.HouseholdID, l.ID, itemID)
	return l, it, err
}

// checkItem checks an item off. Checking and unchecking are separate,
// idempotent requests so that a browser can safely replay them after being
// offline.
func (s *Server) checkItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.SetItemChecked(r.Context(), l.HouseholdID, l.ID, it.ID, true); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, views.Toast(views.UndoCheck(l.ID, it)))
}

func (s *Server) moveItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	targetID, err := pathID(r, "target")
	if err != nil {
		return err
	}
	// The store only moves within the list's household.
	if _, err := s.store.MoveItem(r.Context(), l.HouseholdID, l.ID, it.ID, targetID); err != nil {
		return err
	}
	target, err := s.store.List(r.Context(), l.HouseholdID, targetID)
	if err != nil {
		return err
	}
	s.events.publish(listTopic(target.ID))
	return s.renderItems(w, r, u, l, views.Toast(views.Moved(it, target)))
}

func (s *Server) uncheckItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.SetItemChecked(r.Context(), l.HouseholdID, l.ID, it.ID, false); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, nil)
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, it, err := s.itemFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteItem(r.Context(), l.HouseholdID, l.ID, it.ID); err != nil {
		return err
	}
	return s.renderItems(w, r, u, l, views.Toast(views.UndoDelete(l.ID, it)))
}

func (s *Server) startTrip(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	// Starting twice (e.g. both pressing at once) is harmless; just show the list.
	if _, err := s.store.StartTrip(r.Context(), l.HouseholdID, l.ID); err != nil && !isConflict(err) {
		return err
	}
	s.events.publish(listTopic(l.ID))
	redirect(w, r, listURL(l.ID))
	return nil
}

func (s *Server) stopTrip(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	cost, err := parseCost(r.FormValue("cost"))
	if err != nil {
		return err
	}
	if _, err := s.store.StopTrip(r.Context(), l.HouseholdID, l.ID, cost); err != nil && !isConflict(err) {
		return err
	}
	s.events.publish(listTopic(l.ID))
	// Shopping is done, so "Handla på" this list is too.
	todos, err := s.store.CompleteShoppingTasks(r.Context(), l.HouseholdID, l.ID, u.ID, s.today())
	if err != nil {
		return err
	}
	for _, id := range todos {
		s.events.publish(todoTopic(id))
	}
	redirect(w, r, listURL(l.ID))
	return nil
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	staples, err := s.store.Staples(r.Context(), l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.SettingsPage(s.listPage(r, u, h, "Inställningar för "+l.Name), l, staples))
}

func (s *Server) renameList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.RenameList(r.Context(), l.HouseholdID, l.ID, r.FormValue("name")); err != nil {
		return err
	}
	s.events.publish(listTopic(l.ID))
	redirect(w, r, listURL(l.ID)+"/settings")
	return nil
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteList(r.Context(), l.HouseholdID, l.ID); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "list deleted", "list_id", l.ID, "user_id", u.ID)
	s.events.publish(listTopic(l.ID))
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
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.AddStaple(r.Context(), l.HouseholdID, l.ID, r.FormValue("name")); err != nil {
		return err
	}
	s.events.publish(listTopic(l.ID))
	redirect(w, r, stapleReturnURL(r, l.ID))
	return nil
}

func (s *Server) deleteStaple(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	stapleID, err := pathID(r, "staple")
	if err != nil {
		return err
	}
	if err := s.store.DeleteStaple(r.Context(), l.HouseholdID, l.ID, stapleID); err != nil {
		return err
	}
	s.events.publish(listTopic(l.ID))
	redirect(w, r, stapleReturnURL(r, l.ID))
	return nil
}

func (s *Server) historyPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	trips, err := s.store.FinishedTrips(r.Context(), l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.HistoryPage(s.listPage(r, u, h, "Historik för "+l.Name), l, trips))
}

func (s *Server) statsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	ctx := r.Context()
	trips, err := s.store.FinishedTrips(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	items, err := s.store.ItemStats(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	suggestions, err := s.store.StapleSuggestions(ctx, l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	summary := insights.Summarize(trips, s.cfg.Location, time.Now())
	page := s.listPage(r, u, h, "Statistik för "+l.Name)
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
	l, _, err := s.listFromPath(r, u)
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
	if err := s.store.SetTripCost(r.Context(), l.HouseholdID, l.ID, tripID, cost); err != nil {
		return err
	}
	redirect(w, r, views.ListURL(l.ID, "history", tripID))
	return nil
}

func (s *Server) tripPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	tripID, err := pathID(r, "trip")
	if err != nil {
		return err
	}
	trip, err := s.store.Trip(r.Context(), l.HouseholdID, l.ID, tripID)
	if err != nil {
		return err
	}
	if trip.Status != store.TripFinished {
		redirect(w, r, listURL(l.ID))
		return nil
	}
	items, err := s.store.Items(r.Context(), l.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.TripPage(s.listPage(r, u, h, l.Name), l, trip, items))
}
