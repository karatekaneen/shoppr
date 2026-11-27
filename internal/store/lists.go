package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// List is a shopping list, e.g. one per store or purpose.
type List struct {
	ID          int64
	HouseholdID int64
	Name        string
	CreatedAt   time.Time
}

// Lists returns all lists in the household ordered by name.
func (s *Store) Lists(ctx context.Context, householdID int64) ([]List, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, household_id, name, created_at
		FROM lists
		WHERE household_id = ?
		ORDER BY name COLLATE NOCASE, id`, householdID)
	if err != nil {
		return nil, fmt.Errorf("query lists: %w", err)
	}
	defer rows.Close()

	var lists []List
	for rows.Next() {
		l, err := scanList(rows)
		if err != nil {
			return nil, err
		}
		lists = append(lists, l)
	}
	return lists, rows.Err()
}

// List returns a single list.
func (s *Store) List(ctx context.Context, householdID, listID int64) (List, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, household_id, name, created_at
		FROM lists
		WHERE id = ? AND household_id = ?`, listID, householdID)
	l, err := scanList(row)
	if err != nil {
		return List{}, notFound(err)
	}
	return l, nil
}

func scanList(row scanner) (List, error) {
	var (
		l       List
		created int64
	)
	if err := row.Scan(&l.ID, &l.HouseholdID, &l.Name, &created); err != nil {
		return List{}, err
	}
	l.CreatedAt = fromUnix(created)
	return l, nil
}

// CreateList creates a list together with its first, planned trip.
func (s *Store) CreateList(ctx context.Context, householdID int64, name string) (List, error) {
	name, err := validName(name)
	if err != nil {
		return List{}, err
	}
	now := s.now()
	l := List{HouseholdID: householdID, Name: name, CreatedAt: fromUnix(unix(now))}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO lists (household_id, name, created_at) VALUES (?, ?, ?) RETURNING id`,
			householdID, name, unix(now)).Scan(&l.ID)
		if err != nil {
			return err
		}
		_, err = createPlannedTrip(ctx, tx, l.ID, now)
		return err
	})
	if err != nil {
		return List{}, fmt.Errorf("create list: %w", err)
	}
	return l, nil
}

// ListOverview is a list with the state of its open trip.
type ListOverview struct {
	List
	Status TripStatus
	// Remaining is the number of unchecked items on the open trip.
	Remaining int
}

// ListOverviews returns all lists in the household with the state of their
// open trips, ordered by name.
func (s *Store) ListOverviews(ctx context.Context, householdID int64) ([]ListOverview, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, l.household_id, l.name, l.created_at, t.status, COUNT(i.id)
		FROM lists l
		JOIN trips t ON t.list_id = l.id AND t.status <> 'finished'
		LEFT JOIN items i ON i.trip_id = t.id AND i.checked = 0
		WHERE l.household_id = ?
		GROUP BY l.id, t.id
		ORDER BY l.name COLLATE NOCASE, l.id`, householdID)
	if err != nil {
		return nil, fmt.Errorf("query list overviews: %w", err)
	}
	defer rows.Close()

	var lists []ListOverview
	for rows.Next() {
		var (
			o       ListOverview
			created int64
		)
		if err := rows.Scan(&o.ID, &o.HouseholdID, &o.Name, &created, &o.Status, &o.Remaining); err != nil {
			return nil, err
		}
		o.CreatedAt = fromUnix(created)
		lists = append(lists, o)
	}
	return lists, rows.Err()
}

// RenameList changes the name of a list.
func (s *Store) RenameList(ctx context.Context, householdID, listID int64, name string) error {
	name, err := validName(name)
	if err != nil {
		return err
	}
	return requireAffected(s.db.ExecContext(ctx,
		`UPDATE lists SET name = ? WHERE id = ? AND household_id = ?`,
		name, listID, householdID))
}

// DeleteList deletes a list including its staples, trips and items.
func (s *Store) DeleteList(ctx context.Context, householdID, listID int64) error {
	return requireAffected(s.db.ExecContext(ctx,
		`DELETE FROM lists WHERE id = ? AND household_id = ?`, listID, householdID))
}

// Staple is an item that should always be at home, e.g. coffee or milk.
type Staple struct {
	ID     int64
	ListID int64
	Name   string
}

// Staples returns the staples of a list ordered by name.
func (s *Store) Staples(ctx context.Context, householdID, listID int64) ([]Staple, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT st.id, st.list_id, st.name
		FROM staples st
		JOIN lists l ON l.id = st.list_id
		WHERE st.list_id = ? AND l.household_id = ?
		ORDER BY st.name COLLATE NOCASE`, listID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query staples: %w", err)
	}
	defer rows.Close()

	var staples []Staple
	for rows.Next() {
		var st Staple
		if err := rows.Scan(&st.ID, &st.ListID, &st.Name); err != nil {
			return nil, err
		}
		staples = append(staples, st)
	}
	return staples, rows.Err()
}

// AddStaple adds a staple to a list. Adding an existing name is a no-op.
func (s *Store) AddStaple(ctx context.Context, householdID, listID int64, name string) error {
	name, err := validName(name)
	if err != nil {
		return err
	}
	staples, err := s.Staples(ctx, householdID, listID)
	if err != nil {
		return err
	}
	if _, err := s.List(ctx, householdID, listID); err != nil {
		return err
	}
	for _, st := range staples {
		if NormalizeName(st.Name) == NormalizeName(name) {
			return nil
		}
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO staples (list_id, name) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		listID, name)
	if err != nil {
		return fmt.Errorf("add staple: %w", err)
	}
	return nil
}

// DeleteStaple removes a staple from a list.
func (s *Store) DeleteStaple(ctx context.Context, householdID, listID, stapleID int64) error {
	return requireAffected(s.db.ExecContext(ctx, `
		DELETE FROM staples
		WHERE id = ? AND list_id = ?
		  AND list_id IN (SELECT id FROM lists WHERE household_id = ?)`,
		stapleID, listID, householdID))
}

// staple returns a single staple.
func (s *Store) staple(ctx context.Context, householdID, listID, stapleID int64) (Staple, error) {
	var st Staple
	err := s.db.QueryRowContext(ctx, `
		SELECT st.id, st.list_id, st.name
		FROM staples st
		JOIN lists l ON l.id = st.list_id
		WHERE st.id = ? AND st.list_id = ? AND l.household_id = ?`,
		stapleID, listID, householdID).Scan(&st.ID, &st.ListID, &st.Name)
	if err != nil {
		return Staple{}, notFound(err)
	}
	return st, nil
}
