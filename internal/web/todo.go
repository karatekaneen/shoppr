package web

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

// doneShownFor is how long completed one-off tasks stay under "Klart".
const doneShownFor = 7 * 24 * time.Hour

func todoURL(listID int64) string { return views.TodoURL(listID) }

// todoFromPath loads the to-do list named by the {todo} path value, provided
// it belongs to an active household the user is a member of.
func (s *Server) todoFromPath(r *http.Request, u store.User) (store.TodoList, store.Household, error) {
	id, err := pathID(r, "todo")
	if err != nil {
		return store.TodoList{}, store.Household{}, err
	}
	return s.store.TodoListForUser(r.Context(), u.ID, id)
}

// taskFromPath loads the to-do list and task named by the path.
func (s *Server) taskFromPath(r *http.Request, u store.User) (store.TodoList, store.Task, error) {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return store.TodoList{}, store.Task{}, err
	}
	taskID, err := pathID(r, "task")
	if err != nil {
		return store.TodoList{}, store.Task{}, err
	}
	t, err := s.store.Task(r.Context(), l.HouseholdID, l.ID, taskID)
	return l, t, err
}

// occurrenceFromPath parses the {n} path value, which may be 0.
func occurrenceFromPath(r *http.Request) (int, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		return 0, store.ErrNotFound
	}
	return n, nil
}

// today is the current date in the configured time zone.
func (s *Server) today() recur.Date { return recur.Today(time.Now(), s.cfg.Location) }

func (s *Server) createTodoList(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	l, err := s.store.CreateTodoList(r.Context(), h.ID, r.FormValue("name"))
	if err != nil {
		return err
	}
	redirect(w, r, todoURL(l.ID))
	return nil
}

// currentPath is the path of the page an htmx request was sent from.
func currentPath(r *http.Request) string {
	current, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if err != nil {
		return ""
	}
	return current.Path
}

// wantsMine reports whether the list is filtered to the user's own tasks:
// from the query, or for htmx requests from the page they were sent from.
func wantsMine(r *http.Request) bool {
	if r.URL.Query().Get("mine") == "1" {
		return true
	}
	if current, err := url.Parse(r.Header.Get("HX-Current-URL")); err == nil {
		return current.Query().Get("mine") == "1"
	}
	return false
}

func (s *Server) loadTodoView(r *http.Request, u store.User, l store.TodoList) (views.TodoView, error) {
	ctx := r.Context()
	now := time.Now()
	sort, err := s.store.TodoSortFor(ctx, u.ID, l.ID)
	if err != nil {
		return views.TodoView{}, err
	}
	doneSince := now.Add(-doneShownFor)
	if l.Checklist {
		doneSince = time.Time{} // completed tasks stay until the list is reset
	}
	tasks, err := s.store.Tasks(ctx, l.HouseholdID, l.ID, doneSince)
	if err != nil {
		return views.TodoView{}, err
	}
	members, err := s.store.Members(ctx, u.ID, l.HouseholdID)
	if err != nil {
		return views.TodoView{}, err
	}
	v := views.TodoView{List: l, Sort: sort, Mine: wantsMine(r), Now: now, Empty: true, Members: members}
	var open []store.Task
	for _, t := range tasks {
		if !t.Done() {
			v.Empty = false
		}
		if v.Mine && t.AssigneeID != u.ID {
			continue
		}
		if t.Done() {
			v.Done = append(v.Done, t)
		} else {
			open = append(open, t)
		}
	}
	slices.SortStableFunc(v.Done, func(a, b store.Task) int { return b.DoneAt.Compare(a.DoneAt) })
	if sort == store.SortManual {
		if len(open) > 0 {
			v.Groups = []views.TaskGroup{{Label: "Att göra", Group: recur.Upcoming, Tasks: open}}
		}
		return v, nil
	}
	v.Groups = groupByDate(open, now, s.cfg.Location)
	if len(v.Groups) == 1 && v.Groups[0].Group == recur.Undated {
		// Without any dates, e.g. on a packing list, "Utan datum" says nothing.
		v.Groups[0].Label = "Att göra"
	}
	return v, nil
}

