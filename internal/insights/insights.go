// Package insights derives shopping statistics from finished trips.
package insights

import (
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

// WeeksShown is the number of weeks in the weekly chart.
const WeeksShown = 12

// Summary is everything shown on the statistics page.
type Summary struct {
	Trips       int
	ItemsBought int

	// CostedTrips is the number of trips with a cost entered; the cost
	// figures below only cover those trips.
	CostedTrips int
	TotalCost   int64
	AvgCost     int64

	// AvgDuration is the average time in the store, ignoring trips shorter
	// than a minute.
	AvgDuration time.Duration
	// AvgDaysBetween is the average number of days between trips.
	AvgDaysBetween float64

	Fastest       *store.TripSummary
	Slowest       *store.TripSummary
	MostExpensive *store.TripSummary
	MostItems     *store.TripSummary

	// Weekdays counts trips per weekday, Monday first.
	Weekdays [7]int
	// BusiestWeekday is an index into Weekdays, or -1 without trips.
	BusiestWeekday int
	// Hours counts trips per hour of the day they started.
	Hours [24]int
	// BusiestHour is an index into Hours, or -1 without trips.
	BusiestHour int

	// Weeks holds the last WeeksShown weeks, oldest first.
	Weeks []Week
}

// Week is one week of trips.
type Week struct {
	Start time.Time
	Trips int
	Cost  int64
}

// Summarize computes statistics for trips in the time zone loc. now decides
// which weeks the weekly chart covers.
func Summarize(trips []store.TripSummary, loc *time.Location, now time.Time) Summary {
	s := Summary{Trips: len(trips), BusiestWeekday: -1, BusiestHour: -1}
	s.Weeks = weeks(now.In(loc))

	var (
		totalDuration time.Duration
		timed         int
		first, last   time.Time
	)
	for i := range trips {
		t := &trips[i]
		s.ItemsBought += t.ItemCount

		// Trips shorter than a minute were most likely started by mistake.
		if d := t.Duration(); d >= time.Minute {
			totalDuration += d
			timed++
			if s.Fastest == nil || d < s.Fastest.Duration() {
				s.Fastest = t
			}
			if s.Slowest == nil || d > s.Slowest.Duration() {
				s.Slowest = t
			}
		}
		if t.Cost != nil {
			s.CostedTrips++
			s.TotalCost += *t.Cost
			if s.MostExpensive == nil || *t.Cost > *s.MostExpensive.Cost {
				s.MostExpensive = t
			}
		}
		if s.MostItems == nil || t.ItemCount > s.MostItems.ItemCount {
			s.MostItems = t
		}

		start := t.StartedAt
		if start.IsZero() {
			start = t.EndedAt
		}
		local := start.In(loc)
		s.Weekdays[(int(local.Weekday())+6)%7]++
		s.Hours[local.Hour()]++

		ended := t.EndedAt.In(loc)
		for w := range s.Weeks {
			if !ended.Before(s.Weeks[w].Start) && ended.Before(s.Weeks[w].Start.AddDate(0, 0, 7)) {
				s.Weeks[w].Trips++
				if t.Cost != nil {
					s.Weeks[w].Cost += *t.Cost
				}
			}
		}

		if first.IsZero() || t.EndedAt.Before(first) {
			first = t.EndedAt
		}
		if t.EndedAt.After(last) {
			last = t.EndedAt
		}
	}

	if timed > 0 {
		s.AvgDuration = totalDuration / time.Duration(timed)
	}
	if s.CostedTrips > 0 {
		s.AvgCost = s.TotalCost / int64(s.CostedTrips)
	}
	if s.Trips > 1 {
		s.AvgDaysBetween = last.Sub(first).Hours() / 24 / float64(s.Trips-1)
	}
	if s.Trips > 0 {
		s.BusiestWeekday = argMax(s.Weekdays[:])
		s.BusiestHour = argMax(s.Hours[:])
	}
	return s
}

// weeks returns the WeeksShown weeks up to and including the one containing
// now, each starting on Monday at midnight.
func weeks(now time.Time) []Week {
	daysSinceMonday := (int(now.Weekday()) + 6) % 7
	monday := time.Date(now.Year(), now.Month(), now.Day()-daysSinceMonday, 0, 0, 0, 0, now.Location())
	out := make([]Week, WeeksShown)
	for i := range out {
		out[i].Start = monday.AddDate(0, 0, -7*(WeeksShown-1-i))
	}
	return out
}

// argMax returns the index of the largest value; ties go to the first.
func argMax(values []int) int {
	best := 0
	for i, v := range values {
		if v > values[best] {
			best = i
		}
	}
	return best
}
