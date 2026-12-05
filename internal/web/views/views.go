// Package views contains the templ components that make up the user interface.
//
// Run `go generate ./...` after changing a .templ file.
package views

//go:generate go tool templ generate

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/a-h/templ"

	"github.com/karatekaneen/shoppr/internal/insights"
	"github.com/karatekaneen/shoppr/internal/money"
	"github.com/karatekaneen/shoppr/internal/store"
)

// Page holds what the layout needs on every page.
type Page struct {
	User         store.User
	Title        string
	AssetVersion string
	// Household is set on pages that belong to a list.
	Household store.Household
	// Households are the user's active households and Current the one the
	// start page shows, for the account menu.
	Households []store.Household
	Current    store.Household
}

// HomeView is the data of the start page, which shows the current household.
type HomeView struct {
	Invitations []store.Invitation
	// MyTasks are the user's overdue tasks and today's tasks.
	MyTasks MyTasksView
	HouseholdLists
}

// HouseholdsView is the data of the page that lists the user's households.
type HouseholdsView struct {
	Invitations []store.Invitation
	Households  []store.Household
	Current     store.Household
	// Archived holds archived households the user owns and can restore.
	Archived []store.Household
}

// HouseholdLists is a household with its lists.
type HouseholdLists struct {
	Household store.Household
	Lists     []store.ListOverview
	Todos     []TodoOverview
}

// HouseholdView is the data of a household's page.
type HouseholdView struct {
	Household   store.Household
	Members     []store.Member
	Invitations []store.Invitation
	// Invitable holds every user who is neither a member nor invited.
	Invitable []store.User
}

func roleLabel(r store.Role) string {
	if r == store.RoleOwner {
		return "Ägare"
	}
	return "Medlem"
}

func memberWord(n int) string {
	if n == 1 {
		return "1 medlem"
	}
	return fmt.Sprintf("%d medlemmar", n)
}

// ItemsView is the data of the polled item list on a list page.
type ItemsView struct {
	List    store.List
	Trip    store.Trip
	Items   []store.Item
	Staples []store.Staple
	// OnList holds the ids of staples that are already on the trip, unchecked.
	OnList map[int64]bool
	// Due holds the ids of staples that are probably running low.
	Due map[int64]bool
	// StoreOrder reports whether the items are sorted by the learned store order.
	StoreOrder bool
	// MoveTargets are the other lists in the household items can move to.
	MoveTargets []store.List
	// TodoLists are the household's to-do lists, for "Handla på". Only the
	// full list page sets them.
	TodoLists []store.TodoList
}

// staplesByDue splits the staples that are not on the list yet into those
// that are probably running low and the rest. Staples already on the list are
// kept with the rest so that their state stays visible.
func staplesByDue(v ItemsView) (due, rest []store.Staple) {
	for _, st := range v.Staples {
		if v.Due[st.ID] && !v.OnList[st.ID] {
			due = append(due, st)
		} else {
			rest = append(rest, st)
		}
	}
	return due, rest
}

// checkURL is where clicking an item posts: checking and unchecking are
// separate, idempotent requests so that they can be replayed after being
// offline.
func checkURL(listID int64, it store.Item) string {
	if it.Checked {
		return ListURL(listID, "items", it.ID, "uncheck")
	}
	return ListURL(listID, "items", it.ID, "check")
}

// UndoView is the data of the undo toast shown after checking off an item.
type UndoView struct {
	ListID int64
	Item   store.Item
}

// StapleReturn is the page to go back to after adding a staple.
type StapleReturn string

const (
	ReturnSettings StapleReturn = "settings"
	ReturnStats    StapleReturn = "stats"
)

type locationKey struct{}

// WithLocation returns a context whose times are shown in loc.
func WithLocation(ctx context.Context, loc *time.Location) context.Context {
	return context.WithValue(ctx, locationKey{}, loc)
}

func location(ctx context.Context) *time.Location {
	if loc, ok := ctx.Value(locationKey{}).(*time.Location); ok {
		return loc
	}
	return time.Local
}

// Swedish names, since the user interface is in Swedish.
var (
	weekdays = [...]string{"sön", "mån", "tis", "ons", "tor", "fre", "lör"}
	months   = [...]string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"}
)

// date formats a time as e.g. "mån 3 feb".
func date(ctx context.Context, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(location(ctx))
	return fmt.Sprintf("%s %d %s", weekdays[t.Weekday()], t.Day(), months[t.Month()-1])
}

// clock formats the time of day as e.g. "14:05".
func clock(ctx context.Context, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(location(ctx)).Format("15:04")
}

func isoTime(t time.Time) string { return t.Format(time.RFC3339) }

