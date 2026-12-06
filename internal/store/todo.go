package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
)

// TodoList is a household's list of tasks, e.g. "Hemmet" or "Bilen".
type TodoList struct {
	ID          int64
	HouseholdID int64
	Name        string
	// Checklist keeps completed tasks under "Klart" until the list is reset,
	// for lists that are used again and again, like a packing list.
	Checklist bool
	CreatedAt time.Time
}

// TodoLists returns the to-do lists of a household ordered by name.
func (s *Store) TodoLists(ctx context.Context, householdID int64) ([]TodoList, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, household_id, name, checklist, created_at
		FROM todo_lists
		WHERE household_id = ?
		ORDER BY name COLLATE NOCASE, id`, householdID)
	if err != nil {
		return nil, fmt.Errorf("query to-do lists: %w", err)
	}
	defer rows.Close()

	var lists []TodoList
	for rows.Next() {
		l, err := scanTodoList(rows)
		if err != nil {
			return nil, err
		}
		lists = append(lists, l)
	}
	return lists, rows.Err()
}

// TodoList returns a single to-do list of a household.
func (s *Store) TodoList(ctx context.Context, householdID, listID int64) (TodoList, error) {
	return todoList(ctx, s.db, householdID, listID)
}

func todoList(ctx context.Context, q querier, householdID, listID int64) (TodoList, error) {
	l, err := scanTodoList(q.QueryRowContext(ctx, `
		SELECT id, household_id, name, checklist, created_at
		FROM todo_lists
		WHERE id = ? AND household_id = ?`, listID, householdID))
	if err != nil {
		return TodoList{}, notFound(err)
	}
	return l, nil
}

func scanTodoList(row scanner) (TodoList, error) {
	var (
		l       TodoList
		created int64
	)
	if err := row.Scan(&l.ID, &l.HouseholdID, &l.Name, &l.Checklist, &created); err != nil {
		return TodoList{}, err
	}
	l.CreatedAt = fromUnix(created)
	return l, nil
}

// TodoListForUser returns a to-do list in an active household the user is a
// member of, together with that household. Everything else is reported as
// not found.
func (s *Store) TodoListForUser(ctx context.Context, userID, listID int64) (TodoList, Household, error) {
	var householdID int64
	err := s.db.QueryRowContext(ctx, `SELECT household_id FROM todo_lists WHERE id = ?`, listID).Scan(&householdID)
	if err != nil {
		return TodoList{}, Household{}, notFound(err)
	}
	h, err := s.Household(ctx, userID, householdID)
	if err != nil {
		return TodoList{}, Household{}, err
	}
	l, err := s.TodoList(ctx, householdID, listID)
	return l, h, err
}

// CreateTodoList creates a to-do list in a household.
func (s *Store) CreateTodoList(ctx context.Context, householdID int64, name string) (TodoList, error) {
	name, err := validName(name)
	if err != nil {
		return TodoList{}, err
	}
	now := unix(s.now())
	l := TodoList{HouseholdID: householdID, Name: name, CreatedAt: fromUnix(now)}
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO todo_lists (household_id, name, created_at) VALUES (?, ?, ?) RETURNING id`,
		householdID, name, now).Scan(&l.ID)
	if err != nil {
		return TodoList{}, fmt.Errorf("create to-do list: %w", err)
	}
	return l, nil
}

// RenameTodoList changes the name of a to-do list.
func (s *Store) RenameTodoList(ctx context.Context, householdID, listID int64, name string) error {
	name, err := validName(name)
	if err != nil {
		return err
	}
	return requireAffected(s.db.ExecContext(ctx,
		`UPDATE todo_lists SET name = ? WHERE id = ? AND household_id = ?`, name, listID, householdID))
}

// DeleteTodoList deletes a to-do list with its tasks and their log.
func (s *Store) DeleteTodoList(ctx context.Context, householdID, listID int64) error {
	return requireAffected(s.db.ExecContext(ctx,
		`DELETE FROM todo_lists WHERE id = ? AND household_id = ?`, listID, householdID))
}

// SetChecklist makes a to-do list a checklist, or an ordinary list again.
func (s *Store) SetChecklist(ctx context.Context, householdID, listID int64, checklist bool) error {
	return requireAffected(s.db.ExecContext(ctx,
		`UPDATE todo_lists SET checklist = ? WHERE id = ? AND household_id = ?`, checklist, listID, householdID))
}

