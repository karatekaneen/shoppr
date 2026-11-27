// Command seed fills a new database with demo data for the README
// screenshots: two households, a few weeks of shopping history with costs, a
// pending invitation and fixed session tokens for the demo users.
//
// Usage: go run ./tools/screenshots/seed <database path>
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

// Sessions is the session cookie value of each demo user; capture.cjs uses them.
var sessions = map[string]string{
	"anna@example.com": "demo-anna",
	"erik@example.com": "demo-erik",
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: seed <database path>")
		os.Exit(2)
	}
	if err := seed(context.Background(), os.Args[1]); err != nil {
		slog.Error("seed failed", "err", err)
		os.Exit(1)
	}
}

func seed(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	}
	loc, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		return err
	}
	y, m, d := time.Now().In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	now := today.AddDate(0, 0, -60)

	st, err := store.Open(ctx, path, store.WithClock(func() time.Time { return now }))
	if err != nil {
		return err
	}
	defer st.Close()

	users := map[string]store.User{}
	for _, u := range []struct{ email, name string }{
		{"anna@example.com", "Anna"}, {"erik@example.com", "Erik"}, {"lisa@example.com", "Lisa"},
	} {
		if users[u.email], err = st.UpsertUser(ctx, u.email, u.name); err != nil {
			return err
		}
	}
	anna, erik, lisa := users["anna@example.com"], users["erik@example.com"], users["lisa@example.com"]
	for email, token := range sessions {
		sum := sha256.Sum256([]byte(token))
		if err := st.CreateSession(ctx, hex.EncodeToString(sum[:]), users[email].ID, time.Now().Add(24*time.Hour)); err != nil {
			return err
		}
	}

	home, err := st.CreateHousehold(ctx, anna.ID, "Hemmet")
	if err != nil {
		return err
	}
	if err := join(ctx, st, anna.ID, home.ID, erik.ID); err != nil {
		return err
	}
	cabin, err := st.CreateHousehold(ctx, lisa.ID, "Sommarstugan")
	if err != nil {
		return err
	}
	if err := st.Invite(ctx, lisa.ID, cabin.ID, anna.ID); err != nil {
		return err
	}

	ica, err := st.CreateList(ctx, home.ID, "ICA Kvantum")
	if err != nil {
		return err
	}
	lidl, err := st.CreateList(ctx, home.ID, "Lidl")
	if err != nil {
		return err
	}
	if _, err := st.CreateList(ctx, home.ID, "Apoteket"); err != nil {
		return err
	}
	for _, name := range []string{"Mjölk", "Kaffe", "Bröd", "Smör", "Ägg", "Bananer", "Havregryn"} {
		if err := st.AddStaple(ctx, home.ID, ica.ID, name); err != nil {
			return err
		}
	}
	for _, name := range []string{"Toalettpapper", "Tvättmedel"} {
		if _, err := st.AddItem(ctx, home.ID, lidl.ID, name, "", anna.ID); err != nil {
			return err
		}
	}

	baskets := [][]string{
		{"Mjölk", "Bröd", "Yoghurt", "Kycklingfilé", "Ris", "Gurka"},
		{"Kaffe", "Ägg", "Bananer", "Yoghurt", "Pasta", "Krossade tomater"},
		{"Mjölk", "Smör", "Yoghurt", "Tacoskal", "Köttfärs", "Gräddfil", "Ost", "Salsa", "Sallad"},
		{"Bröd", "Bananer", "Äpplen", "Havremjölk", "Laxfilé", "Potatis"},
		{"Mjölk", "Yoghurt", "Ägg", "Kanelbullar", "Tomater", "Ost"},
		{"Kaffe", "Bröd", "Yoghurt", "Pasta", "Parmesan", "Basilika"},
		{"Mjölk", "Bananer", "Ost", "Toalettpapper", "Diskmedel"},
		{"Mjölk", "Yoghurt", "Smör", "Kycklingfilé", "Paprika", "Lök"},
		{"Mjölk", "Bröd", "Yoghurt", "Ägg"},
		{"Kaffe", "Bananer", "Havregryn", "Yoghurt", "Fiskpinnar", "Potatis", "Ärtor"},
	}
	trips := []struct {
		day     int
		start   string
		minutes int
		costOre int64 // 0 means no cost was entered
	}{
		{2, "17:10", 24, 84250}, {6, "16:45", 31, 61200}, {9, "10:20", 42, 142380},
		{13, "17:35", 19, 52900}, {16, "18:05", 27, 73500}, {20, "11:15", 35, 0},
		{23, "16:55", 22, 48900}, {27, "17:20", 29, 91575}, {30, "12:40", 38, 118000},
		{34, "17:50", 21, 39950}, {37, "09:55", 46, 156420}, {41, "17:05", 26, 70300},
		{44, "16:30", 18, 44800}, {47, "10:45", 33, 102990}, {51, "17:40", 28, 66500},
		{55, "18:15", 25, 81240}, {58, "11:30", 37, 64250},
	}
	shoppers := []int64{anna.ID, erik.ID}
	for i, trip := range trips {
		basket := baskets[i%len(baskets)]
		start, err := time.ParseInLocation("15:04", trip.start, loc)
		if err != nil {
			return err
		}
		at := today.AddDate(0, 0, -60+trip.day).Add(time.Duration(start.Hour())*time.Hour + time.Duration(start.Minute())*time.Minute)
		now = at.Add(-20 * time.Hour)
		ids := map[string]int64{}
		for j, name := range basket {
			now = now.Add(time.Hour)
			quantity := ""
			if j == 3 {
				quantity = "2"
			}
			id, err := st.AddItem(ctx, home.ID, ica.ID, name, quantity, shoppers[(i+j)%2])
			if err != nil {
				return err
			}
			ids[name] = id
		}
		now = at
		if _, err := st.StartTrip(ctx, home.ID, ica.ID); err != nil {
			return err
		}
		// Items are picked up in the order of the aisles, whatever order they
		// were written in, which is what the app learns as the store order.
		step := time.Duration(trip.minutes) * time.Minute / time.Duration(len(basket)+1)
		for _, name := range inAisleOrder(basket) {
			now = now.Add(step)
			if err := st.SetItemChecked(ctx, home.ID, ica.ID, ids[name], true); err != nil {
				return err
			}
		}
		now = at.Add(time.Duration(trip.minutes) * time.Minute)
		var cost *int64
		if trip.costOre > 0 {
			cost = &trip.costOre
		}
		if _, err := st.StopTrip(ctx, home.ID, ica.ID, cost); err != nil {
			return err
		}
	}

	// The list being written right now.
	now = time.Now().Add(-3 * time.Hour)
	for i, item := range []struct{ name, quantity string }{
		{"Mjölk", ""}, {"Pasta", ""}, {"Krossade tomater", "2 pkt"}, {"Parmesan", ""},
		{"Basilika", ""}, {"Bananer", "6 st"}, {"Diskmedel", ""},
	} {
		now = now.Add(7 * time.Minute)
		if _, err := st.AddItem(ctx, home.ID, ica.ID, item.name, item.quantity, shoppers[i%2]); err != nil {
			return err
		}
	}
	return nil
}

