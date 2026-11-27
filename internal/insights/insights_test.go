package insights_test

import (
	"math"
	"testing"
	"time"

	"github.com/matryer/is"

	"github.com/karatekaneen/shoppr/internal/insights"
	"github.com/karatekaneen/shoppr/internal/store"
)

func trip(id int64, start time.Time, minutes, items int, cost *int64) store.TripSummary {
	return store.TripSummary{
		Trip: store.Trip{
			ID: id, Status: store.TripFinished,
			StartedAt: start, EndedAt: start.Add(time.Duration(minutes) * time.Minute), Cost: cost,
		},
		ItemCount: items,
	}
}

func ptr(v int64) *int64 { return &v }

func TestSummarize(t *testing.T) {
	is := is.New(t)
	loc, err := time.LoadLocation("Europe/Stockholm")
	is.NoErr(err)
	at := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, loc) }

	trips := []store.TripSummary{
		trip(3, at(21, 17), 20, 5, ptr(50000)),  // Saturday
		trip(2, at(14, 10), 40, 8, nil),         // Saturday
		trip(1, at(11, 17), 30, 2, ptr(120000)), // Wednesday
		trip(4, at(25, 9), 0, 0, nil),           // Wednesday, stopped right away
	}
	now := at(27, 12) // Friday

	s := insights.Summarize(trips, loc, now)
	is.Equal(s.Trips, 4)
	is.Equal(s.ItemsBought, 15)
	is.Equal(s.CostedTrips, 2)
	is.Equal(s.TotalCost, int64(170000))
	is.Equal(s.AvgCost, int64(85000))
	is.Equal(s.AvgDuration, 30*time.Minute)
	is.True(math.Abs(s.AvgDaysBetween-(13+15.5/24)/3) < 0.01) // 11 Nov 17:30 to 25 Nov 09:00, three gaps

	is.Equal(s.Fastest.ID, int64(3))
	is.Equal(s.Slowest.ID, int64(2))
	is.Equal(s.MostExpensive.ID, int64(1))
	is.Equal(s.MostItems.ID, int64(2))

	is.Equal(s.Weekdays, [7]int{0, 0, 2, 0, 0, 2, 0})
	is.Equal(s.BusiestWeekday, 2) // ties go to the first day
	is.Equal(s.BusiestHour, 17)

	is.Equal(len(s.Weeks), insights.WeeksShown)
	last := s.Weeks[len(s.Weeks)-1]
	is.Equal(last.Start, time.Date(2026, 11, 23, 0, 0, 0, 0, loc)) // Monday of this week
	is.Equal(last.Trips, 1)
	is.Equal(s.Weeks[len(s.Weeks)-2].Trips, 1) // week of 16 Nov
	is.Equal(s.Weeks[len(s.Weeks)-2].Cost, int64(50000))
	is.Equal(s.Weeks[len(s.Weeks)-3].Trips, 2) // week of 9 Nov
	is.Equal(s.Weeks[len(s.Weeks)-3].Cost, int64(120000))
}

func TestSummarizeEmpty(t *testing.T) {
	is := is.New(t)
	s := insights.Summarize(nil, time.UTC, time.Now())
	is.Equal(s.Trips, 0)
	is.Equal(s.BusiestWeekday, -1)
	is.Equal(s.BusiestHour, -1)
	is.Equal(s.Fastest, nil)
	is.Equal(len(s.Weeks), insights.WeeksShown)
}

func TestDueStaples(t *testing.T) {
	is := is.New(t)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	staples := []store.Staple{{ID: 1, Name: "Mjölk"}, {ID: 2, Name: "Kaffe"}, {ID: 3, Name: "Salt"}, {ID: 4, Name: "Ägg"}}
	stats := []store.ItemStat{
		{Name: "mjölk", Count: 6, AvgInterval: 4 * day, LastBought: now.Add(-4 * day)},  // due
		{Name: "Kaffe", Count: 3, AvgInterval: 10 * day, LastBought: now.Add(-2 * day)}, // lasts a while yet
		{Name: "Ägg", Count: 1, LastBought: now.Add(-30 * day)},                         // too little history
	}
	due := insights.DueStaples(staples, stats, now)
	is.Equal(due, map[int64]bool{1: true})

	// A little before the interval has passed is enough.
	stats[1].LastBought = now.Add(-9 * day)
	is.True(insights.DueStaples(staples, stats, now)[2])
}
