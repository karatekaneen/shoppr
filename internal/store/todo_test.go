package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/matryer/is"
)

func day(t *testing.T, s string) recur.Date {
	t.Helper()
	d, err := recur.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func on(t *testing.T, s string) recur.When { return recur.NewWhen(day(t, s)) }

func newTodoList(t *testing.T, s *store.Store) store.TodoList {
	t.Helper()
	l, err := s.CreateTodoList(ctx(t), hh, "Hemmet")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func getTask(t *testing.T, s *store.Store, listID, taskID int64) store.Task {
	t.Helper()
	task, err := s.Task(ctx(t), hh, listID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTodoListCRUD(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)

	_, err := s.CreateTodoList(ctx(t), hh, "  ")
	is.True(errors.Is(err, store.ErrInvalid))
	is.NoErr(s.RenameTodoList(ctx(t), hh, l.ID, "Bilen"))
	lists, err := s.TodoLists(ctx(t), hh)
	is.NoErr(err)
	is.Equal(len(lists), 1)
	is.Equal(lists[0].Name, "Bilen")

	_, h, err := s.TodoListForUser(ctx(t), 1, l.ID)
	is.NoErr(err)
	is.Equal(h.ID, hh)
	stranger := newUser(t, s, "stranger@example.com")
	_, _, err = s.TodoListForUser(ctx(t), stranger.ID, l.ID)
	is.Equal(err, store.ErrNotFound)

	is.NoErr(s.DeleteTodoList(ctx(t), hh, l.ID))
	is.Equal(s.DeleteTodoList(ctx(t), hh, l.ID), store.ErrNotFound)
}

func TestCreateAndUpdateTask(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)

	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title:      "  Byt   filter ",
		Note:       "Fläkten i köket",
		AssigneeID: 1,
		Planned:    recur.When{Date: day(t, "2026-12-05"), Minute: 18 * 60},
		Deadline:   on(t, "2026-12-07"),
	})
	is.NoErr(err)
	task := getTask(t, s, l.ID, id)
	is.Equal(task.Title, "Byt filter")
	is.Equal(task.Note, "Fläkten i köket")
	is.Equal(task.AssigneeName, "Owner")
	is.Equal(task.Planned.Clock(), "18:00")
	is.Equal(task.Deadline.Date.String(), "2026-12-07")
	is.True(!task.Deadline.HasTime())
	is.True(!task.Repeats())

	is.NoErr(s.UpdateTask(ctx(t), hh, l.ID, id, store.TaskInput{Title: "Byt filter"}))
	task = getTask(t, s, l.ID, id)
	is.True(task.Planned.IsZero())
	is.Equal(task.AssigneeID, int64(0))

	bad := []store.TaskInput{
		{Title: ""},
		{Title: string(make([]rune, 201))},
		{Title: "x", Planned: recur.When{Minute: 60}},
		{Title: "x", Rule: &recur.Rule{Unit: recur.Daily, Every: 1, From: recur.FromSchedule}}, // repeats without a date
		{Title: "x", Planned: on(t, "2026-12-05"), Rule: &recur.Rule{Unit: recur.Daily, Every: 0, From: recur.FromSchedule}},
	}
	for _, in := range bad {
		_, err := s.CreateTask(ctx(t), hh, l.ID, 1, in)
		is.True(errors.Is(err, store.ErrInvalid))
	}

	// Only members can be assigned.
	stranger := newUser(t, s, "stranger@example.com")
	_, err = s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: "x", AssigneeID: stranger.ID})
	is.True(errors.Is(err, store.ErrInvalid))
}

func TestCompleteOneOffTask(t *testing.T) {
	is := is.New(t)
	s, c := newStore(t)
	l := newTodoList(t, s)
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: "Ring rörmokaren"})
	is.NoErr(err)
	today := day(t, "2026-01-01")

	changed, err := s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, today)
	is.NoErr(err)
	is.True(changed)
	changed, err = s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, today)
	is.NoErr(err)
	is.True(!changed) // replaying is harmless
	task := getTask(t, s, l.ID, id)
	is.True(task.Done())
	is.Equal(task.Occurrence, 1)
	is.Equal(task.LastDoneBy, "Owner")

	// Completed tasks are listed for a while, then drop off.
	tasks, err := s.Tasks(ctx(t), hh, l.ID, c.now().Add(-7*24*time.Hour))
	is.NoErr(err)
	is.Equal(len(tasks), 1)
	c.advance(8 * 24 * time.Hour)
	tasks, err = s.Tasks(ctx(t), hh, l.ID, c.now().Add(-7*24*time.Hour))
	is.NoErr(err)
	is.Equal(len(tasks), 0)

	changed, err = s.UncompleteTask(ctx(t), hh, l.ID, id, 0)
	is.NoErr(err)
	is.True(changed)
	changed, err = s.UncompleteTask(ctx(t), hh, l.ID, id, 0)
	is.NoErr(err)
	is.True(!changed)
	task = getTask(t, s, l.ID, id)
	is.True(!task.Done())
	is.Equal(task.Occurrence, 0)
	log, err := s.Completions(ctx(t), hh, l.ID, id)
	is.NoErr(err)
	is.Equal(len(log), 0)
}

