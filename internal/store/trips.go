package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// TripStatus is the state of a shopping trip.
type TripStatus string

// Trip statuses. A trip starts as planned while the list is being written,
// becomes active while shopping and is finished when shopping is stopped.
const (
	TripPlanned  TripStatus = "planned"
	TripActive   TripStatus = "active"
	TripFinished TripStatus = "finished"
)

// Trip is one round of shopping for a list.
type Trip struct {
	ID        int64
	ListID    int64
	Status    TripStatus
	CreatedAt time.Time
	StartedAt time.Time
	EndedAt   time.Time
	// Cost is what the trip cost in öre, or nil if it was not entered.
	Cost *int64
}

// Duration returns how long the trip took, or zero if it has not ended.
func (t Trip) Duration() time.Duration {
	if t.StartedAt.IsZero() || t.EndedAt.IsZero() {
		return 0
	}
	return t.EndedAt.Sub(t.StartedAt)
}

// Item is something to buy during a trip.
type Item struct {
	ID          int64
	TripID      int64
	Name        string
	Quantity    string
	AddedByID   int64
	AddedByName string
	Checked     bool
	CheckedAt   time.Time
	CreatedAt   time.Time
}

const tripColumns = `t.id, t.list_id, t.status, t.created_at, t.started_at, t.ended_at, t.cost`

// tripScan holds the scan targets of tripColumns.
type tripScan struct {
	t                      Trip
	created                int64
	started, stopped, cost sql.NullInt64
}

func (ts *tripScan) dest() []any {
	return []any{&ts.t.ID, &ts.t.ListID, &ts.t.Status, &ts.created, &ts.started, &ts.stopped, &ts.cost}
}

func (ts *tripScan) trip() Trip {
	t := ts.t
	t.CreatedAt = fromUnix(ts.created)
	t.StartedAt = fromNullUnix(ts.started)
	t.EndedAt = fromNullUnix(ts.stopped)
	if ts.cost.Valid {
		cost := ts.cost.Int64
		t.Cost = &cost
	}
	return t
}

func scanTrip(row scanner) (Trip, error) {
	var ts tripScan
	if err := row.Scan(ts.dest()...); err != nil {
		return Trip{}, err
	}
	return ts.trip(), nil
}

func nullCost(cost *int64) (sql.NullInt64, error) {
	if cost == nil {
		return sql.NullInt64{}, nil
	}
	if *cost < 0 {
		return sql.NullInt64{}, fmt.Errorf("%w: cost cannot be negative", ErrInvalid)
	}
	return sql.NullInt64{Int64: *cost, Valid: true}, nil
}

func createPlannedTrip(ctx context.Context, tx *sql.Tx, listID int64, now time.Time) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx,
		`INSERT INTO trips (list_id, status, created_at) VALUES (?, ?, ?) RETURNING id`,
		listID, TripPlanned, unix(now)).Scan(&id)
	return id, err
}

// CurrentTrip returns the open (planned or active) trip of a list.
func (s *Store) CurrentTrip(ctx context.Context, householdID, listID int64) (Trip, error) {
	return currentTrip(ctx, s.db, householdID, listID)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func currentTrip(ctx context.Context, q querier, householdID, listID int64) (Trip, error) {
	row := q.QueryRowContext(ctx, `
		SELECT `+tripColumns+`
		FROM trips t
		JOIN lists l ON l.id = t.list_id
		WHERE t.list_id = ? AND l.household_id = ? AND t.status <> 'finished'`,
		listID, householdID)
	t, err := scanTrip(row)
	if err != nil {
		return Trip{}, notFound(err)
	}
	return t, nil
}

// Trip returns a trip of a list.
func (s *Store) Trip(ctx context.Context, householdID, listID, tripID int64) (Trip, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+tripColumns+`
		FROM trips t
		JOIN lists l ON l.id = t.list_id
		WHERE t.id = ? AND t.list_id = ? AND l.household_id = ?`,
		tripID, listID, householdID)
	t, err := scanTrip(row)
	if err != nil {
		return Trip{}, notFound(err)
	}
	return t, nil
}

// StartTrip marks the planned trip of a list as active.
func (s *Store) StartTrip(ctx context.Context, householdID, listID int64) (Trip, error) {
	var trip Trip
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		t, err := currentTrip(ctx, tx, householdID, listID)
		if err != nil {
			return err
		}
		if t.Status != TripPlanned {
			return fmt.Errorf("%w: trip is already active", ErrConflict)
		}
		now := s.now()
		if _, err := tx.ExecContext(ctx,
			`UPDATE trips SET status = ?, started_at = ? WHERE id = ?`,
			TripActive, unix(now), t.ID); err != nil {
			return err
		}
		t.Status = TripActive
		t.StartedAt = fromUnix(unix(now))
		trip = t
		return nil
	})
	return trip, err
}