// minutes formats the duration between two times as whole minutes.
func minutes(from, to time.Time) string {
	if from.IsZero() || to.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d min", int(math.Round(to.Sub(from).Minutes())))
}

// days formats a duration as a number of days, e.g. "4,5 dagar".
func days(d time.Duration) string {
	if d <= 0 {
		return "–"
	}
	n := d.Hours() / 24
	if n < 1 {
		return "< 1 dag"
	}
	s := strings.TrimSuffix(strings.Replace(fmt.Sprintf("%.1f", n), ".", ",", 1), ",0")
	if s == "1" {
		return "1 dag"
	}
	return s + " dagar"
}

func itemWord(n int) string {
	if n == 1 {
		return "1 vara"
	}
	return fmt.Sprintf("%d varor", n)
}

func tripWord(n int) string {
	if n == 1 {
		return "1 handling"
	}
	return fmt.Sprintf("%d handlingar", n)
}

func remaining(n int) string {
	switch n {
	case 0:
		return "Inget kvar att handla"
	case 1:
		return "1 vara kvar"
	}
	return fmt.Sprintf("%d varor kvar", n)
}

// longDate formats a time as e.g. "Fredag 27 november".
func longDate(ctx context.Context, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(location(ctx))
	return fmt.Sprintf("%s %d %s", capitalize(weekdayNames[t.Weekday()]), t.Day(), monthNames[t.Month()-1])
}

var (
	weekdayNames = [...]string{"söndag", "måndag", "tisdag", "onsdag", "torsdag", "fredag", "lördag"}
	monthNames   = [...]string{"januari", "februari", "mars", "april", "maj", "juni", "juli", "augusti", "september", "oktober", "november", "december"}
	// weekdayPlural and weekdayShort are indexed Monday first, like insights.Summary.Weekdays.
	weekdayPlural = [...]string{"måndagar", "tisdagar", "onsdagar", "torsdagar", "fredagar", "lördagar", "söndagar"}
	weekdayShort  = [...]string{"mån", "tis", "ons", "tor", "fre", "lör", "sön"}
)

func capitalize(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}

// splitItems separates unchecked items from checked ones, keeping the order.
func splitItems(items []store.Item) (remaining, done []store.Item) {
	for _, it := range items {
		if it.Checked {
			done = append(done, it)
		} else {
			remaining = append(remaining, it)
		}
	}
	return remaining, done
}

func initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return string(unicode.ToUpper(r))
	}
	return ""
}

func avatarColor(userID int64) string {
	return fmt.Sprintf("c%d", userID%5)
}

func costInput(cost *int64) string {
	if cost == nil {
		return ""
	}
	return money.Input(*cost)
}

// monthGroup is the trips of one calendar month.
type monthGroup struct {
	Label       string
	Trips       []store.TripSummary
	Cost        int64
	CostedTrips int
}

// groupByMonth groups trips, ordered newest first, by the month they ended.
func groupByMonth(ctx context.Context, trips []store.TripSummary) []monthGroup {
	loc := location(ctx)
	var groups []monthGroup
	for _, t := range trips {
		ended := t.EndedAt.In(loc)
		label := fmt.Sprintf("%s %d", capitalize(monthNames[ended.Month()-1]), ended.Year())
		if len(groups) == 0 || groups[len(groups)-1].Label != label {
			groups = append(groups, monthGroup{Label: label})
		}
		g := &groups[len(groups)-1]
		g.Trips = append(g.Trips, t)
		if t.Cost != nil {
			g.Cost += *t.Cost
			g.CostedTrips++
		}
	}
	return groups
}

func roundMinutes(d time.Duration) int { return int(math.Round(d.Minutes())) }

func perTrip(items, trips int) int {
	if trips == 0 {
		return 0
	}
	return int(math.Round(float64(items) / float64(trips)))
}

// everyNthDay describes how often trips happen, e.g. "ungefär var 3:e dag".
func everyNthDay(avgDays float64) string {
	if avgDays <= 0 {
		return "Första handlingen"
	}
	n := int(math.Round(avgDays))
	switch {
	case n <= 1:
		return "ungefär varje dag"
	case n == 2:
		return "ungefär varannan dag"
	default:
		return fmt.Sprintf("ungefär var %d:e dag", n)
	}
}

func costCoverage(s insights.Summary) string {
	if s.CostedTrips == s.Trips {
		return "alla handlingar"
	}
	return fmt.Sprintf("%d av %d handlingar", s.CostedTrips, s.Trips)
}

func hourLabel(hour int) string { return fmt.Sprintf("%d-tiden", hour) }