func TestCompleteRepeatingTask(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	// Clean every Saturday, at the latest on Sunday evening.
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title:    "Städa",
		Planned:  recur.When{Date: day(t, "2026-12-05"), Minute: 10 * 60},
		Deadline: recur.When{Date: day(t, "2026-12-06"), Minute: 20 * 60},
		Rule:     &recur.Rule{Unit: recur.Weekly, Every: 1, From: recur.FromSchedule},
	})
	is.NoErr(err)

	changed, err := s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, day(t, "2026-12-05"))
	is.NoErr(err)
	is.True(changed)
	task := getTask(t, s, l.ID, id)
	is.True(!task.Done())
	is.Equal(task.Occurrence, 1)
	is.Equal(task.Planned.Date.String(), "2026-12-12")
	is.Equal(task.Planned.Clock(), "10:00")
	is.Equal(task.Deadline.Date.String(), "2026-12-13") // same distance
	is.Equal(task.Deadline.Clock(), "20:00")

	// A replay of the first completion does nothing.
	changed, err = s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, day(t, "2026-12-05"))
	is.NoErr(err)
	is.True(!changed)

	// Three weeks are missed; the task jumps to the next Saturday ahead.
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 1, 1, day(t, "2027-01-01"))
	is.NoErr(err)
	task = getTask(t, s, l.ID, id)
	is.Equal(task.Planned.Date.String(), "2027-01-02")
	is.Equal(task.Deadline.Date.String(), "2027-01-03")

	// Undoing brings back the missed occurrence.
	changed, err = s.UncompleteTask(ctx(t), hh, l.ID, id, 1)
	is.NoErr(err)
	is.True(changed)
	task = getTask(t, s, l.ID, id)
	is.Equal(task.Occurrence, 1)
	is.Equal(task.Planned.Date.String(), "2026-12-12")
	is.Equal(task.Deadline.Date.String(), "2026-12-13")
	// Undoing an older occurrence than the latest does nothing.
	changed, err = s.UncompleteTask(ctx(t), hh, l.ID, id, 5)
	is.NoErr(err)
	is.True(!changed)

	log, err := s.Completions(ctx(t), hh, l.ID, id)
	is.NoErr(err)
	is.Equal(len(log), 1)
	is.Equal(log[0].DoneByName, "Owner")
}

func TestRepeatingTaskWithOnlyADeadline(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title:    "Betala hyran",
		Deadline: on(t, "2026-12-31"),
		Rule:     &recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: recur.LastDay, From: recur.FromSchedule},
	})
	is.NoErr(err)
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, day(t, "2026-12-28"))
	is.NoErr(err)
	task := getTask(t, s, l.ID, id)
	is.True(task.Planned.IsZero())
	is.Equal(task.Deadline.Date.String(), "2027-01-31")
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 1, 1, day(t, "2027-01-30"))
	is.NoErr(err)
	is.Equal(getTask(t, s, l.ID, id).Deadline.Date.String(), "2027-02-28")
}

func TestRepeatFromCompletion(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title:   "Byt filter",
		Planned: on(t, "2026-12-01"),
		Rule:    &recur.Rule{Unit: recur.Monthly, Every: 3, From: recur.FromCompletion},
	})
	is.NoErr(err)
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, day(t, "2026-12-05"))
	is.NoErr(err)
	is.Equal(getTask(t, s, l.ID, id).Planned.Date.String(), "2027-03-05")
}

