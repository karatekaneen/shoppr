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

	is.Equal(itemCount(1), "1 vara")
	is.Equal(itemCount(3), "3 varor")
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

	is.True(strings.Contains(html, `<script id="known-items" type="application/json">`))
	is.True(strings.Contains(html, `"Mjölk"`))
	is.True(strings.Contains(html, `name="htmx-config" content="{&#34;attributesToSettle&#34;:[]}"`)) // htmx must not reset x-show
	is.Equal(strings.Count(html, "</script>"), 5) // four asset scripts and the JSON, none from the data
}
