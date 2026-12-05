package recur_test

import (
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/matryer/is"
)

func date(t *testing.T, s string) recur.Date {
	t.Helper()
	d, err := recur.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParseDate(t *testing.T) {
	is := is.New(t)
	d, err := recur.ParseDate("2026-12-05")
	is.NoErr(err)
	is.Equal(d.String(), "2026-12-05")
	is.Equal(d.Weekday(), time.Saturday)

	d, err = recur.ParseDate("")
	is.NoErr(err)
	is.True(d.IsZero())

	for _, bad := range []string{"2026-13-01", "5/12", "2026-02-30", "1800-01-01"} {
		_, err := recur.ParseDate(bad)
		is.True(err != nil) // bad input
	}
}

func TestParseClock(t *testing.T) {
	is := is.New(t)
	m, err := recur.ParseClock("18:30")
	is.NoErr(err)
	is.Equal(m, 18*60+30)
	m, err = recur.ParseClock("")
	is.NoErr(err)
	is.Equal(m, recur.NoTime)
	_, err = recur.ParseClock("25:00")
	is.True(err != nil)

	w := recur.When{Date: date(t, "2026-12-05"), Minute: 9*60 + 5}
	is.Equal(w.Clock(), "09:05")
}

func TestAddMonthsClampsToTheEndOfTheMonth(t *testing.T) {
	is := is.New(t)
	is.Equal(date(t, "2026-01-31").AddMonths(1).String(), "2026-02-28")
	is.Equal(date(t, "2028-01-31").AddMonths(1).String(), "2028-02-29") // leap year
	is.Equal(date(t, "2026-11-30").AddMonths(3).String(), "2027-02-28")
	is.Equal(date(t, "2026-12-15").AddMonths(1).String(), "2027-01-15")
}

func TestRuleNext(t *testing.T) {
	sat := recur.WeekdaysOf(time.Saturday)
	monThu := recur.WeekdaysOf(time.Monday, time.Thursday)
	tests := []struct {
		name                     string
		rule                     recur.Rule
		anchor, scheduled, today string
		want                     string
	}{
		{"daily, done on time", recur.Rule{Unit: recur.Daily, Every: 1, From: recur.FromSchedule},
			"2026-12-01", "2026-12-05", "2026-12-05", "2026-12-06"},
		{"every third day keeps its rhythm", recur.Rule{Unit: recur.Daily, Every: 3, From: recur.FromSchedule},
			"2026-12-01", "2026-12-04", "2026-12-04", "2026-12-07"},
		{"every third day skips missed occurrences", recur.Rule{Unit: recur.Daily, Every: 3, From: recur.FromSchedule},
			"2026-12-01", "2026-12-04", "2026-12-11", "2026-12-13"},
		{"done early stays on the schedule", recur.Rule{Unit: recur.Weekly, Every: 1, From: recur.FromSchedule},
			"2026-12-05", "2026-12-12", "2026-12-10", "2026-12-19"},
		{"weekly on the anchor's weekday", recur.Rule{Unit: recur.Weekly, Every: 1, From: recur.FromSchedule},
			"2026-12-05", "2026-12-05", "2026-12-05", "2026-12-12"},
		{"weekly, three weeks missed", recur.Rule{Unit: recur.Weekly, Every: 1, Weekdays: sat, From: recur.FromSchedule},
			"2026-11-07", "2026-11-14", "2026-12-03", "2026-12-05"},
		{"Monday and Thursday", recur.Rule{Unit: recur.Weekly, Every: 1, Weekdays: monThu, From: recur.FromSchedule},
			"2026-11-30", "2026-11-30", "2026-11-30", "2026-12-03"},
		{"Monday and Thursday, after Thursday", recur.Rule{Unit: recur.Weekly, Every: 1, Weekdays: monThu, From: recur.FromSchedule},
			"2026-11-30", "2026-12-03", "2026-12-03", "2026-12-07"},
		{"every other week, Monday and Thursday", recur.Rule{Unit: recur.Weekly, Every: 2, Weekdays: monThu, From: recur.FromSchedule},
			"2026-11-30", "2026-12-03", "2026-12-03", "2026-12-14"},
		{"every other week across the new year", recur.Rule{Unit: recur.Weekly, Every: 2, From: recur.FromSchedule},
			"2026-12-21", "2026-12-21", "2026-12-21", "2027-01-04"},
		{"every other week, done late", recur.Rule{Unit: recur.Weekly, Every: 2, From: recur.FromSchedule},
			"2026-12-21", "2026-12-21", "2027-01-05", "2027-01-18"},
		{"monthly on the 25th", recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: 25, From: recur.FromSchedule},
			"2026-12-05", "2026-12-25", "2026-12-25", "2027-01-25"},
		{"monthly from the 31st", recur.Rule{Unit: recur.Monthly, Every: 1, From: recur.FromSchedule},
			"2026-01-31", "2026-01-31", "2026-01-31", "2026-02-28"},
		{"monthly from the 31st goes back to the 31st", recur.Rule{Unit: recur.Monthly, Every: 1, From: recur.FromSchedule},
			"2026-01-31", "2026-02-28", "2026-02-28", "2026-03-31"},
		{"last day of the month", recur.Rule{Unit: recur.Monthly, Every: 1, MonthDay: recur.LastDay, From: recur.FromSchedule},
			"2028-01-31", "2028-01-31", "2028-01-31", "2028-02-29"},
		{"every third month", recur.Rule{Unit: recur.Monthly, Every: 3, From: recur.FromSchedule},
			"2026-01-15", "2026-01-15", "2026-01-20", "2026-04-15"},
		{"every third month, half a year late", recur.Rule{Unit: recur.Monthly, Every: 3, From: recur.FromSchedule},
			"2026-01-15", "2026-01-15", "2026-08-01", "2026-10-15"},
		{"yearly as every twelfth month", recur.Rule{Unit: recur.Monthly, Every: 12, From: recur.FromSchedule},
			"2026-10-20", "2026-10-20", "2026-10-25", "2027-10-20"},
		{"from completion, days", recur.Rule{Unit: recur.Daily, Every: 10, From: recur.FromCompletion},
			"2026-12-01", "2026-12-01", "2026-12-05", "2026-12-15"},
		{"from completion, months", recur.Rule{Unit: recur.Monthly, Every: 3, From: recur.FromCompletion},
			"2026-09-01", "2026-12-01", "2026-12-05", "2027-03-05"},
		{"from completion, done early", recur.Rule{Unit: recur.Weekly, Every: 2, From: recur.FromCompletion},
			"2026-12-01", "2026-12-15", "2026-12-05", "2026-12-19"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			is := is.New(t)
			is.NoErr(tt.rule.Validate())
			got := tt.rule.Next(date(t, tt.anchor), date(t, tt.scheduled), date(t, tt.today))
			is.Equal(got.String(), tt.want)
		})
	}
}