func TestMoveOneOccurrence(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	rule := &recur.Rule{Unit: recur.Weekly, Every: 1, From: recur.FromSchedule}
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title: "Städa", Planned: on(t, "2026-12-05"), Deadline: on(t, "2026-12-06"), Rule: rule,
	})
	is.NoErr(err)

	// This week the cleaning moves to Sunday, deadline Monday.
	is.NoErr(s.UpdateTask(ctx(t), hh, l.ID, id, store.TaskInput{
		Title: "Städa", Planned: on(t, "2026-12-06"), Deadline: on(t, "2026-12-07"),
		Rule: &recur.Rule{Unit: recur.Weekly, Every: 1, From: recur.FromSchedule}, OnlyThisOccurrence: true,
	}))
	task := getTask(t, s, l.ID, id)
	is.Equal(task.Planned.Date.String(), "2026-12-06")
	is.Equal(task.Scheduled.String(), "2026-12-05")

	// The next occurrence is back on Saturday, with the original deadline offset.
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, day(t, "2026-12-06"))
	is.NoErr(err)
	task = getTask(t, s, l.ID, id)
	is.Equal(task.Planned.Date.String(), "2026-12-12")
	is.Equal(task.Deadline.Date.String(), "2026-12-13")

	// Changing the dates without "only this occurrence" moves the schedule.
	is.NoErr(s.UpdateTask(ctx(t), hh, l.ID, id, store.TaskInput{
		Title: "Städa", Planned: on(t, "2026-12-13"), Rule: rule,
	}))
	_, err = s.CompleteTask(ctx(t), hh, l.ID, id, 1, 1, day(t, "2026-12-13"))
	is.NoErr(err)
	task = getTask(t, s, l.ID, id)
	is.Equal(task.Planned.Date.String(), "2026-12-20") // Sundays now
	is.True(task.Deadline.IsZero())
}

func TestMoveTask(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	var ids []int64
	for _, title := range []string{"A", "B", "C"} {
		id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: title})
		is.NoErr(err)
		ids = append(ids, id)
	}
	titles := func() []string {
		tasks, err := s.Tasks(ctx(t), hh, l.ID, time.Time{})
		is.NoErr(err)
		return mapSlice(tasks, func(t store.Task) string { return t.Title })
	}
	is.Equal(titles(), []string{"A", "B", "C"})
	is.NoErr(s.MoveTask(ctx(t), hh, l.ID, ids[2], 0))
	is.Equal(titles(), []string{"C", "A", "B"})
	is.NoErr(s.MoveTask(ctx(t), hh, l.ID, ids[2], ids[1]))
	is.Equal(titles(), []string{"A", "B", "C"})
	is.NoErr(s.MoveTask(ctx(t), hh, l.ID, ids[0], ids[1]))
	is.Equal(titles(), []string{"B", "A", "C"})
	is.True(errors.Is(s.MoveTask(ctx(t), hh, l.ID, ids[0], 999), store.ErrInvalid))
}

func TestTodoSortIsPerUser(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	sort, err := s.TodoSortFor(ctx(t), 1, l.ID)
	is.NoErr(err)
	is.Equal(sort, store.SortByDate)
	is.NoErr(s.SetTodoSort(ctx(t), hh, 1, l.ID, store.SortManual))
	sort, err = s.TodoSortFor(ctx(t), 1, l.ID)
	is.NoErr(err)
	is.Equal(sort, store.SortManual)
	other := newUser(t, s, "other@example.com")
	sort, err = s.TodoSortFor(ctx(t), other.ID, l.ID)
	is.NoErr(err)
	is.Equal(sort, store.SortByDate)
	is.True(errors.Is(s.SetTodoSort(ctx(t), hh, 1, l.ID, "random"), store.ErrInvalid))
}

func TestRemovedMemberLosesTheirTasks(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	erik := newUser(t, s, "erik@example.com")
	is.NoErr(s.Invite(ctx(t), 1, hh, erik.ID))
	pending, err := s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	_, err = s.AcceptInvitation(ctx(t), erik.ID, pending[0].ID)
	is.NoErr(err)

	l := newTodoList(t, s)
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: "Klipp gräset", AssigneeID: erik.ID})
	is.NoErr(err)
	mine, err := s.AssignedTasks(ctx(t), erik.ID, hh)
	is.NoErr(err)
	is.Equal(len(mine), 1)
	is.Equal(mine[0].ListName, "Hemmet")
	other, err := s.CreateHousehold(ctx(t), erik.ID, "Stugan")
	is.NoErr(err)
	mine, err = s.AssignedTasks(ctx(t), erik.ID, other.ID)
	is.NoErr(err)
	is.Equal(len(mine), 0) // only the household asked for

	is.NoErr(s.RemoveMember(ctx(t), 1, hh, erik.ID))
	is.Equal(getTask(t, s, l.ID, id).AssigneeID, int64(0))
	mine, err = s.AssignedTasks(ctx(t), erik.ID, hh)
	is.NoErr(err)
	is.Equal(len(mine), 0)
}