// groupByDate sorts open tasks into overdue, today, upcoming and undated.
// Within a group, tasks are ordered by the earlier of their two dates and
// then by title; undated tasks keep the manual order.
func groupByDate(tasks []store.Task, now time.Time, loc *time.Location) []views.TaskGroup {
	groups := []views.TaskGroup{
		{Label: "Försenat", Group: recur.Overdue},
		{Label: "Idag", Group: recur.DueToday},
		{Label: "Kommande", Group: recur.Upcoming},
		{Label: "Utan datum", Group: recur.Undated},
	}
	for _, t := range tasks {
		g := recur.Classify(t.Planned, t.Deadline, now, loc)
		groups[g].Tasks = append(groups[g].Tasks, t)
	}
	first := func(t store.Task) recur.When {
		if t.Planned.IsZero() || (!t.Deadline.IsZero() && t.Deadline.Compare(t.Planned) < 0) {
			return t.Deadline
		}
		return t.Planned
	}
	for i := range groups[:recur.Undated] {
		slices.SortStableFunc(groups[i].Tasks, func(a, b store.Task) int {
			return cmp.Or(first(a).Compare(first(b)), strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
		})
	}
	return slices.DeleteFunc(groups, func(g views.TaskGroup) bool { return len(g.Tasks) == 0 })
}

func (s *Server) todoView(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	v, err := s.loadTodoView(r, u, l)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.TodoPage(s.listPage(r, u, h, l.Name), v))
}

func (s *Server) tasksPartial(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if !isHTMX(r) {
		redirect(w, r, todoURL(l.ID))
		return nil
	}
	v, err := s.loadTodoView(r, u, l)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.Tasks(v))
}

// renderTasks tells other browsers showing the list that it changed and
// responds with the tasks, followed by an out-of-band toast. A nil toast
// clears the previous one. Requests from the start page's own section get
// that section back instead.
func (s *Server) renderTasks(w http.ResponseWriter, r *http.Request, u store.User, l store.TodoList, toast templ.Component) error {
	s.events.publish(todoTopic(l.ID))
	// Plain and boosted form posts, like the full form of a new task, go
	// back to the list page.
	if !isHTMX(r) || isBoosted(r) {
		redirect(w, r, todoURL(l.ID))
		return nil
	}
	if strings.HasSuffix(currentPath(r), "/week") {
		h, err := s.store.Household(r.Context(), u.ID, l.HouseholdID)
		if err != nil {
			return err
		}
		v, err := s.loadWeek(r, u, h)
		if err != nil {
			return err
		}
		if toast == nil {
			toast = views.Toast(nil)
		}
		return s.render(w, r, http.StatusOK, views.Week(v), toast)
	}
	if r.Header.Get("HX-Target") == "my-tasks" {
		v, err := s.myTasks(r, u, l.HouseholdID)
		if err != nil {
			return err
		}
		return s.render(w, r, http.StatusOK, views.MyTasks(v))
	}
	v, err := s.loadTodoView(r, u, l)
	if err != nil {
		return err
	}
	if toast == nil {
		toast = views.Toast(nil)
	}
	return s.render(w, r, http.StatusOK, views.Tasks(v), toast)
}

