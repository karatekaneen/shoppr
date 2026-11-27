package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/matryer/is"
)

// hh is the household newStore creates; it is the first one in a fresh database.
const hh int64 = 1

// clock is a controllable time source.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{t: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)} }
func ctx(t *testing.T) context.Context   { return t.Context() }
func names(items []store.Item) (out []string) {
	return mapSlice(items, func(i store.Item) string { return i.Name })
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

func newStore(t *testing.T) (*store.Store, *clock) {
	t.Helper()
	c := newClock()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"), store.WithClock(c.now))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	owner, err := s.UpsertUser(t.Context(), "owner@example.com", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.CreateHousehold(t.Context(), owner.ID, "Hemmet")
	if err != nil || h.ID != hh {
		t.Fatalf("create household: %v (id %d)", err, h.ID)
	}
	return s, c
}

func newUser(t *testing.T, s *store.Store, email string) store.User {
	t.Helper()
	u, err := s.UpsertUser(ctx(t), email, "")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func currentItems(t *testing.T, s *store.Store, listID int64) []store.Item {
	t.Helper()
	trip, err := s.CurrentTrip(ctx(t), hh, listID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := s.Items(ctx(t), hh, trip.ID)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestOpenIsIdempotent(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "test.db")

	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	u, err := s.UpsertUser(ctx(t), "anna@example.com", "")
	is.NoErr(err)
	h, err := s.CreateHousehold(ctx(t), u.ID, "Hemmet")
	is.NoErr(err)
	_, err = s.CreateList(ctx(t), h.ID, "ICA")
	is.NoErr(err)
	is.NoErr(s.Close())

	s, err = store.Open(ctx(t), path)
	is.NoErr(err)
	defer s.Close()
	lists, err := s.Lists(ctx(t), h.ID)
	is.NoErr(err)
	is.Equal(len(lists), 1)
}

func TestUpsertUser(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)

	u, err := s.UpsertUser(ctx(t), " Anna@Example.com ", "Anna")
	is.NoErr(err)
	is.Equal(u.Email, "anna@example.com")
	is.Equal(u.Name, "Anna")

	again, err := s.UpsertUser(ctx(t), "anna@example.com", "Anna Svensson")
	is.NoErr(err)
	is.Equal(again.ID, u.ID)
	is.Equal(again.Name, "Anna Svensson")

	noName, err := s.UpsertUser(ctx(t), "bob@example.com", "")
	is.NoErr(err)
	is.Equal(noName.Name, "bob")
}

func TestSessions(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	u := newUser(t, s, "anna@example.com")

	is.NoErr(s.CreateSession(ctx(t), "hash", u.ID, c.now().Add(time.Hour)))
	got, err := s.SessionUser(ctx(t), "hash")
	is.NoErr(err)
	is.Equal(got, u)

	c.advance(2 * time.Hour)
	_, err = s.SessionUser(ctx(t), "hash")
	is.Equal(err, store.ErrNotFound) // expired session

	n, err := s.DeleteExpiredSessions(ctx(t))
	is.NoErr(err)
	is.Equal(n, int64(1))

	is.NoErr(s.CreateSession(ctx(t), "other", u.ID, c.now().Add(time.Hour)))
	is.NoErr(s.DeleteSession(ctx(t), "other"))
	_, err = s.SessionUser(ctx(t), "other")
	is.Equal(err, store.ErrNotFound)
}

func TestListCRUD(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)

	_, err := s.CreateList(ctx(t), hh, "   ")
	is.True(err != nil) // blank name is rejected

	l, err := s.CreateList(ctx(t), hh, "  Willys  ")
	is.NoErr(err)
	is.Equal(l.Name, "Willys")

	trip, err := s.CurrentTrip(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(trip.Status, store.TripPlanned) // a new list starts with a planned trip

	is.NoErr(s.RenameList(ctx(t), hh, l.ID, "ICA"))
	got, err := s.List(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(got.Name, "ICA")

	is.NoErr(s.DeleteList(ctx(t), hh, l.ID))
	_, err = s.List(ctx(t), hh, l.ID)
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.DeleteList(ctx(t), hh, l.ID), store.ErrNotFound)
}

func TestAddItemMergesDuplicates(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	u := newUser(t, s, "anna@example.com")
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	first, err := s.AddItem(ctx(t), hh, l.ID, "Ägg", "", u.ID)
	is.NoErr(err)
	second, err := s.AddItem(ctx(t), hh, l.ID, "ägg", "12 st", u.ID)
	is.NoErr(err)
	is.Equal(first, second) // same name, any case, is the same item

	items := currentItems(t, s, l.ID)
	is.Equal(len(items), 1)
	is.Equal(items[0].Quantity, "12 st")
	is.Equal(items[0].AddedByName, "anna")

	_, err = s.AddItem(ctx(t), hh, l.ID, "", "", u.ID)
	is.True(err != nil) // name is required
}

func TestTripLifecycle(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	u := newUser(t, s, "anna@example.com")
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	milk, err := s.AddItem(ctx(t), hh, l.ID, "Mjölk", "", u.ID)
	is.NoErr(err)
	_, err = s.AddItem(ctx(t), hh, l.ID, "Bröd", "", u.ID)
	is.NoErr(err)

	_, err = s.StopTrip(ctx(t), hh, l.ID, nil)
	is.True(err != nil) // cannot stop a trip that has not started

	c.advance(time.Hour)
	started, err := s.StartTrip(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(started.Status, store.TripActive)
	is.Equal(started.StartedAt, c.now())

	_, err = s.StartTrip(ctx(t), hh, l.ID)
	is.True(err != nil) // cannot start twice

	// Items added during an active trip go to the active trip.
	_, err = s.AddItem(ctx(t), hh, l.ID, "Smör", "", u.ID)
	is.NoErr(err)

	is.NoErr(s.SetItemChecked(ctx(t), hh, l.ID, milk, true))
	items := currentItems(t, s, l.ID)
	is.Equal(names(items), []string{"Bröd", "Smör", "Mjölk"}) // checked items last

	c.advance(30 * time.Minute)
	next, err := s.StopTrip(ctx(t), hh, l.ID, nil)
	is.NoErr(err)
	is.Equal(next.Status, store.TripPlanned)
	is.True(next.ID != started.ID)

	// Unchecked items move to the next trip.
	is.Equal(names(currentItems(t, s, l.ID)), []string{"Bröd", "Smör"})

	// The finished trip keeps what was bought.
	history, err := s.FinishedTrips(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(history), 1)
	is.Equal(history[0].ID, started.ID)
	is.Equal(history[0].ItemCount, 1)
	is.Equal(history[0].EndedAt, c.now())
	bought, err := s.Items(ctx(t), hh, started.ID)
	is.NoErr(err)
	is.Equal(names(bought), []string{"Mjölk"})

	// Items on finished trips can no longer be changed.
	is.Equal(s.SetItemChecked(ctx(t), hh, l.ID, milk, false), store.ErrNotFound)
}

func TestUncheckAndDelete(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	id, err := s.AddItem(ctx(t), hh, l.ID, "Kaffe", "", 0)
	is.NoErr(err)

	is.NoErr(s.SetItemChecked(ctx(t), hh, l.ID, id, true))
	it, err := s.Item(ctx(t), hh, l.ID, id)
	is.NoErr(err)
	is.True(it.Checked)
	is.True(!it.CheckedAt.IsZero())

	is.NoErr(s.SetItemChecked(ctx(t), hh, l.ID, id, false))
	it, err = s.Item(ctx(t), hh, l.ID, id)
	is.NoErr(err)
	is.True(!it.Checked)
	is.True(it.CheckedAt.IsZero())

	is.NoErr(s.DeleteItem(ctx(t), hh, l.ID, id))
	is.Equal(len(currentItems(t, s, l.ID)), 0)
}

func TestStaples(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "Mjölk"))
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "MJÖLK")) // duplicate is ignored
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "Kaffe"))

	staples, err := s.Staples(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(mapSlice(staples, func(s store.Staple) string { return s.Name }), []string{"Kaffe", "Mjölk"})

	// Staples are not added to the trip automatically.
	is.Equal(len(currentItems(t, s, l.ID)), 0)

	_, err = s.AddStapleItem(ctx(t), hh, l.ID, staples[0].ID, 0)
	is.NoErr(err)
	is.Equal(names(currentItems(t, s, l.ID)), []string{"Kaffe"})

	is.NoErr(s.DeleteStaple(ctx(t), hh, l.ID, staples[0].ID))
	staples, err = s.Staples(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(staples), 1)
}

