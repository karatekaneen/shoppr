package views

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
)

// TodoURL returns the path of a to-do list, optionally followed by sub paths.
func TodoURL(listID int64, parts ...any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "/todos/%d", listID)
	for _, p := range parts {
		fmt.Fprintf(&b, "/%v", p)
	}
	return b.String()
}

// TaskGroup is a heading on a to-do list with its tasks.
type TaskGroup struct {
	Label string
	Group recur.Group
	Tasks []store.Task
}

// TodoView is the data of the refreshed part of a to-do list page.
type TodoView struct {
	List store.TodoList
	Sort store.TodoSort
	// Mine shows only the tasks assigned to the signed in user.
	Mine bool
	// Groups are the open tasks: by date, or a single group in manual order.
	Groups []TaskGroup
	// Done are one-off tasks completed during the last week, or all of them
	// on a checklist.
	Done []store.Task
	// Empty reports whether the list has no open tasks at all, before filtering.
	Empty bool
	Now   time.Time
}

// TodoOverview is a to-do list on the start page.
type TodoOverview struct {
	List    store.TodoList
	Open    int
	Overdue int
	Today   int
}

// MyTasksView is the start page's section of the user's tasks for today.
type MyTasksView struct {
	Tasks []store.Task
	Now   time.Time
	// ShowHousehold names each task's household too, for users in several.
	ShowHousehold bool
}

// TaskPageView is the data of a task's edit page.
type TaskPageView struct {
	List    store.TodoList
	Task    store.Task
	Members []store.Member
	Log     []store.Completion
}

// tasksURL is the refreshed fragment of a list, keeping the filter.
func tasksURL(v TodoView) string {
	u := TodoURL(v.List.ID, "tasks")
	if v.Mine {
		u += "?mine=1"
	}
	return u
}

// todoPageURL is the list page with or without the filter.
func todoPageURL(listID int64, mine bool) string {
	if mine {
		return TodoURL(listID) + "?mine=1"
	}
	return TodoURL(listID)
}

// completeURL is where tapping a task's circle posts: completing the open
// occurrence, or undoing the completion of a done one-off task. Both are
// idempotent so that they can be replayed after being offline.
func completeURL(t store.Task) string {
	if t.Done() {
		return TodoURL(t.ListID, "tasks", t.ID, "undone", t.Occurrence-1)
	}
	return TodoURL(t.ListID, "tasks", t.ID, "done", t.Occurrence)
}

// taskGroup places a task for showing it as overdue or due today.
func taskGroup(t store.Task, now time.Time, loc *time.Location) recur.Group {
	return recur.Classify(t.Planned, t.Deadline, now, loc)
}

// dayLabel describes a date relative to today: "Idag", "Imorgon", "Igår" or
// e.g. "lör 6 dec", with the year when it is not this year.
func dayLabel(today, d recur.Date) string {
	switch today.DaysUntil(d) {
	case 0:
		return "Idag"
	case 1:
		return "Imorgon"
	case -1:
		return "Igår"
	}
	s := fmt.Sprintf("%s %d %s", weekdays[d.Weekday()], d.Day(), months[d.Month()-1])
	if d.Year() != today.Year() {
		s += fmt.Sprintf(" %d", d.Year())
	}
	return s
}

// whenLabel is dayLabel with the time of day, if any.
func whenLabel(today recur.Date, w recur.When) string {
	if w.IsZero() {
		return ""
	}
	if w.HasTime() {
		return dayLabel(today, w.Date) + " " + w.Clock()
	}
	return dayLabel(today, w.Date)
}

// ordinal is the Swedish ordinal suffix: 1:a, 2:a, 3:e, 21:a, 11:e.
func ordinal(n int) string {
	if m := n % 10; (m == 1 || m == 2) && n%100 != 11 && n%100 != 12 {
		return strconv.Itoa(n) + ":a"
	}
	return strconv.Itoa(n) + ":e"
}