// ResetTodoList unchecks every completed one-off task of a list, so that a
// checklist can be used again. The log of who did what is kept, and each
// task's occurrence counter stays where it is, so that a completion replayed
// from before the reset does nothing. It returns how many tasks were reset.
func (s *Store) ResetTodoList(ctx context.Context, householdID, listID int64) (int, error) {
	if _, err := s.TodoList(ctx, householdID, listID); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE tasks SET done_at = NULL
		WHERE todo_list_id = ? AND done_at IS NOT NULL
			AND todo_list_id IN (SELECT id FROM todo_lists WHERE household_id = ?)`,
		listID, householdID)
	if err != nil {
		return 0, fmt.Errorf("reset to-do list: %w", err)
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// TodoSort is how a user sorts a to-do list.
type TodoSort string

const (
	// SortByDate groups tasks into overdue, today, upcoming and undated.
	SortByDate TodoSort = "date"
	// SortManual uses the order the household has arranged by hand.
	SortManual TodoSort = "manual"
)

// TodoSortFor returns how the user sorts the list. The default is by date.
func (s *Store) TodoSortFor(ctx context.Context, userID, listID int64) (TodoSort, error) {
	var sort TodoSort
	err := s.db.QueryRowContext(ctx,
		`SELECT sort FROM todo_list_prefs WHERE user_id = ? AND todo_list_id = ?`, userID, listID).Scan(&sort)
	if errors.Is(err, sql.ErrNoRows) {
		return SortByDate, nil
	}
	return sort, err
}

// SetTodoSort saves how the user sorts a list of the household.
func (s *Store) SetTodoSort(ctx context.Context, householdID, userID, listID int64, sort TodoSort) error {
	if sort != SortByDate && sort != SortManual {
		return fmt.Errorf("%w: unknown sort order", ErrInvalid)
	}
	if _, err := s.TodoList(ctx, householdID, listID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO todo_list_prefs (user_id, todo_list_id, sort) VALUES (?, ?, ?)
		ON CONFLICT (user_id, todo_list_id) DO UPDATE SET sort = excluded.sort`,
		userID, listID, sort)
	return err
}

// Task is something to do on a to-do list.
type Task struct {
	ID           int64
	ListID       int64
	Title        string
	Note         string
	AssigneeID   int64
	AssigneeName string
	// Planned is when someone means to do it; Deadline is when it must be done.
	Planned  recur.When
	Deadline recur.When
	// Rule is how the task repeats, or nil for a one-off task.
	Rule *recur.Rule
	// Anchor is the first date of a fixed schedule.
	Anchor recur.Date
	// Scheduled is the open occurrence as the rule generated it. It differs
	// from the planned date (or the deadline) when the occurrence was moved.
	Scheduled recur.Date
	// Occurrence counts completions. Completing occurrence n is idempotent.
	Occurrence int
	Position   int64
	// DoneAt is when a one-off task was completed.
	DoneAt    time.Time
	CreatedAt time.Time
	// LastDoneAt and LastDoneBy describe the latest completion, if any.
	LastDoneAt time.Time
	LastDoneBy string

	// ShoppingListID and ShoppingListName name the shopping list a
	// "Handla på" task was made from, if any.
	ShoppingListID   int64
	ShoppingListName string

	// Set by AssignedTasks only.
	ListName string

	deadlineOffset sql.NullInt64
}

// Input returns what a user can set on the task, as it is now.
func (t Task) Input() TaskInput {
	return TaskInput{Title: t.Title, Note: t.Note, AssigneeID: t.AssigneeID,
		Planned: t.Planned, Deadline: t.Deadline, Rule: t.Rule}
}

// Done reports whether a one-off task has been completed.
func (t Task) Done() bool { return !t.DoneAt.IsZero() }

// Repeats reports whether the task has a repeat rule.
func (t Task) Repeats() bool { return t.Rule != nil }

// primary is the date a repeat rule moves: the planned date, or the deadline
// when the task has no planned date.
func (t Task) primary() recur.When {
	if !t.Planned.IsZero() {
		return t.Planned
	}
	return t.Deadline
}

