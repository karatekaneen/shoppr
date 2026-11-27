package store

import (
	"context"
	"database/sql"
	"fmt"
)

// orderTrips is how many recent trips the learned store order is based on.
const orderTrips = 20

// StoreOrder is the order items are usually picked up in a store, learned
// from the order they were checked off on recent finished trips.
type StoreOrder struct {
	// position is each item's average relative position, 0 first and 1 last.
	position map[string]float64
	// before counts, for each pair of items, the trips where the first was
	// checked off before the second.
	before map[[2]string]int
}

// Knows reports whether the item has been checked off on a recent trip.
func (o StoreOrder) Knows(name string) bool {
	_, ok := o.position[NormalizeName(name)]
	return ok
}

// Rank returns a sort key for each known name among names: lower comes first.
// Every item is compared pairwise with every other item in the history, on
// the trips where both were bought, and scored by the share of them it comes
// before. Comparing against the whole history, not
// only against the names asked for, places two items correctly even when they
// were never bought together. The average position only breaks ties.
func (o StoreOrder) Rank(names []string) map[string]float64 {
	rank := map[string]float64{}
	for _, name := range names {
		key := NormalizeName(name)
		if _, ok := o.position[key]; !ok {
			continue
		}
		if _, done := rank[key]; done {
			continue
		}
		// The share of compared items this one comes before, minus the share
		// it comes after: from 1 (always first) to -1 (always last). A share,
		// not a count, so items seen in small baskets are not favoured.
		wins, compared := 0, 0
		for other := range o.position {
			d := o.before[[2]string{key, other}] - o.before[[2]string{other, key}]
			switch {
			case d > 0:
				wins++
			case d < 0:
				wins--
			}
			if other != key && o.before[[2]string{key, other}]+o.before[[2]string{other, key}] > 0 {
				compared++
			}
		}
		score := 0.0
		if compared > 0 {
			score = float64(wins) / float64(compared)
		}
		// The position (0 to 1) only orders items with the same score.
		rank[key] = -score*1000 + o.position[key]
	}
	return rank
}

// LearnStoreOrder learns the store order of a list from its recent trips.
func (s *Store) LearnStoreOrder(ctx context.Context, householdID, listID int64) (StoreOrder, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.trip_id, i.name
		FROM items i
		JOIN trips t ON t.id = i.trip_id
		JOIN lists l ON l.id = t.list_id
		WHERE t.list_id = ? AND l.household_id = ? AND t.status = 'finished'
		  AND i.checked = 1 AND i.checked_at IS NOT NULL
		  AND t.id IN (
			SELECT id FROM trips WHERE list_id = ? AND status = 'finished'
			ORDER BY ended_at DESC, id DESC LIMIT ?)
		ORDER BY i.trip_id, i.checked_at, i.id`, listID, householdID, listID, orderTrips)
	if err != nil {
		return StoreOrder{}, fmt.Errorf("query check-off order: %w", err)
	}
	defer rows.Close()

	var trips [][]string
	lastTrip := int64(-1)
	for rows.Next() {
		var (
			tripID int64
			name   string
		)
		if err := rows.Scan(&tripID, &name); err != nil {
			return StoreOrder{}, err
		}
		if tripID != lastTrip {
			trips = append(trips, nil)
			lastTrip = tripID
		}
		trips[len(trips)-1] = append(trips[len(trips)-1], name)
	}
	if err := rows.Err(); err != nil {
		return StoreOrder{}, err
	}
	return NewStoreOrder(trips), nil
}

// NewStoreOrder learns from trips, each being the item names in the order they
// were checked off. Trips with a single item say nothing about order.
func NewStoreOrder(trips [][]string) StoreOrder {
	o := StoreOrder{position: map[string]float64{}, before: map[[2]string]int{}}
	sum := map[string]float64{}
	count := map[string]int{}
	for _, trip := range trips {
		if len(trip) < 2 {
			continue
		}
		keys := make([]string, len(trip))
		for i, name := range trip {
			keys[i] = NormalizeName(name)
			sum[keys[i]] += float64(i) / float64(len(trip)-1)
			count[keys[i]]++
		}
		for i := range keys {
			for j := i + 1; j < len(keys); j++ {
				o.before[[2]string{keys[i], keys[j]}]++
			}
		}
	}
	for key, total := range sum {
		o.position[key] = total / float64(count[key])
	}
	return o
}

// MoveItem moves an unchecked item from the open trip of one list to the open
// trip of another list in the same household. If the target already has an
// unchecked item with the same name, the two are merged. It returns the id of
// the item on the target list.
func (s *Store) MoveItem(ctx context.Context, householdID, fromListID, itemID, toListID int64) (int64, error) {
	if fromListID == toListID {
		return 0, fmt.Errorf("%w: the item is already on that list", ErrInvalid)
	}
	var movedID int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		from, err := currentTrip(ctx, tx, householdID, fromListID)
		if err != nil {
			return err
		}
		to, err := currentTrip(ctx, tx, householdID, toListID)
		if err != nil {
			return err // also when the target list is in another household
		}
		var (
			name, quantity string
		)
		err = tx.QueryRowContext(ctx,
			`SELECT name, quantity FROM items WHERE id = ? AND trip_id = ? AND checked = 0`,
			itemID, from.ID).Scan(&name, &quantity)
		if err != nil {
			return notFound(err)
		}

		existing, err := findUncheckedItem(ctx, tx, to.ID, name)
		if err != nil {
			return err
		}
		if existing != 0 {
			if quantity != "" {
				if _, err := tx.ExecContext(ctx, `UPDATE items SET quantity = ? WHERE id = ?`, quantity, existing); err != nil {
					return err
				}
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM items WHERE id = ?`, itemID)
			movedID = existing
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE items SET trip_id = ?, created_at = ? WHERE id = ?`,
			to.ID, unix(s.now()), itemID)
		movedID = itemID
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("move item: %w", err)
	}
	return movedID, nil
}