// ruleLabel describes a repeat rule, e.g. "Varannan vecka, mån och tor".
func ruleLabel(r *recur.Rule) string {
	if r == nil {
		return ""
	}
	noun := map[recur.Unit]string{recur.Daily: "dag", recur.Weekly: "vecka", recur.Monthly: "månad"}[r.Unit]
	var s string
	switch r.Every {
	case 1:
		if r.Unit == recur.Daily {
			s = "Varje dag"
		} else {
			s = "Varje " + noun
		}
	case 2:
		s = "Varannan " + noun
	default:
		s = "Var " + ordinal(r.Every) + " " + noun
	}
	if r.From == recur.FromCompletion {
		return s + " efter senast"
	}
	if days := r.Weekdays.Days(); len(days) > 0 {
		names := make([]string, len(days))
		for i, d := range days {
			names[i] = weekdays[d]
		}
		s += ", " + joinAnd(names)
	}
	switch {
	case r.MonthDay == recur.LastDay:
		s += ", sista dagen"
	case r.MonthDay > 0:
		s += ", den " + ordinal(r.MonthDay)
	}
	return s
}

// joinAnd joins words as "a, b och c".
func joinAnd(words []string) string {
	if len(words) <= 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " och " + words[len(words)-1]
}

func taskWord(n int) string {
	if n == 1 {
		return "1 uppgift"
	}
	return fmt.Sprintf("%d uppgifter", n)
}

// todoSummary is the line under a to-do list on the start page.
func todoSummary(o TodoOverview) string {
	if o.Open == 0 {
		return "Inget att göra"
	}
	s := taskWord(o.Open)
	var parts []string
	if o.Overdue > 0 {
		parts = append(parts, fmt.Sprintf("%d försenade", o.Overdue))
		if o.Overdue == 1 {
			parts[0] = "1 försenad"
		}
	}
	if o.Today > 0 {
		parts = append(parts, fmt.Sprintf("%d idag", o.Today))
	}
	if len(parts) > 0 {
		s += " · " + strings.Join(parts, ", ")
	}
	return s
}

// formDate and formClock fill the date and time inputs of the task form.
func formDate(w recur.When) string  { return w.Date.String() }
func formClock(w recur.When) string { return w.Clock() }

func repeatUnit(t store.Task) string {
	if t.Rule == nil {
		return ""
	}
	return string(t.Rule.Unit)
}

func repeatFrom(t store.Task) string {
	if t.Rule == nil {
		return string(recur.FromSchedule)
	}
	return string(t.Rule.From)
}

func repeatEvery(t store.Task) string {
	if t.Rule == nil {
		return "1"
	}
	return strconv.Itoa(t.Rule.Every)
}

func hasWeekday(t store.Task, d time.Weekday) bool {
	return t.Rule != nil && t.Rule.Weekdays.Has(d)
}

func monthDay(t store.Task) int {
	if t.Rule == nil {
		return 0
	}
	return t.Rule.MonthDay
}

// weekdayChoices are the weekday checkboxes, Monday first.
var weekdayChoices = []struct {
	Day   time.Weekday
	Label string
}{
	{time.Monday, "Mån"}, {time.Tuesday, "Tis"}, {time.Wednesday, "Ons"}, {time.Thursday, "Tor"},
	{time.Friday, "Fre"}, {time.Saturday, "Lör"}, {time.Sunday, "Sön"},
}

func itoa(n int) string { return strconv.Itoa(n) }

// TodoToast is the message shown after a task was completed or deleted.
type TodoToast struct {
	Task store.Task
	// Next is the next occurrence of a repeating task that was completed.
	Next  recur.When
	Today recur.Date
}

// upAfter is the task to place tasks[i] after to move it up one step: the
// one two steps above, 0 for the top, or -1 when it is already first.
func upAfter(tasks []store.Task, i int) int64 {
	switch i {
	case 0:
		return -1
	case 1:
		return 0
	}
	return tasks[i-2].ID
}

// downAfter is the task to place tasks[i] after to move it down one step,
// or -1 when it is already last.
func downAfter(tasks []store.Task, i int) int64 {
	if i >= len(tasks)-1 {
		return -1
	}
	return tasks[i+1].ID
}