const taskColumns = `t.id, t.todo_list_id, t.title, t.note, COALESCE(t.assignee_id, 0), COALESCE(au.name, ''),
	t.planned_date, t.planned_time, t.deadline_date, t.deadline_time,
	t.repeat_unit, t.repeat_every, t.repeat_weekdays, t.repeat_monthday, t.repeat_from,
	t.repeat_anchor, t.scheduled_date, t.deadline_offset, t.occurrence, t.position,
	t.done_at, t.created_at, lc.done_at, COALESCE(lu.name, ''),
	COALESCE(sl.id, 0), COALESCE(sl.name, '')`

// taskJoins adds the assignee and the latest completion to a query on tasks t
// joined with their list l.
const taskJoins = `
	JOIN todo_lists l ON l.id = t.todo_list_id
	LEFT JOIN users au ON au.id = t.assignee_id
	LEFT JOIN task_completions lc ON lc.id = (
		SELECT c.id FROM task_completions c WHERE c.task_id = t.id ORDER BY c.occurrence DESC LIMIT 1)
	LEFT JOIN users lu ON lu.id = lc.done_by
	LEFT JOIN lists sl ON sl.id = t.shopping_list_id AND sl.household_id = l.household_id`

func scanTask(row scanner, extra ...any) (Task, error) {
	var (
		t                                     Task
		plannedDate, deadlineDate, unit, from sql.NullString
		anchor, scheduled                     sql.NullString
		plannedTime, deadlineTime, every      sql.NullInt64
		weekdays, monthday                    int
		doneAt, lastDoneAt                    sql.NullInt64
		created                               int64
	)
	dest := []any{&t.ID, &t.ListID, &t.Title, &t.Note, &t.AssigneeID, &t.AssigneeName,
		&plannedDate, &plannedTime, &deadlineDate, &deadlineTime,
		&unit, &every, &weekdays, &monthday, &from,
		&anchor, &scheduled, &t.deadlineOffset, &t.Occurrence, &t.Position,
		&doneAt, &created, &lastDoneAt, &t.LastDoneBy, &t.ShoppingListID, &t.ShoppingListName}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return Task{}, err
	}
	var err error
	if t.Planned, err = whenFromDB(plannedDate, plannedTime); err != nil {
		return Task{}, err
	}
	if t.Deadline, err = whenFromDB(deadlineDate, deadlineTime); err != nil {
		return Task{}, err
	}
	if unit.Valid {
		t.Rule = &recur.Rule{
			Unit:     recur.Unit(unit.String),
			Every:    int(every.Int64),
			Weekdays: recur.Weekdays(weekdays),
			MonthDay: monthday,
			From:     recur.From(from.String),
		}
	}
	if t.Anchor, err = recur.ParseDate(anchor.String); err != nil {
		return Task{}, err
	}
	if t.Scheduled, err = recur.ParseDate(scheduled.String); err != nil {
		return Task{}, err
	}
	t.DoneAt = fromNullUnix(doneAt)
	t.CreatedAt = fromUnix(created)
	t.LastDoneAt = fromNullUnix(lastDoneAt)
	return t, nil
}

func whenFromDB(d sql.NullString, minute sql.NullInt64) (recur.When, error) {
	date, err := recur.ParseDate(d.String)
	if err != nil || date.IsZero() {
		return recur.When{Minute: recur.NoTime}, err
	}
	w := recur.NewWhen(date)
	if minute.Valid {
		w.Minute = int(minute.Int64)
	}
	return w, nil
}

func nullDate(d recur.Date) sql.NullString {
	return sql.NullString{String: d.String(), Valid: !d.IsZero()}
}

func nullMinute(w recur.When) sql.NullInt64 {
	return sql.NullInt64{Int64: int64(w.Minute), Valid: w.HasTime()}
}

// Tasks returns the tasks of a list that are still open, and the one-off
// tasks completed since doneSince, in the household's manual order.
func (s *Store) Tasks(ctx context.Context, householdID, listID int64, doneSince time.Time) ([]Task, error) {
	return s.queryTasks(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t`+taskJoins+`
		WHERE t.todo_list_id = ? AND l.household_id = ? AND (t.done_at IS NULL OR t.done_at >= ?)
		ORDER BY t.position, t.id`, listID, householdID, unix(doneSince))
}

// OpenTasks returns the open tasks of every to-do list in the household.
func (s *Store) OpenTasks(ctx context.Context, householdID int64) ([]Task, error) {
	return s.queryTasks(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t`+taskJoins+`
		WHERE l.household_id = ? AND t.done_at IS NULL
		ORDER BY t.position, t.id`, householdID)
}