// StopTrip finishes the active trip of a list and opens a new planned trip.
// Items that were not checked off are moved to the new trip. Cost is what the
// finished trip cost in öre and may be nil.
func (s *Store) StopTrip(ctx context.Context, householdID, listID int64, cost *int64) (Trip, error) {
	costValue, err := nullCost(cost)
	if err != nil {
		return Trip{}, err
	}
	var next Trip
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		t, err := currentTrip(ctx, tx, householdID, listID)
		if err != nil {
			return err
		}
		if t.Status != TripActive {
			return fmt.Errorf("%w: trip is not active", ErrConflict)
		}
		now := s.now()
		if _, err := tx.ExecContext(ctx,
			`UPDATE trips SET status = ?, ended_at = ?, cost = ? WHERE id = ?`,
			TripFinished, unix(now), costValue, t.ID); err != nil {
			return err
		}
		nextID, err := createPlannedTrip(ctx, tx, listID, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE items SET trip_id = ? WHERE trip_id = ? AND checked = 0`,
			nextID, t.ID); err != nil {
			return err
		}
		next, err = currentTrip(ctx, tx, householdID, listID)
		return err
	})
	return next, err
}

// SetTripCost changes what a finished trip cost. A nil cost clears it.
func (s *Store) SetTripCost(ctx context.Context, householdID, listID, tripID int64, cost *int64) error {
	costValue, err := nullCost(cost)
	if err != nil {
		return err
	}
	return requireAffected(s.db.ExecContext(ctx, `
		UPDATE trips SET cost = ?
		WHERE id = ? AND list_id = ? AND status = 'finished'
		  AND list_id IN (SELECT id FROM lists WHERE household_id = ?)`,
		costValue, tripID, listID, householdID))
}

// FinishedTrips returns the finished trips of a list, newest first, together
// with how many items were bought on each.
func (s *Store) FinishedTrips(ctx context.Context, householdID, listID int64) ([]TripSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+tripColumns+`, COUNT(i.id)
		FROM trips t
		JOIN lists l ON l.id = t.list_id
		LEFT JOIN items i ON i.trip_id = t.id AND i.checked = 1
		WHERE t.list_id = ? AND l.household_id = ? AND t.status = 'finished'
		GROUP BY t.id
		ORDER BY t.ended_at DESC, t.id DESC`, listID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query finished trips: %w", err)
	}
	defer rows.Close()

	var trips []TripSummary
	for rows.Next() {
		var (
			scan  tripScan
			count int
		)
		if err := rows.Scan(append(scan.dest(), &count)...); err != nil {
			return nil, err
		}
		trips = append(trips, TripSummary{Trip: scan.trip(), ItemCount: count})
	}
	return trips, rows.Err()
}

// TripSummary is a trip with the number of items bought.
type TripSummary struct {
	Trip
	ItemCount int
}

// Items returns the items of a trip: unchecked items first in the order they
// were added, followed by checked items in the order they were checked off.
func (s *Store) Items(ctx context.Context, householdID, tripID int64) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.trip_id, i.name, i.quantity, COALESCE(i.added_by, 0), COALESCE(u.name, ''),
		       i.checked, i.checked_at, i.created_at
		FROM items i
		JOIN trips t ON t.id = i.trip_id
		JOIN lists l ON l.id = t.list_id
		LEFT JOIN users u ON u.id = i.added_by
		WHERE i.trip_id = ? AND l.household_id = ?
		ORDER BY i.checked, i.checked_at, i.created_at, i.id`, tripID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	defer rows.Close()

	var items []Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func scanItem(row scanner) (Item, error) {
	var (
		it        Item
		checkedAt sql.NullInt64
		created   int64
	)
	err := row.Scan(&it.ID, &it.TripID, &it.Name, &it.Quantity, &it.AddedByID, &it.AddedByName,
		&it.Checked, &checkedAt, &created)
	if err != nil {
		return Item{}, err
	}
	it.CheckedAt = fromNullUnix(checkedAt)
	it.CreatedAt = fromUnix(created)
	return it, nil
}

// AddItem adds an item to the open trip of a list. If an unchecked item with
// the same name is already on the trip, its quantity is updated instead (when
// a quantity is given) so that the list does not get duplicates.
func (s *Store) AddItem(ctx context.Context, householdID, listID int64, name, quantity string, userID int64) (int64, error) {
	name, err := validName(name)
	if err != nil {
		return 0, err
	}
	quantity = cleanName(quantity)
	if len([]rune(quantity)) > 30 {
		return 0, fmt.Errorf("%w: quantity is too long", ErrInvalid)
	}

	var id int64
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		t, err := currentTrip(ctx, tx, householdID, listID)
		if err != nil {
			return err
		}
		id, err = findUncheckedItem(ctx, tx, t.ID, name)
		if err != nil {
			return err
		}
		if id != 0 {
			if quantity == "" {
				return nil
			}
			_, err = tx.ExecContext(ctx, `UPDATE items SET quantity = ? WHERE id = ?`, quantity, id)
			return err
		}

		var addedBy sql.NullInt64
		if userID != 0 {
			addedBy = sql.NullInt64{Int64: userID, Valid: true}
		}
		return tx.QueryRowContext(ctx, `
			INSERT INTO items (trip_id, name, quantity, added_by, created_at)
			VALUES (?, ?, ?, ?, ?)
			RETURNING id`,
			t.ID, name, quantity, addedBy, unix(s.now())).Scan(&id)
	})
	if err != nil {
		return 0, fmt.Errorf("add item: %w", err)
	}
	return id, nil
}