// parseTaskInput reads the task form. Repeat fields that do not apply to the
// chosen rule are ignored, since the form keeps them while they are hidden.
func parseTaskInput(r *http.Request) (store.TaskInput, error) {
	invalid := func(what string, err error) (store.TaskInput, error) {
		return store.TaskInput{}, fmt.Errorf("%w: %s: %w", store.ErrInvalid, what, err)
	}
	in := store.TaskInput{
		Title:              r.FormValue("title"),
		Note:               strings.TrimSpace(strings.ReplaceAll(r.FormValue("note"), "\r\n", "\n")),
		OnlyThisOccurrence: r.FormValue("only_this") == "1",
	}
	if v := r.FormValue("assignee"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return invalid("assignee", err)
		}
		in.AssigneeID = id
	}
	var err error
	if in.Planned, err = parseWhen(r.FormValue("planned_date"), r.FormValue("planned_time")); err != nil {
		return invalid("planned", err)
	}
	if in.Deadline, err = parseWhen(r.FormValue("deadline_date"), r.FormValue("deadline_time")); err != nil {
		return invalid("deadline", err)
	}

	unit := recur.Unit(r.FormValue("repeat"))
	if unit == "" {
		return in, nil
	}
	rule := recur.Rule{Unit: unit, Every: 1, From: recur.From(r.FormValue("from"))}
	if rule.From == "" {
		rule.From = recur.FromSchedule
	}
	if v := r.FormValue("every"); v != "" {
		if rule.Every, err = strconv.Atoi(v); err != nil {
			return invalid("every", err)
		}
	}
	if rule.From == recur.FromSchedule {
		switch unit {
		case recur.Weekly:
			for _, v := range r.Form["weekday"] {
				d, err := strconv.Atoi(v)
				if err != nil || d < 0 || d > 6 {
					return invalid("weekday", err)
				}
				rule.Weekdays |= recur.WeekdaysOf(time.Weekday(d))
			}
		case recur.Monthly:
			if v := r.FormValue("monthday"); v != "" {
				if rule.MonthDay, err = strconv.Atoi(v); err != nil {
					return invalid("day of the month", err)
				}
			}
		}
	}
	in.Rule = &rule
	return in, nil
}

// parseWhen reads a date and an optional time of day.
func parseWhen(dateValue, timeValue string) (recur.When, error) {
	d, err := recur.ParseDate(dateValue)
	if err != nil {
		return recur.When{}, err
	}
	minute, err := recur.ParseClock(timeValue)
	if err != nil {
		return recur.When{}, err
	}
	if d.IsZero() {
		if minute != recur.NoTime {
			return recur.When{}, fmt.Errorf("a time needs a date")
		}
		return recur.When{Minute: recur.NoTime}, nil
	}
	return recur.When{Date: d, Minute: minute}, nil
}

func (s *Server) addTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("%w: %w", store.ErrInvalid, err)
	}
	in, err := parseTaskInput(r)
	if err != nil {
		return err
	}
	if _, err := s.store.CreateTask(r.Context(), l.HouseholdID, l.ID, u.ID, in); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, nil)
}

func (s *Server) taskPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	taskID, err := pathID(r, "task")
	if err != nil {
		return err
	}
	t, err := s.store.Task(r.Context(), l.HouseholdID, l.ID, taskID)
	if err != nil {
		return err
	}
	members, err := s.store.Members(r.Context(), u.ID, l.HouseholdID)
	if err != nil {
		return err
	}
	log, err := s.store.Completions(r.Context(), l.HouseholdID, l.ID, t.ID)
	if err != nil {
		return err
	}
	v := views.TaskPageView{List: l, Task: t, Members: members, Log: log}
	return s.render(w, r, http.StatusOK, views.TaskPage(s.listPage(r, u, h, t.Title), v))
}

// newTaskPage is the full form for a new task, opened by pressing and
// holding the add button. It keeps the title written so far.
func (s *Server) newTaskPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	members, err := s.store.Members(r.Context(), u.ID, l.HouseholdID)
	if err != nil {
		return err
	}
	t := store.Task{ListID: l.ID, Title: strings.TrimSpace(r.URL.Query().Get("title"))}
	v := views.TaskPageView{List: l, Task: t, Members: members, New: true}
	return s.render(w, r, http.StatusOK, views.TaskPage(s.listPage(r, u, h, "Ny uppgift"), v))
}