// AssignedTasks returns the open tasks assigned to the user in a household,
// with the names of their lists.
func (s *Store) AssignedTasks(ctx context.Context, userID, householdID int64) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+taskColumns+`, l.name
		FROM tasks t`+taskJoins+`
		JOIN households h ON h.id = l.household_id AND h.archived_at IS NULL
		JOIN household_members m ON m.household_id = h.id AND m.user_id = ?
		WHERE t.assignee_id = ? AND t.done_at IS NULL AND h.id = ?
		ORDER BY t.position, t.id`, userID, userID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query assigned tasks: %w", err)
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		var listName string
		t, err := scanTask(rows, &listName)
		if err != nil {
			return nil, err
		}
		t.ListName = listName
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func (s *Store) queryTasks(ctx context.Context, query string, args ...any) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// Task returns a single task of a list.
func (s *Store) Task(ctx context.Context, householdID, listID, taskID int64) (Task, error) {
	return task(ctx, s.db, householdID, listID, taskID)
}

func task(ctx context.Context, q querier, householdID, listID, taskID int64) (Task, error) {
	t, err := scanTask(q.QueryRowContext(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t`+taskJoins+`
		WHERE t.id = ? AND t.todo_list_id = ? AND l.household_id = ?`, taskID, listID, householdID))
	if err != nil {
		return Task{}, notFound(err)
	}
	return t, nil
}

// TaskInput is what a user can set on a task.
type TaskInput struct {
	Title      string
	Note       string
	AssigneeID int64 // 0 for nobody
	Planned    recur.When
	Deadline   recur.When
	Rule       *recur.Rule
	// OnlyThisOccurrence keeps the schedule of a repeating task when its
	// dates change, so that only the open occurrence moves.
	OnlyThisOccurrence bool
}

const (
	maxTitle = 200
	maxNote  = 2000
)

// validate cleans and checks the input. The assignee is checked separately,
// against the household.
func (in *TaskInput) validate() error {
	in.Title = cleanName(in.Title)
	if in.Title == "" {
		return fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if len([]rune(in.Title)) > maxTitle {
		return fmt.Errorf("%w: title is too long", ErrInvalid)
	}
	if len([]rune(in.Note)) > maxNote {
		return fmt.Errorf("%w: note is too long", ErrInvalid)
	}
	for _, w := range []*recur.When{&in.Planned, &in.Deadline} {
		// The zero When is no date at all.
		if w.IsZero() && w.Minute == 0 {
			w.Minute = recur.NoTime
		}
		if w.Minute < recur.NoTime || w.Minute >= 24*60 {
			return fmt.Errorf("%w: invalid time of day", ErrInvalid)
		}
		if w.IsZero() && w.Minute != recur.NoTime {
			return fmt.Errorf("%w: a time needs a date", ErrInvalid)
		}
	}
	if in.Rule != nil {
		if err := in.Rule.Validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if in.Planned.IsZero() && in.Deadline.IsZero() {
			return fmt.Errorf("%w: a repeating task needs a date", ErrInvalid)
		}
	}
	return nil
}

func (in TaskInput) primary() recur.When {
	return Task{Planned: in.Planned, Deadline: in.Deadline}.primary()
}

// requireMember checks that the assignee, if any, belongs to the household.
func requireMember(ctx context.Context, tx *sql.Tx, householdID, userID int64) error {
	if userID == 0 {
		return nil
	}
	var one int
	err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM household_members WHERE household_id = ? AND user_id = ?`, householdID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: the assignee is not a member of the household", ErrInvalid)
	}
	return err
}

// schedule holds the repeat columns derived from the input.
type schedule struct {
	anchor, scheduled recur.Date
	offset            sql.NullInt64
}

// newSchedule starts a repeat schedule at the input's dates.
func newSchedule(in TaskInput) schedule {
	if in.Rule == nil {
		return schedule{}
	}
	p := in.primary().Date
	sc := schedule{anchor: p, scheduled: p}
	if !in.Planned.IsZero() && !in.Deadline.IsZero() {
		sc.offset = sql.NullInt64{Int64: int64(in.Planned.Date.DaysUntil(in.Deadline.Date)), Valid: true}
	}
	return sc
}

func nullUser(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

// ruleArgs returns the values of the repeat_* columns.
func ruleArgs(r *recur.Rule) []any {
	if r == nil {
		return []any{nil, nil, 0, 0, nil}
	}
	return []any{string(r.Unit), r.Every, int(r.Weekdays), r.MonthDay, string(r.From)}
}

// CreateTask adds a task last in the list's manual order.
func (s *Store) CreateTask(ctx context.Context, householdID, listID, userID int64, in TaskInput) (int64, error) {
	if err := in.validate(); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := todoList(ctx, tx, householdID, listID); err != nil {
			return err
		}
		if err := requireMember(ctx, tx, householdID, in.AssigneeID); err != nil {
			return err
		}
		sc := newSchedule(in)
		args := []any{listID, in.Title, in.Note, nullUser(in.AssigneeID),
			nullDate(in.Planned.Date), nullMinute(in.Planned), nullDate(in.Deadline.Date), nullMinute(in.Deadline)}
		args = append(args, ruleArgs(in.Rule)...)
		args = append(args, nullDate(sc.anchor), nullDate(sc.scheduled), sc.offset, listID, nullUser(userID), unix(s.now()))
		return tx.QueryRowContext(ctx, `
			INSERT INTO tasks (todo_list_id, title, note, assignee_id,
				planned_date, planned_time, deadline_date, deadline_time,
				repeat_unit, repeat_every, repeat_weekdays, repeat_monthday, repeat_from,
				repeat_anchor, scheduled_date, deadline_offset, position, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
				(SELECT COALESCE(MAX(position), 0) + 1 FROM tasks WHERE todo_list_id = ?), ?, ?)
			RETURNING id`, args...).Scan(&id)
	})
	if err != nil {
		return 0, fmt.Errorf("create task: %w", err)
	}
	return id, nil
}

