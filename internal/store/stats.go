package store

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

// ItemStat describes how often an item has been bought on a list.
type ItemStat struct {
	Name string
	// Count is the number of finished trips where the item was bought.
	Count int
	// LastBought is when the item was last bought.
	LastBought time.Time
	// AvgInterval is the average time between purchases, zero if bought once.
	AvgInterval time.Duration
}

// purchase is one bought item in a finished trip.
type purchase struct {
	tripID int64
	name   string
	at     time.Time
}

// purchases returns all checked items of finished trips, oldest trip first.
func (s *Store) purchases(ctx context.Context, householdID, listID int64) ([]purchase, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, i.name, t.ended_at
		FROM items i
		JOIN trips t ON t.id = i.trip_id
		JOIN lists l ON l.id = t.list_id
		WHERE t.list_id = ? AND l.household_id = ? AND t.status = 'finished' AND i.checked = 1
		ORDER BY t.ended_at, t.id, i.id`, listID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query purchases: %w", err)
	}
	defer rows.Close()

	var ps []purchase
	for rows.Next() {
		var (
			p     purchase
			ended int64
		)
		if err := rows.Scan(&p.tripID, &p.name, &ended); err != nil {
			return nil, err
		}
		p.at = fromUnix(ended)
		ps = append(ps, p)
	}
	return ps, rows.Err()
}

// ItemStats returns purchase statistics for each item bought on a list,
// most frequently bought first.
func (s *Store) ItemStats(ctx context.Context, householdID, listID int64) ([]ItemStat, error) {
	ps, err := s.purchases(ctx, householdID, listID)
	if err != nil {
		return nil, err
	}
	return itemStats(ps), nil
}

func itemStats(ps []purchase) []ItemStat {
	type acc struct {
		stat  ItemStat
		trips map[int64]bool
		first time.Time
	}
	byKey := map[string]*acc{}
	var order []string
	for _, p := range ps {
		key := NormalizeName(p.name)
		a, ok := byKey[key]
		if !ok {
			a = &acc{stat: ItemStat{Name: p.name}, trips: map[int64]bool{}, first: p.at}
			byKey[key] = a
			order = append(order, key)
		}
		if a.trips[p.tripID] {
			continue
		}
		a.trips[p.tripID] = true
		a.stat.Count++
		a.stat.Name = p.name // Use the most recent spelling.
		a.stat.LastBought = p.at
	}

	stats := make([]ItemStat, 0, len(order))
	for _, key := range order {
		a := byKey[key]
		if a.stat.Count > 1 {
			a.stat.AvgInterval = a.stat.LastBought.Sub(a.first) / time.Duration(a.stat.Count-1)
		}
		stats = append(stats, a.stat)
	}
	slices.SortStableFunc(stats, func(a, b ItemStat) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return b.LastBought.Compare(a.LastBought)
	})
	return stats
}

// Thresholds for suggesting new staples.
const (
	suggestionWindow   = 10 // Look at this many recent trips.
	suggestionMinTrips = 3  // Never suggest before this many trips.
)

// StapleSuggestions returns items that are bought so often that they probably
// should be staples: items bought on at least half of the recent trips (and at
// least three times) that are not already staples.
func (s *Store) StapleSuggestions(ctx context.Context, householdID, listID int64) ([]ItemStat, error) {
	ps, err := s.purchases(ctx, householdID, listID)
	if err != nil {
		return nil, err
	}
	staples, err := s.Staples(ctx, householdID, listID)
	if err != nil {
		return nil, err
	}
	return stapleSuggestions(ps, staples), nil
}

func stapleSuggestions(ps []purchase, staples []Staple) []ItemStat {
	// Find the most recent trips; purchases are ordered oldest first.
	var tripOrder []int64
	seen := map[int64]bool{}
	for i := len(ps) - 1; i >= 0 && len(tripOrder) < suggestionWindow; i-- {
		if !seen[ps[i].tripID] {
			seen[ps[i].tripID] = true
			tripOrder = append(tripOrder, ps[i].tripID)
		}
	}
	if len(tripOrder) < suggestionMinTrips {
		return nil
	}

	var recent []purchase
	for _, p := range ps {
		if seen[p.tripID] {
			recent = append(recent, p)
		}
	}

	isStaple := map[string]bool{}
	for _, st := range staples {
		isStaple[NormalizeName(st.Name)] = true
	}
	threshold := max(suggestionMinTrips, (len(tripOrder)+1)/2)

	var suggestions []ItemStat
	for _, st := range itemStats(recent) {
		if st.Count >= threshold && !isStaple[NormalizeName(st.Name)] {
			suggestions = append(suggestions, st)
		}
	}
	return suggestions
}

// KnownItemNames returns names of items previously added to a list and its
// staples, most frequently used first. It feeds autocompletion.
func (s *Store) KnownItemNames(ctx context.Context, householdID, listID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.name, 1, i.created_at, i.id
		FROM items i
		JOIN trips t ON t.id = i.trip_id
		JOIN lists l ON l.id = t.list_id
		WHERE t.list_id = ? AND l.household_id = ?
		UNION ALL
		SELECT st.name, 0, 0, st.id
		FROM staples st
		JOIN lists l ON l.id = st.list_id
		WHERE st.list_id = ? AND l.household_id = ?
		ORDER BY 2 DESC, 3, 4`, listID, householdID, listID, householdID)
	if err != nil {
		return nil, fmt.Errorf("query item names: %w", err)
	}
	defer rows.Close()

	type entry struct {
		name  string
		uses  int
		order int
	}
	byKey := map[string]*entry{}
	for rows.Next() {
		var (
			name    string
			use     int
			ignored int64
		)
		if err := rows.Scan(&name, &use, &ignored, &ignored); err != nil {
			return nil, err
		}
		key := NormalizeName(name)
		e, ok := byKey[key]
		if !ok {
			e = &entry{order: len(byKey)}
			byKey[key] = e
		}
		e.uses += use
		if use > 0 || e.name == "" {
			e.name = name // Items are ordered oldest first, so the latest spelling wins.
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	entries := slices.Collect(maps.Values(byKey))
	slices.SortFunc(entries, func(a, b *entry) int {
		if c := cmp.Compare(b.uses, a.uses); c != 0 {
			return c
		}
		return cmp.Compare(a.order, b.order)
	})
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.name)
	}
	return names, nil
}