func TestTasksStayInTheirHousehold(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: "Hemligt"})
	is.NoErr(err)

	other := newUser(t, s, "other@example.com")
	theirs, err := s.CreateHousehold(ctx(t), other.ID, "Grannarna")
	is.NoErr(err)
	theirList, err := s.CreateTodoList(ctx(t), theirs.ID, "Deras")
	is.NoErr(err)

	// The other household cannot reach the task, not even through its own list.
	_, err = s.Task(ctx(t), theirs.ID, l.ID, id)
	is.Equal(err, store.ErrNotFound)
	_, err = s.Task(ctx(t), theirs.ID, theirList.ID, id)
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.DeleteTask(ctx(t), theirs.ID, theirList.ID, id), store.ErrNotFound)
	is.Equal(s.UpdateTask(ctx(t), theirs.ID, theirList.ID, id, store.TaskInput{Title: "x"}), store.ErrNotFound)
	_, err = s.CompleteTask(ctx(t), theirs.ID, theirList.ID, id, 0, other.ID, day(t, "2026-01-01"))
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.MoveTask(ctx(t), theirs.ID, theirList.ID, id, 0), store.ErrNotFound)
	_, err = s.CreateTask(ctx(t), theirs.ID, l.ID, other.ID, store.TaskInput{Title: "x"})
	is.True(errors.Is(err, store.ErrNotFound))
	is.True(errors.Is(s.SetTodoSort(ctx(t), theirs.ID, other.ID, l.ID, store.SortManual), store.ErrNotFound))
	open, err := s.OpenTasks(ctx(t), theirs.ID)
	is.NoErr(err)
	is.Equal(len(open), 0)
	is.Equal(getTask(t, s, l.ID, id).Title, "Hemligt")
}

func TestResetChecklist(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	l := newTodoList(t, s)
	is.True(!l.Checklist)
	is.NoErr(s.SetChecklist(ctx(t), hh, l.ID, true))
	l, err := s.TodoList(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.True(l.Checklist)

	today := day(t, "2026-12-05")
	var ids []int64
	for _, title := range []string{"Blöjor", "Nappar", "Extra body"} {
		id, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{Title: title})
		is.NoErr(err)
		ids = append(ids, id)
	}
	repeating, err := s.CreateTask(ctx(t), hh, l.ID, 1, store.TaskInput{
		Title: "Tvätta skötväskan", Planned: on(t, "2026-12-05"), Rule: &recur.Rule{Unit: recur.Monthly, Every: 1, From: recur.FromSchedule},
	})
	is.NoErr(err)
	for _, id := range ids[:2] {
		_, err := s.CompleteTask(ctx(t), hh, l.ID, id, 0, 1, today)
		is.NoErr(err)
	}
	_, err = s.CompleteTask(ctx(t), hh, l.ID, repeating, 0, 1, today)
	is.NoErr(err)

	n, err := s.ResetTodoList(ctx(t), hh, l.ID)
	is.NoErr(err)
	is.Equal(n, 2) // only the completed one-off tasks
	for _, id := range ids {
		is.True(!getTask(t, s, l.ID, id).Done())
	}
	is.Equal(getTask(t, s, l.ID, repeating).Planned.Date, day(t, "2027-01-05"))
	log, err := s.Completions(ctx(t), hh, l.ID, ids[0])
	is.NoErr(err)
	is.Equal(len(log), 1) // the log is kept

	// Completions and undos replayed from before the reset change nothing.
	changed, err := s.CompleteTask(ctx(t), hh, l.ID, ids[0], 0, 1, today)
	is.NoErr(err)
	is.True(!changed)
	changed, err = s.UncompleteTask(ctx(t), hh, l.ID, ids[0], 0)
	is.NoErr(err)
	is.True(!changed)
	// The next round works as usual.
	changed, err = s.CompleteTask(ctx(t), hh, l.ID, ids[0], 1, 1, today)
	is.NoErr(err)
	is.True(changed)

	// Lists of other households cannot be reset.
	_, err = s.ResetTodoList(ctx(t), hh+1, l.ID)
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.SetChecklist(ctx(t), hh+1, l.ID, false), store.ErrNotFound)
}