// ShoppingTask adds "Handla på <list>" to a to-do list, linked to the
// shopping list. If the to-do list already has an open task for that
// shopping list, that task is returned instead and created is false.
func (s *Store) ShoppingTask(ctx context.Context, householdID, todoListID, shoppingListID, userID int64) (id int64, created bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := todoList(ctx, tx, householdID, todoListID); err != nil {
			return err
		}
		var name string
		err := tx.QueryRowContext(ctx,
			`SELECT name FROM lists WHERE id = ? AND household_id = ?`, shoppingListID, householdID).Scan(&name)
		if err != nil {
			return notFound(err)
		}
		err = tx.QueryRowContext(ctx, `
			SELECT id FROM tasks
			WHERE todo_list_id = ? AND shopping_list_id = ? AND done_at IS NULL
			ORDER BY id LIMIT 1`, todoListID, shoppingListID).Scan(&id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		created = true
		return tx.QueryRowContext(ctx, `
			INSERT INTO tasks (todo_list_id, title, shopping_list_id, position, created_by, created_at)
			VALUES (?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM tasks WHERE todo_list_id = ?), ?, ?)
			RETURNING id`,
			todoListID, "Handla på "+name, shoppingListID, todoListID, nullUser(userID), unix(s.now())).Scan(&id)
	})
	if err != nil {
		return 0, false, fmt.Errorf("create shopping task: %w", err)
	}
	return id, created, nil
}

