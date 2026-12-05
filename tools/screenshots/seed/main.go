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

	"github.com/karatekaneen/shoppr/internal/recur"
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
	// A second household of Anna's, to switch to from the account menu.
	allotment, err := st.CreateHousehold(ctx, anna.ID, "Kolonilotten")
	if err != nil {
		return err
	}
	for _, u := range []int64{anna.ID, erik.ID} {
		if err := st.SelectHousehold(ctx, u, home.ID); err != nil {
			return err
		}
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
	// Created last, so that the demo lists of Hemmet keep their ids.
	if _, err := st.CreateList(ctx, allotment.ID, "Plantskolan"); err != nil {
		return err
	}
	return seedTodos(ctx, st, home.ID, lidl.ID, anna.ID, erik.ID, loc, &now)
}

// seedTodos adds to-do lists with tasks that are overdue, due today,
// upcoming, repeating, undated and recently done.
func seedTodos(ctx context.Context, st *store.Store, householdID, lidl, anna, erik int64, loc *time.Location, now *time.Time) error {
	*now = time.Now().Add(-26 * time.Hour)
	today := recur.Today(time.Now(), loc)
	on := func(days int) recur.When { return recur.NewWhen(today.AddDays(days)) }
	at := func(days, hour int) recur.When { return recur.When{Date: today.AddDays(days), Minute: hour * 60} }
	none := recur.When{Minute: recur.NoTime}
	every := func(unit recur.Unit, n int, from recur.From) *recur.Rule {
		return &recur.Rule{Unit: unit, Every: n, From: from}
	}

	hemmet, err := st.CreateTodoList(ctx, householdID, "Hemmet")
	if err != nil {
		return err
	}
	garden, err := st.CreateTodoList(ctx, householdID, "Trädgården")
	if err != nil {
		return err
	}
	packing, err := st.CreateTodoList(ctx, householdID, "Packlista bebis")
	if err != nil {
		return err
	}
	if err := st.SetChecklist(ctx, householdID, packing.ID, true); err != nil {
		return err
	}
	tasks := []struct {
		list   int64
		input  store.TaskInput
		doneBy int64 // completed yesterday by this user
	}{
		{hemmet.ID, store.TaskInput{Title: "Byt filter i köksfläkten", Note: "Filtret ligger i städskåpet.", AssigneeID: anna,
			Planned: on(-3), Deadline: none, Rule: every(recur.Monthly, 3, recur.FromCompletion)}, 0},
		{hemmet.ID, store.TaskInput{Title: "Ta ut soporna", AssigneeID: erik,
			Planned: at(0, 19), Deadline: none, Rule: &recur.Rule{Unit: recur.Weekly, Every: 1,
				Weekdays: recur.WeekdaysOf(today.Weekday(), today.AddDays(3).Weekday()), From: recur.FromSchedule}}, 0},
		{hemmet.ID, store.TaskInput{Title: "Städa badrummet", AssigneeID: anna,
			Planned: on(0), Deadline: at(1, 18), Rule: every(recur.Weekly, 1, recur.FromSchedule)}, 0},
		{hemmet.ID, store.TaskInput{Title: "Betala hyran", AssigneeID: anna, Planned: none,
			Deadline: recur.NewWhen(lastOfMonth(today)), Rule: &recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: recur.LastDay, From: recur.FromSchedule}}, 0},
		{hemmet.ID, store.TaskInput{Title: "Vattna blommorna", Planned: on(1), Deadline: none,
			Rule: every(recur.Daily, 3, recur.FromSchedule)}, 0},
		{hemmet.ID, store.TaskInput{Title: "Köp present till mormor", AssigneeID: erik, Note: "Hon önskar sig en ny termos.",
			Planned: none, Deadline: on(6)}, 0},
		{hemmet.ID, store.TaskInput{Title: "Boka däckbyte", AssigneeID: erik, Planned: on(4), Deadline: on(10)}, 0},
		{hemmet.ID, store.TaskInput{Title: "Laga cykelpunkan", Planned: none, Deadline: none}, 0},
		{hemmet.ID, store.TaskInput{Title: "Ring rörmokaren", Planned: on(-1), Deadline: none, AssigneeID: erik}, erik},
		{garden.ID, store.TaskInput{Title: "Kratta löv", AssigneeID: erik, Planned: on(2), Deadline: none}, 0},
		{garden.ID, store.TaskInput{Title: "Klipp häcken", Planned: none, Deadline: on(12)}, 0},
		{garden.ID, store.TaskInput{Title: "Rensa ogräs", Planned: on(5), Deadline: none, Rule: every(recur.Weekly, 2, recur.FromSchedule)}, 0},
		{packing.ID, store.TaskInput{Title: "Blöjor och våtservetter", Planned: none, Deadline: none}, anna},
		{packing.ID, store.TaskInput{Title: "Skötunderlägg", Planned: none, Deadline: none}, anna},
		{packing.ID, store.TaskInput{Title: "Extra body och byxor", Planned: none, Deadline: none}, erik},
		{packing.ID, store.TaskInput{Title: "Nappar", Planned: none, Deadline: none}, 0},
		{packing.ID, store.TaskInput{Title: "Gosedjuret", Note: "Den blå kaninen, inte björnen.", Planned: none, Deadline: none}, 0},
		{packing.ID, store.TaskInput{Title: "Mellanmål och vatten", Planned: none, Deadline: none}, 0},
		{packing.ID, store.TaskInput{Title: "Solhatt", Planned: none, Deadline: none}, 0},
	}
	// "Handla på Lidl", made from the shopping list and then planned.
	shopping, _, err := st.ShoppingTask(ctx, householdID, hemmet.ID, lidl, erik)
	if err != nil {
		return err
	}
	if err := st.UpdateTask(ctx, householdID, hemmet.ID, shopping, store.TaskInput{
		Title: "Handla på Lidl", AssigneeID: erik, Planned: on(2), Deadline: none,
	}); err != nil {
		return err
	}
	for _, t := range tasks {
		*now = now.Add(time.Minute)
		creator := anna
		if t.input.AssigneeID == erik {
			creator = erik
		}
		id, err := st.CreateTask(ctx, householdID, t.list, creator, t.input)
		if err != nil {
			return fmt.Errorf("create task %q: %w", t.input.Title, err)
		}
		if t.doneBy != 0 {
			*now = time.Now().Add(-20 * time.Hour)
			if _, err := st.CompleteTask(ctx, householdID, t.list, id, 0, t.doneBy, today.AddDays(-1)); err != nil {
				return err
			}
		}
	}
	return nil
}

func lastOfMonth(d recur.Date) recur.Date {
	return recur.NewDate(d.Year(), d.Month()+1, 0)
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