// bar is one column of a column chart.
type bar struct {
	Label     string
	Value     int64
	Tip       string
	Highlight bool
}

// barChart is a single-series column chart. Max is the rounded-up value of
// the top gridline, which every bar is scaled against.
type barChart struct {
	Title    string
	Bars     []bar
	Max      int64
	MaxLabel string
}

// weeklyBars charts spending per week, or the number of trips per week when no
// costs have been entered. The most recent week with data is highlighted.
func weeklyBars(s insights.Summary) barChart {
	useCost := s.CostedTrips > 0
	c := barChart{Title: "Handlingar per vecka"}
	if useCost {
		c.Title = "Spenderat per vecka"
	}
	var top int64
	lastWithData := -1
	for i, w := range s.Weeks {
		_, week := w.Start.ISOWeek()
		value := int64(w.Trips)
		tip := fmt.Sprintf("v.%d · %s", week, tripWord(w.Trips))
		if useCost {
			value = w.Cost
			tip += " · " + money.FormatWhole(w.Cost)
		}
		label := ""
		if i%3 == 2 {
			label = fmt.Sprintf("v.%d", week)
		}
		c.Bars = append(c.Bars, bar{Label: label, Value: value, Tip: tip})
		top = max(top, value)
		if value > 0 {
			lastWithData = i
		}
	}
	if lastWithData >= 0 {
		c.Bars[lastWithData].Highlight = true
	}
	if useCost {
		c.Max = niceCeil(top/100) * 100
		c.MaxLabel = money.FormatWhole(c.Max)
	} else {
		c.Max = niceCeil(top)
		c.MaxLabel = fmt.Sprint(c.Max)
	}
	return c
}

// weekdayBars charts trips per weekday with the busiest day highlighted.
func weekdayBars(s insights.Summary) barChart {
	c := barChart{Title: "Handlingar per veckodag"}
	var top int64
	for i, n := range s.Weekdays {
		c.Bars = append(c.Bars, bar{
			Label:     weekdayShort[i],
			Value:     int64(n),
			Tip:       capitalize(weekdayPlural[i]) + " · " + tripWord(n),
			Highlight: i == s.BusiestWeekday,
		})
		top = max(top, int64(n))
	}
	c.Max = niceCeil(top)
	c.MaxLabel = fmt.Sprint(c.Max)
	return c
}

// niceCeil rounds v up to a round number such as 1, 1.5, 2, 2.5 or 5 times a power of ten.
func niceCeil(v int64) int64 {
	if v <= 0 {
		return 1
	}
	mag := int64(math.Pow(10, math.Floor(math.Log10(float64(v)))))
	for _, step := range []float64{1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		if n := int64(step * float64(mag)); n >= v {
			return n
		}
	}
	return 10 * mag
}

func barHeight(value, top int64) templ.SafeCSS {
	pct := 0.0
	if top > 0 {
		pct = float64(value) / float64(top) * 100
	}
	return templ.SafeCSS(fmt.Sprintf("height: %.1f%%;", pct))
}

func barWidth(value, top int) templ.SafeCSS {
	pct := 0.0
	if top > 0 {
		pct = float64(value) / float64(top) * 100
	}
	return templ.SafeCSS(fmt.Sprintf("width: %.1f%%;", pct))
}

func topN(items []store.ItemStat, n int) []store.ItemStat {
	return items[:min(n, len(items))]
}

// ListURL returns the path of a list, optionally followed by sub paths.
func ListURL(listID int64, parts ...any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "/lists/%d", listID)
	for _, p := range parts {
		fmt.Fprintf(&b, "/%v", p)
	}
	return b.String()
}

// jsonList encodes names as a JSON array for a data attribute. templ escapes
// the attribute value, so the names cannot break out of it.
func jsonList(names []string) string {
	if names == nil {
		names = []string{}
	}
	b, err := json.Marshal(names)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func householdURL(id int64) string { return fmt.Sprintf("/households/%d", id) }

func asset(page Page, name string) string {
	return "/static/" + name + "?v=" + page.AssetVersion
}

// transitionName gives an element a stable view transition name, so that the
// browser animates it from its old place to its new one when htmx swaps the
// page (see static/app.js). Names must be unique on the page.
func transitionName(kind string, id int64) templ.SafeCSS {
	return templ.SafeCSS(fmt.Sprintf("view-transition-name: %s-%d;", kind, id))
}

// progressStyle is the width of the trip progress bar.
func progressStyle(done, total int) templ.SafeCSS {
	pct := 0.0
	if total > 0 {
		pct = float64(done) / float64(total) * 100
	}
	return templ.SafeCSS(fmt.Sprintf("width: %.1f%%;", pct))
}