func TestHouseholdIsolation(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	neighbour := newUser(t, s, "neighbour@example.com")
	otherHousehold, err := s.CreateHousehold(ctx(t), neighbour.ID, "Neighbours")
	is.NoErr(err)
	other := otherHousehold.ID

	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	id, err := s.AddItem(ctx(t), hh, l.ID, "Kaffe", "", 0)
	is.NoErr(err)
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "Mjölk"))

	lists, err := s.Lists(ctx(t), other)
	is.NoErr(err)
	is.Equal(len(lists), 0)

	_, err = s.List(ctx(t), other, l.ID)
	is.Equal(err, store.ErrNotFound)
	_, err = s.CurrentTrip(ctx(t), other, l.ID)
	is.Equal(err, store.ErrNotFound)
	_, err = s.AddItem(ctx(t), other, l.ID, "Smör", "", 0)
	is.True(err != nil)
	is.Equal(s.SetItemChecked(ctx(t), other, l.ID, id, true), store.ErrNotFound)
	is.Equal(s.DeleteItem(ctx(t), other, l.ID, id), store.ErrNotFound)
	is.Equal(s.RenameList(ctx(t), other, l.ID, "Hacked"), store.ErrNotFound)
	is.Equal(s.DeleteList(ctx(t), other, l.ID), store.ErrNotFound)
	is.Equal(s.AddStaple(ctx(t), other, l.ID, "Te"), store.ErrNotFound)

	staples, err := s.Staples(ctx(t), other, l.ID)
	is.NoErr(err)
	is.Equal(len(staples), 0)

	// And the other way around.
	theirs, err := s.CreateList(ctx(t), other, "Theirs")
	is.NoErr(err)
	lists, err = s.Lists(ctx(t), hh)
	is.NoErr(err)
	is.Equal(len(lists), 1)
	_, err = s.List(ctx(t), hh, theirs.ID)
	is.Equal(err, store.ErrNotFound)
}