func TestRuleValidate(t *testing.T) {
	is := is.New(t)
	bad := []recur.Rule{
		{Unit: "year", Every: 1, From: recur.FromSchedule},
		{Unit: recur.Daily, Every: 0, From: recur.FromSchedule},
		{Unit: recur.Daily, Every: 100, From: recur.FromSchedule},
		{Unit: recur.Daily, Every: 1},
		{Unit: recur.Daily, Every: 1, Weekdays: 1, From: recur.FromSchedule},
		{Unit: recur.Weekly, Every: 1, MonthDay: 3, From: recur.FromSchedule},
		{Unit: recur.Monthly, Every: 1, MonthDay: 32, From: recur.FromSchedule},
		{Unit: recur.Monthly, Every: 1, MonthDay: -2, From: recur.FromSchedule},
		{Unit: recur.Weekly, Every: 1, Weekdays: 1, From: recur.FromCompletion},
		{Unit: recur.Monthly, Every: 1, MonthDay: 1, From: recur.FromCompletion},
	}
	for _, r := range bad {
		is.True(r.Validate() != nil) // invalid rule accepted
	}
}

func TestWeekdays(t *testing.T) {
	is := is.New(t)
	w := recur.WeekdaysOf(time.Sunday, time.Monday)
	is.True(w.Has(time.Sunday))
	is.True(!w.Has(time.Tuesday))
	is.Equal(w.Days(), []time.Weekday{time.Monday, time.Sunday})
}

func TestClassify(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Stockholm")
	if err != nil {
		t.Fatal(err)
	}
	// Saturday 5 December 2026, 14:00 in Stockholm.
	now := time.Date(2026, 12, 5, 14, 0, 0, 0, loc)
	on := func(s string) recur.When { return recur.NewWhen(date(t, s)) }
	at := func(s string, h int) recur.When { return recur.When{Date: date(t, s), Minute: h * 60} }
	none := recur.When{}

	tests := []struct {
		name              string
		planned, deadline recur.When
		want              recur.Group
	}{
		{"no dates", none, none, recur.Undated},
		{"planned yesterday", on("2026-12-04"), none, recur.Overdue},
		{"planned today", on("2026-12-05"), none, recur.DueToday},
		{"planned earlier today at a time", at("2026-12-05", 9), none, recur.Overdue},
		{"planned later today at a time", at("2026-12-05", 18), none, recur.DueToday},
		{"planned tomorrow", on("2026-12-06"), none, recur.Upcoming},
		{"deadline yesterday", none, on("2026-12-04"), recur.Overdue},
		{"deadline today", none, on("2026-12-05"), recur.DueToday},
		{"deadline passed today", none, at("2026-12-05", 12), recur.Overdue},
		{"deadline next week", none, on("2026-12-12"), recur.Upcoming},
		{"planned passed, deadline ahead", on("2026-12-01"), on("2026-12-10"), recur.DueToday},
		{"planned ahead, deadline passed", on("2026-12-10"), on("2026-12-01"), recur.Overdue},
		{"planned tomorrow, deadline next week", on("2026-12-06"), on("2026-12-12"), recur.Upcoming},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			is.New(t).Equal(recur.Classify(tt.planned, tt.deadline, now, loc), tt.want)
		})
	}
}

func TestPassedAcrossDaylightSavingTime(t *testing.T) {
	is := is.New(t)
	loc, err := time.LoadLocation("Europe/Stockholm")
	is.NoErr(err)
	// Clocks go forward on 29 March 2026; 02:30 does not exist that day.
	w := recur.When{Date: date(t, "2026-03-29"), Minute: 3 * 60}
	is.True(!w.Passed(time.Date(2026, 3, 29, 1, 59, 0, 0, loc), loc))
	is.True(w.Passed(time.Date(2026, 3, 29, 3, 0, 0, 0, loc), loc))
	// A date without a time passes at local midnight, not UTC midnight.
	d := recur.NewWhen(date(t, "2026-03-29"))
	is.True(!d.Passed(time.Date(2026, 3, 29, 23, 30, 0, 0, loc), loc))
	is.True(d.Passed(time.Date(2026, 3, 30, 0, 0, 0, 0, loc), loc))
}

func TestWhenCompare(t *testing.T) {
	is := is.New(t)
	a := recur.NewWhen(date(t, "2026-12-05"))
	b := recur.When{Date: date(t, "2026-12-05"), Minute: 60}
	c := recur.NewWhen(date(t, "2026-12-06"))
	is.Equal(a.Compare(b), -1)
	is.Equal(b.Compare(c), -1)
	is.Equal(c.Compare(recur.When{}), -1) // no date sorts last
}
