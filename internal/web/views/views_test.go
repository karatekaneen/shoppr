package views

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"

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
