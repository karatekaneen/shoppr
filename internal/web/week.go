package web

import (
	"net/http"
	"slices"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

func (s *Server) weekPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	v, err := s.loadWeek(r, u, h)
	if err != nil {
		return err
	}
	if isHTMX(r) && !isBoosted(r) {
		return s.render(w, r, http.StatusOK, views.Week(v))
	}
	return s.render(w, r, http.StatusOK, views.WeekPage(s.page(r, u, "Veckan"), v))
}

// loadWeek places the household's open tasks on the coming days. A task
// goes on its planned date, or its deadline when it has no planned date.
// Repeating tasks on a fixed schedule also show their later occurrences.
func (s *Server) loadWeek(r *http.Request, u store.User, h store.Household) (views.WeekView, error) {
	ctx := r.Context()
	now := time.Now()
	v := views.WeekView{Household: h, Mine: wantsMine(r), Now: now}
	lists, err := s.store.TodoLists(ctx, h.ID)
	if err != nil {
		return v, err
	}
	names := map[int64]string{}
	for _, l := range lists {
		names[l.ID] = l.Name
	}
	if v.Members, err = s.store.Members(ctx, u.ID, h.ID); err != nil {
		return v, err
	}
	tasks, err := s.store.OpenTasks(ctx, h.ID)
	if err != nil {
		return v, err
	}

	today := recur.Today(now, s.cfg.Location)
	last := today.AddDays(views.WeekDays - 1)
	for i := range views.WeekDays {
		v.Days = append(v.Days, views.WeekDay{Date: today.AddDays(i)})
	}
	add := func(d recur.Date, t store.Task, projected bool) {
		if i := today.DaysUntil(d); i >= 0 && i < views.WeekDays {
			v.Days[i].Tasks = append(v.Days[i].Tasks, views.WeekTask{Task: t, Projected: projected})
		}
	}
	for _, t := range tasks {
		if v.Mine && t.AssigneeID != u.ID {
			continue
		}
		t.ListName = names[t.ListID]
		date := t.Planned.Date
		if date.IsZero() {
			date = t.Deadline.Date
		}
		switch {
		case date.IsZero():
			v.Undated++
			continue
		case recur.Classify(t.Planned, t.Deadline, now, s.cfg.Location) == recur.Overdue:
			v.Overdue = append(v.Overdue, t)
		default:
			add(date, t, false)
		}
		if t.Rule == nil || t.Rule.From != recur.FromSchedule {
			continue
		}
		anchor := t.Anchor
		if anchor.IsZero() {
			anchor = date
		}
		// After the open occurrence is done, the rule continues from it, or
		// from today when it is late.
		next := date
		if today.After(next) {
			next = today
		}
		for range views.WeekDays {
			next = t.Rule.Next(anchor, next, next)
			if next.After(last) {
				break
			}
			add(next, t, true)
		}
	}
	for i := range v.Days {
		slices.SortStableFunc(v.Days[i].Tasks, func(a, b views.WeekTask) int {
			return whenOf(a.Task).Compare(whenOf(b.Task))
		})
	}
	return v, nil
}

// whenOf orders tasks within a day: tasks with a time of day by it, then the
// others.
func whenOf(t store.Task) recur.When {
	if !t.Planned.IsZero() {
		return t.Planned
	}
	return t.Deadline
}
