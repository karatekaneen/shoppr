package views

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
)

func TestFormatting(t *testing.T) {
	is := is.New(t)
	stockholm, err := time.LoadLocation("Europe/Stockholm")
	is.NoErr(err)
	ctx := WithLocation(t.Context(), stockholm)
	ts := time.Date(2026, 2, 2, 22, 30, 0, 0, time.UTC) // 23:30 in Stockholm

	is.Equal(date(ctx, ts), "mån 2 feb")
	is.Equal(clock(ctx, ts), "23:30")
	is.Equal(date(ctx, time.Time{}), "")
	is.Equal(minutes(ts, ts.Add(42*time.Minute+20*time.Second)), "42 min")

	is.Equal(days(0), "–")
	is.Equal(days(12*time.Hour), "< 1 dag")
	is.Equal(days(24*time.Hour), "1 dag")
	is.Equal(days(108*time.Hour), "4,5 dagar")
	is.Equal(days(72*time.Hour), "3 dagar")

	is.Equal(itemWord(1), "1 vara")
	is.Equal(itemWord(3), "3 varor")
	is.Equal(longDate(ctx, ts), "Måndag 2 februari")
	is.Equal(everyNthDay(0), "Första handlingen")
	is.Equal(everyNthDay(2.2), "ungefär varannan dag")
	is.Equal(everyNthDay(3.4), "ungefär var 3:e dag")
	is.Equal(ListURL(4, "items", int64(7), "toggle"), "/lists/4/items/7/toggle")
}

func TestItemsEscapesUserInput(t *testing.T) {
	is := is.New(t)
	view := ItemsView{
		List:  store.List{ID: 1, Name: "ICA"},
		Trip:  store.Trip{ID: 2, Status: store.TripActive},
		Items: []store.Item{{ID: 3, Name: `<script>alert("x")</script>`, Checked: true}},
	}
	var buf bytes.Buffer
	is.NoErr(Items(view).Render(t.Context(), &buf))
	html := buf.String()

	is.True(!strings.Contains(html, "<script>"))
	is.True(strings.Contains(html, "&lt;script&gt;"))
	is.True(strings.Contains(html, `class="item checked"`))
	is.True(!strings.Contains(html, `class="delete"`)) // checked items cannot be deleted
	is.True(strings.Contains(html, `hx-get="/lists/1/items?trip=2&amp;status=active"`))
}

func TestListPageEmbedsKnownNames(t *testing.T) {
	is := is.New(t)
	view := ItemsView{List: store.List{ID: 1, Name: "ICA"}, Trip: store.Trip{ID: 2, Status: store.TripPlanned}}
	var buf bytes.Buffer
	is.NoErr(ListPage(Page{}, view, []string{"Mjölk", "</script>"}).Render(t.Context(), &buf))
	html := buf.String()

	is.True(strings.Contains(html, `data-known-items="[&#34;Mjölk&#34;,&#34;\u003c/script\u003e&#34;]"`))
	is.True(strings.Contains(html, `&#34;attributesToSettle&#34;:[]`)) // htmx must not reset x-show
	is.True(strings.Contains(html, `&#34;allowEval&#34;:false`))
	is.True(strings.Contains(html, `&#34;allowScriptTags&#34;:false`))
	is.Equal(strings.Count(html, "</script>"), 5) // only the asset scripts
}

func TestNiceCeil(t *testing.T) {
	is := is.New(t)
	for in, want := range map[int64]int64{0: 1, 1: 1, 3: 3, 7: 8, 11: 15, 1245: 1500, 2600: 3000, 9001: 10000} {
		is.Equal(niceCeil(in), want)
	}
}