// CompleteShoppingTasks completes the open "Handla på" tasks of a shopping
// list, e.g. when a trip on it is finished. It returns the to-do lists that
// changed.
func (s *Store) CompleteShoppingTasks(ctx context.Context, householdID, shoppingListID, userID int64, today recur.Date) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.todo_list_id, t.occurrence
		FROM tasks t JOIN todo_lists l ON l.id = t.todo_list_id
		WHERE t.shopping_list_id = ? AND l.household_id = ? AND t.done_at IS NULL`,
		shoppingListID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query shopping tasks: %w", err)
	}
	type open struct {
		id, list int64
		n        int
	}
	var tasks []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.id, &o.list, &o.n); err != nil {
			rows.Close()
			return nil, err
		}
		tasks = append(tasks, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var changed []int64
	for _, t := range tasks {
		ok, err := s.CompleteTask(ctx, householdID, t.list, t.id, t.n, userID, today)
		if err != nil {
			return changed, err
		}
		if ok && !slices.Contains(changed, t.list) {
			changed = append(changed, t.list)
		}
	}
	return changed, nil
}

// UpdateTask changes a task. Changing the repeat rule, or the dates of a
// repeating task without OnlyThisOccurrence, starts the schedule again from
// the new dates. With OnlyThisOccurrence and an unchanged rule only the open
// occurrence moves, and the next one is back on the schedule.
func (s *Store) UpdateTask(ctx context.Context, householdID, listID, taskID int64, in TaskInput) error {
	if err := in.validate(); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		old, err := task(ctx, tx, householdID, listID, taskID)
		if err != nil {
			return err
		}
		if err := requireMember(ctx, tx, householdID, in.AssigneeID); err != nil {
			return err
		}
		sc := newSchedule(in)
		sameRule := in.Rule != nil && old.Rule != nil && *in.Rule == *old.Rule
		datesChanged := in.Planned != old.Planned || in.Deadline != old.Deadline
		if sameRule && (in.OnlyThisOccurrence || !datesChanged) {
			sc = schedule{anchor: old.Anchor, scheduled: old.Scheduled, offset: old.deadlineOffset}
			// The open occurrence lost the date the rule moves.
			if old.Planned.IsZero() != in.Planned.IsZero() {
				sc = newSchedule(in)
			}
		}
		args := []any{in.Title, in.Note, nullUser(in.AssigneeID),
			nullDate(in.Planned.Date), nullMinute(in.Planned), nullDate(in.Deadline.Date), nullMinute(in.Deadline)}
		args = append(args, ruleArgs(in.Rule)...)
		args = append(args, nullDate(sc.anchor), nullDate(sc.scheduled), sc.offset, taskID)
		_, err = tx.ExecContext(ctx, `
			UPDATE tasks SET title = ?, note = ?, assignee_id = ?,
				planned_date = ?, planned_time = ?, deadline_date = ?, deadline_time = ?,
				repeat_unit = ?, repeat_every = ?, repeat_weekdays = ?, repeat_monthday = ?, repeat_from = ?,
				repeat_anchor = ?, scheduled_date = ?, deadline_offset = ?
			WHERE id = ?`, args...)
		return err
	})
}

// DeleteTask deletes a task and its log.
func (s *Store) DeleteTask(ctx context.Context, householdID, listID, taskID int64) error {
	return requireAffected(s.db.ExecContext(ctx, `
		DELETE FROM tasks
		WHERE id = ? AND todo_list_id = ?
		  AND todo_list_id IN (SELECT id FROM todo_lists WHERE household_id = ?)`,
		taskID, listID, householdID))
}

// CompleteTask completes occurrence n of a task on today's date. A one-off
// task is marked done; a repeating task moves on to its next occurrence.
// Completing an occurrence that is no longer open does nothing, so a request
// replayed after being offline, or sent by two people at once, is harmless.
// It reports whether the task changed.
func (s *Store) CompleteTask(ctx context.Context, householdID, listID, taskID int64, n int, userID int64, today recur.Date) (bool, error) {
	changed := false
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		t, err := task(ctx, tx, householdID, listID, taskID)
		if err != nil {
			return err
		}
		if t.Occurrence != n || t.Done() {
			return nil
		}
		now := unix(s.now())
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO task_completions (task_id, occurrence, done_by, done_at,
				prev_planned_date, prev_planned_time, prev_deadline_date, prev_deadline_time, prev_scheduled)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.ID, n, nullUser(userID), now,
			nullDate(t.Planned.Date), nullMinute(t.Planned), nullDate(t.Deadline.Date), nullMinute(t.Deadline),
			nullDate(t.Scheduled)); err != nil {
			return err
		}
		changed = true
		if t.Rule == nil {
			_, err := tx.ExecContext(ctx,
				`UPDATE tasks SET done_at = ?, occurrence = occurrence + 1 WHERE id = ?`, now, t.ID)
			return err
		}

		planned, deadline, next := t.nextOccurrence(today)
		_, err = tx.ExecContext(ctx, `
			UPDATE tasks SET planned_date = ?, planned_time = ?, deadline_date = ?, deadline_time = ?,
				scheduled_date = ?, occurrence = occurrence + 1
			WHERE id = ?`,
			nullDate(planned.Date), nullMinute(planned), nullDate(deadline.Date), nullMinute(deadline),
			nullDate(next), t.ID)
		return err
	})
	return changed, err
}

// nextOccurrence returns the dates of a repeating task's next occurrence.
// The deadline keeps its distance from the planned date and both keep their
// times of day.
func (t Task) nextOccurrence(today recur.Date) (planned, deadline recur.When, next recur.Date) {
	scheduled := t.Scheduled
	if scheduled.IsZero() {
		scheduled = t.primary().Date
	}
	anchor := t.Anchor
	if anchor.IsZero() {
		anchor = scheduled
	}
	next = t.Rule.Next(anchor, scheduled, today)
	if t.Planned.IsZero() {
		return recur.When{}, recur.When{Date: next, Minute: t.Deadline.Minute}, next
	}
	planned = recur.When{Date: next, Minute: t.Planned.Minute}
	if !t.Deadline.IsZero() {
		offset := scheduled.DaysUntil(t.Deadline.Date)
		if t.deadlineOffset.Valid {
			offset = int(t.deadlineOffset.Int64)
		}
		deadline = recur.When{Date: next.AddDays(offset), Minute: t.Deadline.Minute}
	}
	return planned, deadline, next
}

// UncompleteTask undoes the completion of occurrence n, provided it is the
// latest one: the task gets back the dates it had and the log entry goes.
// Anything else does nothing, so the request is safe to replay.
func (s *Store) UncompleteTask(ctx context.Context, householdID, listID, taskID int64, n int) (bool, error) {
	changed := false
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		t, err := task(ctx, tx, householdID, listID, taskID)
		if err != nil {
			return err
		}
		// A one-off task that is open again, e.g. after its list was reset,
		// has nothing to undo.
		if t.Occurrence != n+1 || (t.Rule == nil && !t.Done()) {
			return nil
		}
		var (
			id                        int64
			plannedDate, deadlineDate sql.NullString
			plannedTime, deadlineTime sql.NullInt64
			scheduled                 sql.NullString
		)
		err = tx.QueryRowContext(ctx, `
			SELECT id, prev_planned_date, prev_planned_time, prev_deadline_date, prev_deadline_time, prev_scheduled
			FROM task_completions WHERE task_id = ? AND occurrence = ?`, t.ID, n).
			Scan(&id, &plannedDate, &plannedTime, &deadlineDate, &deadlineTime, &scheduled)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_completions WHERE id = ?`, id); err != nil {
			return err
		}
		changed = true
		_, err = tx.ExecContext(ctx, `
			UPDATE tasks SET done_at = NULL, occurrence = ?,
				planned_date = ?, planned_time = ?, deadline_date = ?, deadline_time = ?, scheduled_date = ?
			WHERE id = ?`,
			n, plannedDate, plannedTime, deadlineDate, deadlineTime, scheduled, t.ID)
		return err
	})
	return changed, err
}