// aisles is the order of things in the demo store: fruit and vegetables by
// the entrance, then bread, dry goods, meat and fish, dairy, and household
// goods by the checkout.
var aisles = []string{
	"Bananer", "Äpplen", "Gurka", "Tomater", "Sallad", "Paprika", "Lök", "Potatis", "Basilika",
	"Bröd", "Kanelbullar", "Havregryn", "Kaffe", "Pasta", "Ris", "Krossade tomater", "Tacoskal", "Salsa",
	"Kycklingfilé", "Köttfärs", "Laxfilé", "Fiskpinnar", "Ärtor",
	"Mjölk", "Havremjölk", "Yoghurt", "Gräddfil", "Smör", "Ost", "Parmesan", "Ägg",
	"Toalettpapper", "Diskmedel",
}

func inAisleOrder(names []string) []string {
	position := map[string]int{}
	for i, name := range aisles {
		position[name] = i
	}
	sorted := slices.Clone(names)
	slices.SortStableFunc(sorted, func(a, b string) int { return position[a] - position[b] })
	return sorted
}

// join invites a user to a household and accepts the invitation.
func join(ctx context.Context, st *store.Store, inviterID, householdID, userID int64) error {
	if err := st.Invite(ctx, inviterID, householdID, userID); err != nil {
		return err
	}
	pending, err := st.PendingInvitations(ctx, userID)
	if err != nil {
		return err
	}
	for _, inv := range pending {
		if inv.HouseholdID == householdID {
			_, err := st.AcceptInvitation(ctx, userID, inv.ID)
			return err
		}
	}
	return fmt.Errorf("invitation to household %d not found", householdID)
}