// planTask sets the date of a task from its menu: today, tomorrow, the
// weekend, next week, or no date. A repeating task only moves its open
// occurrence, and keeps its time of day.
func (s *Server) planTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	in := t.Input()
	in.OnlyThisOccurrence = true
	day := r.FormValue("day")
	switch {
	case day == "none" && !t.Repeats():
		in.Planned = recur.When{Minute: recur.NoTime}
	case t.Repeats() && t.Planned.IsZero():
		date, ok := views.QuickDayByKey(s.today(), day)
		if !ok {
			return fmt.Errorf("%w: unknown day %q", store.ErrInvalid, day)
		}
		in.Deadline.Date = date
	default:
		date, ok := views.QuickDayByKey(s.today(), day)
		if !ok {
			return fmt.Errorf("%w: unknown day %q", store.ErrInvalid, day)
		}
		if in.Planned.IsZero() {
			in.Planned = recur.NewWhen(date)
		} else {
			in.Planned.Date = date
		}
	}
	if err := s.store.UpdateTask(r.Context(), l.HouseholdID, l.ID, t.ID, in); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, nil)
}

// assignTask sets who does a task from its menu; 0 is no one.
func (s *Server) assignTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	assignee, err := strconv.ParseInt(r.FormValue("assignee"), 10, 64)
	if err != nil || assignee < 0 {
		return fmt.Errorf("%w: assignee", store.ErrInvalid)
	}
	in := t.Input()
	in.OnlyThisOccurrence = true
	in.AssigneeID = assignee
	if err := s.store.UpdateTask(r.Context(), l.HouseholdID, l.ID, t.ID, in); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, nil)
}

func (s *Server) saveTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("%w: %w", store.ErrInvalid, err)
	}
	in, err := parseTaskInput(r)
	if err != nil {
		return err
	}
	if err := s.store.UpdateTask(r.Context(), l.HouseholdID, l.ID, t.ID, in); err != nil {
		return err
	}
	s.events.publish(todoTopic(l.ID))
	redirect(w, r, todoURL(l.ID))
	return nil
}

// completeTask completes an occurrence of a task. Completing and undoing are
// separate, idempotent requests so that a browser can safely replay them
// after being offline.
func (s *Server) completeTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	n, err := occurrenceFromPath(r)
	if err != nil {
		return err
	}
	today := s.today()
	changed, err := s.store.CompleteTask(r.Context(), l.HouseholdID, l.ID, t.ID, n, u.ID, today)
	if err != nil {
		return err
	}
	var toast templ.Component
	if changed {
		v := views.TodoToast{Task: t, Today: today}
		if t.Repeats() {
			next, err := s.store.Task(r.Context(), l.HouseholdID, l.ID, t.ID)
			if err != nil {
				return err
			}
			v.Next = next.Planned
			if v.Next.IsZero() {
				v.Next = next.Deadline
			}
		}
		toast = views.Toast(views.TaskDone(v))
	}
	return s.renderTasks(w, r, u, l, toast)
}

func (s *Server) uncompleteTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	n, err := occurrenceFromPath(r)
	if err != nil {
		return err
	}
	if _, err := s.store.UncompleteTask(r.Context(), l.HouseholdID, l.ID, t.ID, n); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, nil)
}

func (s *Server) reorderTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	var after int64
	if v := r.FormValue("after"); v != "" {
		if after, err = strconv.ParseInt(v, 10, 64); err != nil || after < 0 {
			return store.ErrInvalid
		}
	}
	if err := s.store.MoveTask(r.Context(), l.HouseholdID, l.ID, t.ID, after); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, nil)
}

func (s *Server) deleteTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, t, err := s.taskFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteTask(r.Context(), l.HouseholdID, l.ID, t.ID); err != nil {
		return err
	}
	return s.renderTasks(w, r, u, l, views.Toast(views.TaskDeleted(t)))
}

func (s *Server) setTodoSort(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.SetTodoSort(r.Context(), l.HouseholdID, u.ID, l.ID, store.TodoSort(r.FormValue("sort"))); err != nil {
		return err
	}
	target := todoURL(l.ID)
	if r.FormValue("mine") == "1" {
		target += "?mine=1"
	}
	redirect(w, r, target)
	return nil
}

func (s *Server) todoSettingsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, h, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.TodoSettingsPage(s.listPage(r, u, h, "Inställningar för "+l.Name), l))
}