// MoveTask places a task directly after another task in the list's manual
// order, or first when afterID is 0.
func (s *Store) MoveTask(ctx context.Context, householdID, listID, taskID, afterID int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := task(ctx, tx, householdID, listID, taskID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx,
			`SELECT id FROM tasks WHERE todo_list_id = ? ORDER BY position, id`, listID)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			if id != taskID {
				ids = append(ids, id)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		at := 0
		if afterID != 0 {
			i := slices.Index(ids, afterID)
			if i < 0 {
				return fmt.Errorf("%w: unknown task to place after", ErrInvalid)
			}
			at = i + 1
		}
		ids = slices.Insert(ids, at, taskID)
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE tasks SET position = ? WHERE id = ?`, i+1, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// Completion is an entry in a task's log.
type Completion struct {
	Occurrence int
	DoneByName string
	DoneAt     time.Time
}

// Completions returns the log of a task, newest first.
func (s *Store) Completions(ctx context.Context, householdID, listID, taskID int64) ([]Completion, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.occurrence, COALESCE(u.name, ''), c.done_at
		FROM task_completions c
		JOIN tasks t ON t.id = c.task_id
		JOIN todo_lists l ON l.id = t.todo_list_id
		LEFT JOIN users u ON u.id = c.done_by
		WHERE c.task_id = ? AND t.todo_list_id = ? AND l.household_id = ?
		ORDER BY c.occurrence DESC`, taskID, listID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query completions: %w", err)
	}
	defer rows.Close()
	var log []Completion
	for rows.Next() {
		var (
			c    Completion
			done int64
		)
		if err := rows.Scan(&c.Occurrence, &c.DoneByName, &done); err != nil {
			return nil, err
		}
		c.DoneAt = fromUnix(done)
		log = append(log, c)
	}
	return log, rows.Err()
}
