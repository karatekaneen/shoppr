// Package recur works with calendar dates: parsing and formatting them,
// repeat rules for tasks, and deciding whether a task is overdue, due today
// or upcoming. Everything here is pure and independent of the database.
//
// A calendar date is not an instant: "clean the bathroom on Saturday" means
// Saturday wherever the clock is. Dates are therefore kept as year, month
// and day, and only turned into instants, in the configured time zone, when
// they are compared with the current time.
package recur

import (
	"errors"
	"fmt"
	"time"
)

// Date is a calendar date without a time of day or time zone. The zero value
// means "no date".
type Date struct {
	t time.Time // midnight UTC; zero for no date
}

// NewDate returns the date y-m-d. Out of range values are normalized, as with
// time.Date.
func NewDate(y int, m time.Month, d int) Date {
	return Date{time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

// DateOf returns the calendar date of t in its own location.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return NewDate(y, m, d)
}

// Today returns the current date in loc.
func Today(now time.Time, loc *time.Location) Date { return DateOf(now.In(loc)) }

const dateLayout = "2006-01-02"

// ErrInvalidDate is returned for text that is not a date in YYYY-MM-DD form.
var ErrInvalidDate = errors.New("invalid date")

// ParseDate parses a date in YYYY-MM-DD form. The empty string is no date.
func ParseDate(s string) (Date, error) {
	if s == "" {
		return Date{}, nil
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return Date{}, fmt.Errorf("%w: %q", ErrInvalidDate, s)
	}
	if t.Year() < 2000 || t.Year() > 2200 {
		return Date{}, fmt.Errorf("%w: %q is out of range", ErrInvalidDate, s)
	}
	return Date{t}, nil
}

// String formats the date as YYYY-MM-DD, or "" for no date.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.t.Format(dateLayout)
}

// IsZero reports whether d is no date.
func (d Date) IsZero() bool { return d.t.IsZero() }

func (d Date) Year() int             { return d.t.Year() }
func (d Date) Month() time.Month     { return d.t.Month() }
func (d Date) Day() int              { return d.t.Day() }
func (d Date) Weekday() time.Weekday { return d.t.Weekday() }
func (d Date) AddDays(n int) Date    { return Date{d.t.AddDate(0, 0, n)} }
func (d Date) Before(o Date) bool    { return d.t.Before(o.t) }
func (d Date) After(o Date) bool     { return d.t.After(o.t) }
func (d Date) Equal(o Date) bool     { return d.t.Equal(o.t) }
func (d Date) Compare(o Date) int    { return d.t.Compare(o.t) }
func (d Date) DaysUntil(o Date) int  { return int(o.t.Sub(d.t).Hours() / 24) }
func (d Date) At(loc *time.Location) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
}

// AddMonths adds n months, moving the day back to the end of the month when
// the month is shorter: 31 January plus one month is 28 (or 29) February.
func (d Date) AddMonths(n int) Date {
	return monthDay(d.Year(), d.Month()+time.Month(n), d.Day())
}

// daysIn returns the number of days in the month.
func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// monthDay returns day d of the month, or its last day if the month is
// shorter. A negative d counts from the end: -1 is the last day.
func monthDay(y int, m time.Month, d int) Date {
	first := NewDate(y, m, 1) // normalizes the month
	last := daysIn(first.Year(), first.Month())
	switch {
	case d < 0:
		d = max(1, last+1+d)
	case d > last:
		d = last
	}
	return NewDate(first.Year(), first.Month(), d)
}

// weekStart returns the Monday of the date's week.
func (d Date) weekStart() Date {
	return d.AddDays(-mondayIndex(d.Weekday()))
}

// mondayIndex numbers weekdays from Monday (0) to Sunday (6).
func mondayIndex(w time.Weekday) int { return (int(w) + 6) % 7 }

// NoTime marks a moment without a time of day.
const NoTime = -1

// When is a date with an optional time of day, such as a planned date or a
// deadline. Minute is minutes after midnight, or NoTime.
type When struct {
	Date   Date
	Minute int
}

// NewWhen returns a date without a time of day.
func NewWhen(d Date) When { return When{Date: d, Minute: NoTime} }

// IsZero reports whether there is no date.
func (w When) IsZero() bool { return w.Date.IsZero() }

// HasTime reports whether a time of day is set.
func (w When) HasTime() bool { return !w.IsZero() && w.Minute >= 0 }

// Clock formats the time of day as HH:MM, or "".
func (w When) Clock() string {
	if !w.HasTime() {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", w.Minute/60, w.Minute%60)
}

// ParseClock parses a time of day in HH:MM form into minutes after midnight.
// The empty string is NoTime.
func ParseClock(s string) (int, error) {
	if s == "" {
		return NoTime, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("invalid time %q", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Passed reports whether the moment has passed: a date without a time has
// passed when that day has ended, a date with a time when the time has come.
func (w When) Passed(now time.Time, loc *time.Location) bool {
	if w.IsZero() {
		return false
	}
	if !w.HasTime() {
		return Today(now, loc).After(w.Date)
	}
	return !now.Before(w.Time(loc))
}

// Time is the moment on the wall clock in loc: midnight for a date
// without a time.
func (w When) Time(loc *time.Location) time.Time {
	minute := max(w.Minute, 0)
	// Built from hour and minute, not midnight plus a duration, so that the
	// day clocks change still means the time on the wall.
	return time.Date(w.Date.Year(), w.Date.Month(), w.Date.Day(), minute/60, minute%60, 0, 0, loc)
}

// Compare orders moments by date and then time; a date without a time comes
// before the same date with a time. No date sorts last.
func (w When) Compare(o When) int {
	switch {
	case w.IsZero() && o.IsZero():
		return 0
	case w.IsZero():
		return 1
	case o.IsZero():
		return -1
	}
	if c := w.Date.Compare(o.Date); c != 0 {
		return c
	}
	return cmpInt(w.Minute, o.Minute)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
