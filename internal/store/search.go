package store

import (
	"context"
	"fmt"
)

// SearchKind is what a search entry is.
type SearchKind string

// Search entry kinds, in the order they are offered when they score the same.
const (
	SearchList     SearchKind = "list"
	SearchTodoList SearchKind = "todo"
	SearchTask     SearchKind = "task"
	SearchItem     SearchKind = "item"
	SearchStaple   SearchKind = "staple"
)

// SearchEntry is something in a household that can be searched for: a list,
// a to-do list, an open task, an item on a list or a staple.
type SearchEntry struct {
	Kind SearchKind
	ID   int64
	Name string
	// ParentID and ParentName are the list the entry belongs to; for lists
	// themselves they are the list.
	ParentID   int64
	ParentName string
	// Checked is set for items already in the basket.
	Checked bool
}

// SearchEntries returns everything in the household that can be searched
// for. Matching is done by the caller, so that only the best matches leave
// the server.
func (s *Store) SearchEntries(ctx context.Context, householdID int64) ([]SearchEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT 'list', l.id, l.name, l.id, l.name, 0
		FROM lists l WHERE l.household_id = ?1
		UNION ALL
		SELECT 'todo', tl.id, tl.name, tl.id, tl.name, 0
		FROM todo_lists tl WHERE tl.household_id = ?1
		UNION ALL
		SELECT 'task', t.id, t.title, tl.id, tl.name, 0
		FROM tasks t JOIN todo_lists tl ON tl.id = t.todo_list_id
		WHERE tl.household_id = ?1 AND t.done_at IS NULL
		UNION ALL
		SELECT 'item', i.id, i.name, l.id, l.name, i.checked
		FROM items i JOIN trips tr ON tr.id = i.trip_id AND tr.status <> 'finished'
		JOIN lists l ON l.id = tr.list_id
		WHERE l.household_id = ?1
		UNION ALL
		SELECT 'staple', st.id, st.name, l.id, l.name, 0
		FROM staples st JOIN lists l ON l.id = st.list_id
		WHERE l.household_id = ?1`, householdID)
	if err != nil {
		return nil, fmt.Errorf("query search entries: %w", err)
	}
	defer rows.Close()
	var entries []SearchEntry
	for rows.Next() {
		var e SearchEntry
		if err := rows.Scan(&e.Kind, &e.ID, &e.Name, &e.ParentID, &e.ParentName, &e.Checked); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