// shop runs a full trip where every given item is bought.
func shop(t *testing.T, s *store.Store, c *clock, listID int64, items ...string) {
	t.Helper()
	is := is.New(t)
	for _, name := range items {
		id, err := s.AddItem(ctx(t), hh, listID, name, "", 0)
		is.NoErr(err)
		is.NoErr(s.SetItemChecked(ctx(t), hh, listID, id, true))
	}
	_, err := s.StartTrip(ctx(t), hh, listID)
	is.NoErr(err)
	c.advance(24 * time.Hour)
	_, err = s.StopTrip(ctx(t), hh, listID, nil)
	is.NoErr(err)
}

func TestItemStats(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	shop(t, s, c, l.ID, "Mjölk", "Bröd")
	shop(t, s, c, l.ID, "mjölk")
	c.advance(24 * time.Hour)
	shop(t, s, c, l.ID, "Mjölk", "Ost")

	stats, err := s.ItemStats(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(stats), 3)
	is.Equal(stats[0].Name, "Mjölk")
	is.Equal(stats[0].Count, 3)
	is.Equal(stats[0].AvgInterval, 36*time.Hour) // bought after 1, 2 and 4 days
	is.Equal(stats[0].LastBought, c.now())
	is.Equal(stats[1].Name, "Ost") // ties are ordered by most recent purchase
	is.Equal(stats[1].AvgInterval, time.Duration(0))
}

func TestStapleSuggestions(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	shop(t, s, c, l.ID, "Mjölk", "Kaffe", "Ost")
	shop(t, s, c, l.ID, "Mjölk", "Kaffe")

	suggestions, err := s.StapleSuggestions(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(suggestions), 0) // too few trips to say anything

	shop(t, s, c, l.ID, "Mjölk", "Kaffe", "Bröd")
	shop(t, s, c, l.ID, "Bröd")
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "kaffe"))

	suggestions, err = s.StapleSuggestions(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(mapSlice(suggestions, func(st store.ItemStat) string { return st.Name }), []string{"Mjölk"})
}