// setChecklist makes the list a checklist, or an ordinary list again.
func (s *Server) setChecklist(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.SetChecklist(r.Context(), l.HouseholdID, l.ID, r.FormValue("checklist") == "1"); err != nil {
		return err
	}
	s.events.publish(todoTopic(l.ID))
	redirect(w, r, todoURL(l.ID)+"/settings")
	return nil
}

// resetTodoList unchecks every completed task, e.g. to pack again.
func (s *Server) resetTodoList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	n, err := s.store.ResetTodoList(r.Context(), l.HouseholdID, l.ID)
	if err != nil {
		return err
	}
	var toast templ.Component
	if n > 0 {
		toast = views.Toast(views.TodoReset(n))
	}
	return s.renderTasks(w, r, u, l, toast)
}

// shoppingTask adds "Handla på <list>" to a to-do list of the same household
// and answers with a toast that links to the task.
func (s *Server) shoppingTask(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.listFromPath(r, u)
	if err != nil {
		return err
	}
	todoID, err := pathID(r, "todo")
	if err != nil {
		return err
	}
	todo, err := s.store.TodoList(r.Context(), l.HouseholdID, todoID)
	if err != nil {
		return err
	}
	id, created, err := s.store.ShoppingTask(r.Context(), l.HouseholdID, todo.ID, l.ID, u.ID)
	if err != nil {
		return err
	}
	if created {
		s.events.publish(todoTopic(todo.ID))
	}
	if !isHTMX(r) {
		redirect(w, r, views.TodoURL(todo.ID, "tasks", id))
		return nil
	}
	t, err := s.store.Task(r.Context(), l.HouseholdID, todo.ID, id)
	if err != nil {
		return err
	}
	return s.render(w, r, http.StatusOK, views.Toast(views.ShoppingTaskAdded(todo, t, created)))
}

func (s *Server) renameTodoList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.RenameTodoList(r.Context(), l.HouseholdID, l.ID, r.FormValue("name")); err != nil {
		return err
	}
	s.events.publish(todoTopic(l.ID))
	redirect(w, r, todoURL(l.ID)+"/settings")
	return nil
}

func (s *Server) deleteTodoList(w http.ResponseWriter, r *http.Request, u store.User) error {
	l, _, err := s.todoFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.DeleteTodoList(r.Context(), l.HouseholdID, l.ID); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "to-do list deleted", "todo_list_id", l.ID, "user_id", u.ID)
	s.events.publish(todoTopic(l.ID))
	redirect(w, r, "/")
	return nil
}

// myTasks loads the user's overdue tasks and today's tasks in a household
// for the start page.
func (s *Server) myTasks(r *http.Request, u store.User, householdID int64) (views.MyTasksView, error) {
	now := time.Now()
	tasks, err := s.store.AssignedTasks(r.Context(), u.ID, householdID)
	if err != nil {
		return views.MyTasksView{}, err
	}
	groups := groupByDate(tasks, now, s.cfg.Location)
	v := views.MyTasksView{Now: now}
	for _, g := range groups {
		if g.Group == recur.Overdue || g.Group == recur.DueToday {
			v.Tasks = append(v.Tasks, g.Tasks...)
		}
	}
	return v, nil
}

// todoOverviews counts the open, overdue and today's tasks of each to-do list
// in the household.
func (s *Server) todoOverviews(r *http.Request, householdID int64) ([]views.TodoOverview, error) {
	lists, err := s.store.TodoLists(r.Context(), householdID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.store.OpenTasks(r.Context(), householdID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	index := map[int64]int{}
	overviews := make([]views.TodoOverview, len(lists))
	for i, l := range lists {
		overviews[i].List = l
		index[l.ID] = i
	}
	for _, t := range tasks {
		o := &overviews[index[t.ListID]]
		o.Open++
		switch recur.Classify(t.Planned, t.Deadline, now, s.cfg.Location) {
		case recur.Overdue:
			o.Overdue++
		case recur.DueToday:
			o.Today++
		}
	}
	return overviews, nil
}