func TestShoppingTask(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	todo := newTodoList(t, s)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)

	id, created, err := s.ShoppingTask(ctx(t), hh, todo.ID, ica.ID, 1)
	is.NoErr(err)
	is.True(created)
	task := getTask(t, s, todo.ID, id)
	is.Equal(task.Title, "Handla på ICA")
	is.Equal(task.ShoppingListID, ica.ID)
	is.Equal(task.ShoppingListName, "ICA")

	// While it is open, asking again finds the same task.
	again, created, err := s.ShoppingTask(ctx(t), hh, todo.ID, ica.ID, 1)
	is.NoErr(err)
	is.True(!created)
	is.Equal(again, id)
	_, err = s.CompleteTask(ctx(t), hh, todo.ID, id, 0, 1, day(t, "2026-12-05"))
	is.NoErr(err)
	next, created, err := s.ShoppingTask(ctx(t), hh, todo.ID, ica.ID, 1)
	is.NoErr(err)
	is.True(created)
	is.True(next != id)

	// Lists of other households are not found.
	other, err := s.CreateHousehold(ctx(t), 1, "Stugan")
	is.NoErr(err)
	coop, err := s.CreateList(ctx(t), other.ID, "Coop")
	is.NoErr(err)
	_, _, err = s.ShoppingTask(ctx(t), hh, todo.ID, coop.ID, 1)
	is.True(errors.Is(err, store.ErrNotFound))
	_, _, err = s.ShoppingTask(ctx(t), other.ID, todo.ID, coop.ID, 1)
	is.True(errors.Is(err, store.ErrNotFound))
}

func TestCurrentHousehold(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	h, err := s.CurrentHousehold(ctx(t), 1)
	is.NoErr(err)
	is.Equal(h.ID, hh) // the only household

	other, err := s.CreateHousehold(ctx(t), 1, "Ö-stugan")
	is.NoErr(err)
	h, err = s.CurrentHousehold(ctx(t), 1)
	is.NoErr(err)
	is.Equal(h.ID, hh) // the first by name until one is chosen
	is.NoErr(s.SelectHousehold(ctx(t), 1, other.ID))
	h, err = s.CurrentHousehold(ctx(t), 1)
	is.NoErr(err)
	is.Equal(h.ID, other.ID)

	// Archiving the chosen household falls back to another one.
	is.NoErr(s.ArchiveHousehold(ctx(t), 1, other.ID))
	h, err = s.CurrentHousehold(ctx(t), 1)
	is.NoErr(err)
	is.Equal(h.ID, hh)

	// Households the user is not a member of cannot be chosen.
	stranger := newUser(t, s, "stranger@example.com")
	is.Equal(s.SelectHousehold(ctx(t), stranger.ID, hh), store.ErrNotFound)
	_, err = s.CurrentHousehold(ctx(t), stranger.ID)
	is.Equal(err, store.ErrNotFound)
}

func TestFinishingATripCompletesShoppingTasks(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	todo := newTodoList(t, s)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	id, _, err := s.ShoppingTask(ctx(t), hh, todo.ID, ica.ID, 1)
	is.NoErr(err)
	other, err := s.CreateTask(ctx(t), hh, todo.ID, 1, store.TaskInput{Title: "Städa"})
	is.NoErr(err)

	changed, err := s.CompleteShoppingTasks(ctx(t), hh, ica.ID, 1, day(t, "2026-12-06"))
	is.NoErr(err)
	is.Equal(changed, []int64{todo.ID})
	is.True(getTask(t, s, todo.ID, id).Done())
	is.True(!getTask(t, s, todo.ID, other).Done())

	// Nothing left to do the second time, nor in another household.
	changed, err = s.CompleteShoppingTasks(ctx(t), hh, ica.ID, 1, day(t, "2026-12-06"))
	is.NoErr(err)
	is.Equal(len(changed), 0)
	changed, err = s.CompleteShoppingTasks(ctx(t), hh+1, ica.ID, 1, day(t, "2026-12-06"))
	is.NoErr(err)
	is.Equal(len(changed), 0)
}

func TestSearchEntriesStayInTheirHousehold(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	ica, err := s.CreateList(ctx(t), hh, "ICA")
	is.NoErr(err)
	is.NoErr(s.AddStaple(ctx(t), hh, ica.ID, "Kaffe"))
	_, err = s.AddItem(ctx(t), hh, ica.ID, "Mjölk", "", 1)
	is.NoErr(err)
	todo := newTodoList(t, s)
	_, err = s.CreateTask(ctx(t), hh, todo.ID, 1, store.TaskInput{Title: "Städa"})
	is.NoErr(err)
	other, err := s.CreateHousehold(ctx(t), 1, "Stugan")
	is.NoErr(err)
	_, err = s.CreateList(ctx(t), other.ID, "Coop")
	is.NoErr(err)

	entries, err := s.SearchEntries(ctx(t), hh)
	is.NoErr(err)
	var names []string
	for _, e := range entries {
		names = append(names, string(e.Kind)+":"+e.Name)
	}
	is.Equal(names, []string{"list:ICA", "todo:Hemmet", "task:Städa", "item:Mjölk", "staple:Kaffe"})
}