func TestGroupByMonth(t *testing.T) {
	is := is.New(t)
	ctx := WithLocation(t.Context(), time.UTC)
	cost := int64(10000)
	trip := func(month time.Month, day int, cost *int64) store.TripSummary {
		return store.TripSummary{Trip: store.Trip{EndedAt: time.Date(2026, month, day, 12, 0, 0, 0, time.UTC), Cost: cost}}
	}
	groups := groupByMonth(ctx, []store.TripSummary{
		trip(11, 20, &cost), trip(11, 2, nil), trip(10, 30, &cost),
	})
	is.Equal(len(groups), 2)
	is.Equal(groups[0].Label, "November 2026")
	is.Equal(len(groups[0].Trips), 2)
	is.Equal(groups[0].Cost, int64(10000))
	is.Equal(groups[0].CostedTrips, 1)
	is.Equal(groups[1].Label, "Oktober 2026")
}

func TestDueStaplesAreShownFirst(t *testing.T) {
	is := is.New(t)
	view := ItemsView{
		List:    store.List{ID: 1},
		Trip:    store.Trip{ID: 2, Status: store.TripPlanned},
		Staples: []store.Staple{{ID: 1, Name: "Kaffe"}, {ID: 2, Name: "Mjölk"}, {ID: 3, Name: "Smör"}},
		Due:     map[int64]bool{2: true, 3: true},
		OnList:  map[int64]bool{3: true}, // due but already on the list
	}
	var buf bytes.Buffer
	is.NoErr(Items(view).Render(t.Context(), &buf))
	html := buf.String()

	due := strings.Index(html, "Snart slut?")
	rest := strings.Index(html, ">Standardvaror<")
	is.True(due >= 0 && rest > due)
	is.True(strings.Index(html, "Mjölk") > due && strings.Index(html, "Mjölk") < rest)
	is.True(strings.Index(html, "Smör") > rest) // on the list, so not suggested again
	is.Equal(strings.Count(html, `class="chip due"`), 1)
}

func TestRuleLabel(t *testing.T) {
	is := is.New(t)
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Daily, Every: 1, From: recur.FromSchedule}), "Varje dag")
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Daily, Every: 2, From: recur.FromSchedule}), "Varannan dag")
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Weekly, Every: 1, Weekdays: recur.WeekdaysOf(time.Monday, time.Thursday), From: recur.FromSchedule}),
		"Varje vecka, mån och tor")
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: 25, From: recur.FromSchedule}), "Varje månad, den 25:e")
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: recur.LastDay, From: recur.FromSchedule}), "Varje månad, sista dagen")
	is.Equal(ruleLabel(&recur.Rule{Unit: recur.Monthly, Every: 3, From: recur.FromCompletion}), "Var 3:e månad efter senast")
	is.Equal(ruleLabel(nil), "")
}

func TestOrdinal(t *testing.T) {
	is := is.New(t)
	for n, want := range map[int]string{1: "1:a", 2: "2:a", 3: "3:e", 11: "11:e", 12: "12:e", 21: "21:a", 22: "22:a", 31: "31:a"} {
		is.Equal(ordinal(n), want)
	}
}

func TestDayLabel(t *testing.T) {
	is := is.New(t)
	today := recur.NewDate(2026, 12, 5)
	is.Equal(dayLabel(today, today), "Idag")
	is.Equal(dayLabel(today, today.AddDays(1)), "Imorgon")
	is.Equal(dayLabel(today, today.AddDays(-1)), "Igår")
	is.Equal(dayLabel(today, today.AddDays(7)), "lör 12 dec")
	is.Equal(dayLabel(today, today.AddDays(30)), "mån 4 jan 2027")
}

func TestQuickDays(t *testing.T) {
	is := is.New(t)
	keys := func(today string) map[string]string {
		d, err := recur.ParseDate(today)
		is.NoErr(err)
		out := map[string]string{}
		for _, q := range QuickDays(d) {
			out[q.Key] = q.Date.String()
		}
		return out
	}
	wed := keys("2026-12-02")
	is.Equal(wed["tomorrow"], "2026-12-03")
	is.Equal(wed["weekend"], "2026-12-05")  // Saturday
	is.Equal(wed["nextweek"], "2026-12-07") // Monday
	sun := keys("2026-12-06")
	is.Equal(sun["weekend"], "2026-12-06") // already the weekend
	is.Equal(sun["nextweek"], "2026-12-07")
}