func TestKnownItemNames(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	shop(t, s, c, l.ID, "Mjölk", "Bröd")
	shop(t, s, c, l.ID, "mjölk")
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "Kaffe"))
	is.NoErr(s.AddStaple(ctx(t), hh, l.ID, "Bröd"))

	got, err := s.KnownItemNames(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(got), 3)
	is.Equal(got, []string{"mjölk", "Bröd", "Kaffe"}) // most used first, latest spelling wins
}

func TestTripCost(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	_, err = s.StartTrip(ctx(t), hh, l.ID)
	is.NoErr(err)
	negative := int64(-1)
	_, err = s.StopTrip(ctx(t), hh, l.ID, &negative)
	is.True(err != nil) // negative costs are rejected

	cost := int64(123450)
	_, err = s.StopTrip(ctx(t), hh, l.ID, &cost)
	is.NoErr(err)

	trips, err := s.FinishedTrips(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(len(trips), 1)
	is.Equal(*trips[0].Cost, int64(123450))

	changed := int64(99900)
	is.NoErr(s.SetTripCost(ctx(t), hh, l.ID, trips[0].ID, &changed))
	trip, err := s.Trip(ctx(t), hh, l.ID, trips[0].ID)
	is.NoErr(err)
	is.Equal(*trip.Cost, int64(99900))

	is.NoErr(s.SetTripCost(ctx(t), hh, l.ID, trips[0].ID, nil))
	trip, err = s.Trip(ctx(t), hh, l.ID, trips[0].ID)
	is.NoErr(err)
	is.Equal(trip.Cost, nil) // cleared

	// The open trip has no cost yet.
	open, err := s.CurrentTrip(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(s.SetTripCost(ctx(t), hh, l.ID, open.ID, &cost), store.ErrNotFound)
}

func TestListOverviews(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	_, err = s.CreateList(ctx(t), hh, "Apoteket")
	is.NoErr(err)

	for _, n := range []string{"Mjölk", "Bröd", "Ost"} {
		_, err := s.AddItem(ctx(t), hh, ica.ID, n, "", 0)
		is.NoErr(err)
	}
	items := currentItems(t, s, ica.ID)
	is.NoErr(s.SetItemChecked(ctx(t), hh, ica.ID, items[0].ID, true))
	_, err = s.StartTrip(ctx(t), hh, ica.ID)
	is.NoErr(err)

	overviews, err := s.ListOverviews(ctx(t), hh)
	is.NoErr(err)
	is.Equal(len(overviews), 2)
	is.Equal(overviews[0].Name, "Apoteket")
	is.Equal(overviews[0].Status, store.TripPlanned)
	is.Equal(overviews[0].Remaining, 0)
	is.Equal(overviews[1].Name, "ICA")
	is.Equal(overviews[1].Status, store.TripActive)
	is.Equal(overviews[1].Remaining, 2)
}

func TestStoreOrder(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	l, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	// Bananas are always picked up first and milk last, wherever they were
	// written on the list.
	shopInOrder := func(names ...string) {
		ids := map[string]int64{}
		for i := len(names) - 1; i >= 0; i-- { // written in reverse
			id, err := s.AddItem(ctx(t), hh, l.ID, names[i], "", 0)
			is.NoErr(err)
			ids[names[i]] = id
		}
		_, err := s.StartTrip(ctx(t), hh, l.ID)
		is.NoErr(err)
		for _, n := range names {
			c.advance(time.Minute)
			is.NoErr(s.SetItemChecked(ctx(t), hh, l.ID, ids[n], true))
		}
		_, err = s.StopTrip(ctx(t), hh, l.ID, nil)
		is.NoErr(err)
	}
	shopInOrder("Bananer", "Bröd", "Mjölk")
	shopInOrder("Bananer", "Ost", "Mjölk")

	order, err := s.LearnStoreOrder(ctx(t), hh, l.ID)
	is.NoErr(err)
	rank := order.Rank([]string{"Mjölk", "Ost", "bananer", "Bröd", "Kaffe"})
	is.True(rank["bananer"] < rank["bröd"])
	is.True(rank["bröd"] < rank["mjölk"])
	is.True(rank["ost"] < rank["mjölk"])
	_, known := rank["kaffe"]
	is.True(!known)
	is.True(order.Knows("MJÖLK"))

	other, err := s.LearnStoreOrder(ctx(t), 999, l.ID)
	is.NoErr(err)
	is.True(!other.Knows("Mjölk")) // scoped to the household
}

// Small baskets must not outweigh what is seen on trips where items were
// bought together, and items never bought together are placed through the
// items they were bought with.
func TestStoreOrderComparesItemsBoughtTogether(t *testing.T) {
	is := is.New(t)
	order := store.NewStoreOrder([][]string{
		{"Pasta", "Mjölk"},
		{"Pasta", "Mjölk", "Ost"},
		{"Mjölk", "Ägg", "Smör", "Ost"}, // milk first in a basket of dairy
		{"Bröd", "Mjölk"},
		{"Bröd", "Pasta"},
	})
	rank := order.Rank([]string{"Mjölk", "Pasta", "Bröd"})
	is.True(rank["bröd"] < rank["pasta"])
	is.True(rank["pasta"] < rank["mjölk"])

	// Äpplen and Grädde were never bought together, but Bröd links them.
	chain := store.NewStoreOrder([][]string{{"Äpplen", "Bröd"}, {"Bröd", "Grädde"}})
	rank = chain.Rank([]string{"Grädde", "Äpplen"})
	is.True(rank["äpplen"] < rank["grädde"])
}

func TestMoveItem(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	lidl, err := s.CreateList(ctx(t), hh, "Lidl")
	is.NoErr(err)

	milk, err := s.AddItem(ctx(t), hh, ica.ID, "Mjölk", "2 l", 0)
	is.NoErr(err)
	moved, err := s.MoveItem(ctx(t), hh, ica.ID, milk, lidl.ID)
	is.NoErr(err)
	is.Equal(moved, milk)
	is.Equal(len(currentItems(t, s, ica.ID)), 0)
	is.Equal(names(currentItems(t, s, lidl.ID)), []string{"Mjölk"})
	is.Equal(currentItems(t, s, lidl.ID)[0].Quantity, "2 l")

	// Moving onto an item with the same name merges them.
	again, err := s.AddItem(ctx(t), hh, ica.ID, "mjölk", "", 0)
	is.NoErr(err)
	merged, err := s.MoveItem(ctx(t), hh, ica.ID, again, lidl.ID)
	is.NoErr(err)
	is.Equal(merged, milk)
	is.Equal(len(currentItems(t, s, lidl.ID)), 1)
	is.Equal(len(currentItems(t, s, ica.ID)), 0)

	// Checked items, unknown items and the same list cannot be moved.
	bread, err := s.AddItem(ctx(t), hh, ica.ID, "Bröd", "", 0)
	is.NoErr(err)
	is.NoErr(s.SetItemChecked(ctx(t), hh, ica.ID, bread, true))
	_, err = s.MoveItem(ctx(t), hh, ica.ID, bread, lidl.ID)
	is.True(errors.Is(err, store.ErrNotFound))
	_, err = s.MoveItem(ctx(t), hh, ica.ID, 9999, lidl.ID)
	is.True(errors.Is(err, store.ErrNotFound))
	_, err = s.MoveItem(ctx(t), hh, ica.ID, bread, ica.ID)
	is.True(errors.Is(err, store.ErrInvalid))
}

func TestMoveItemStaysInHousehold(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	neighbour := newUser(t, s, "neighbour@example.com")
	theirs, err := s.CreateHousehold(ctx(t), neighbour.ID, "Grannarna")
	is.NoErr(err)
	theirList, err := s.CreateList(ctx(t), theirs.ID, "Grannens")
	is.NoErr(err)

	milk, err := s.AddItem(ctx(t), hh, ica.ID, "Mjölk", "", 0)
	is.NoErr(err)
	_, err = s.MoveItem(ctx(t), hh, ica.ID, milk, theirList.ID)
	is.True(errors.Is(err, store.ErrNotFound)) // cannot move into another household
	_, err = s.MoveItem(ctx(t), theirs.ID, ica.ID, milk, theirList.ID)
	is.True(errors.Is(err, store.ErrNotFound)) // nor pull from one
	is.Equal(len(currentItems(t, s, ica.ID)), 1)
}