// AddStapleItem adds a staple of the list to its open trip.
func (s *Store) AddStapleItem(ctx context.Context, householdID, listID, stapleID, userID int64) (int64, error) {
	st, err := s.staple(ctx, householdID, listID, stapleID)
	if err != nil {
		return 0, err
	}
	return s.AddItem(ctx, householdID, listID, st.Name, "", userID)
}

// SetItemChecked checks or unchecks an item on the open trip of a list.
func (s *Store) SetItemChecked(ctx context.Context, householdID, listID, itemID int64, checked bool) error {
	var checkedAt sql.NullInt64
	if checked {
		checkedAt = sql.NullInt64{Int64: unix(s.now()), Valid: true}
	}
	return requireAffected(s.db.ExecContext(ctx, `
		UPDATE items SET checked = ?, checked_at = ?
		WHERE id = ? AND trip_id IN (
			SELECT t.id FROM trips t JOIN lists l ON l.id = t.list_id
			WHERE t.list_id = ? AND l.household_id = ? AND t.status <> 'finished')`,
		checked, checkedAt, itemID, listID, householdID))
}

// DeleteItem removes an item from the open trip of a list.
func (s *Store) DeleteItem(ctx context.Context, householdID, listID, itemID int64) error {
	return requireAffected(s.db.ExecContext(ctx, `
		DELETE FROM items
		WHERE id = ? AND trip_id IN (
			SELECT t.id FROM trips t JOIN lists l ON l.id = t.list_id
			WHERE t.list_id = ? AND l.household_id = ? AND t.status <> 'finished')`,
		itemID, listID, householdID))
}

// Item returns a single item of a list.
func (s *Store) Item(ctx context.Context, householdID, listID, itemID int64) (Item, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.trip_id, i.name, i.quantity, COALESCE(i.added_by, 0), COALESCE(u.name, ''),
		       i.checked, i.checked_at, i.created_at
		FROM items i
		JOIN trips t ON t.id = i.trip_id
		JOIN lists l ON l.id = t.list_id
		LEFT JOIN users u ON u.id = i.added_by
		WHERE i.id = ? AND t.list_id = ? AND l.household_id = ?`,
		itemID, listID, householdID)
	it, err := scanItem(row)
	if err != nil {
		return Item{}, notFound(err)
	}
	return it, nil
}

// findUncheckedItem returns the id of an unchecked item on the trip with the
// given name, compared case-insensitively (including non-ASCII letters such as
// å, ä and ö, which SQLite's NOCASE does not fold), or 0 if there is none.
func findUncheckedItem(ctx context.Context, tx *sql.Tx, tripID int64, name string) (int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM items WHERE trip_id = ? AND checked = 0`, tripID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	key := NormalizeName(name)
	for rows.Next() {
		var (
			id       int64
			existing string
		)
		if err := rows.Scan(&id, &existing); err != nil {
			return 0, err
		}
		if NormalizeName(existing) == key {
			return id, nil
		}
	}
	return 0, rows.Err()
}

// NormalizeName returns the key used to compare item names case-insensitively.
func NormalizeName(name string) string { return strings.ToLower(cleanName(name)) }
