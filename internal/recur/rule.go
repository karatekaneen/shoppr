package recur

import (
	"errors"
	"fmt"
	"time"
)

// Unit is the step of a repeat rule.
type Unit string

const (
	Daily   Unit = "day"
	Weekly  Unit = "week"
	Monthly Unit = "month"
)

// From says what the next occurrence is counted from.
type From string

const (
	// FromSchedule keeps a fixed schedule, like "the bins every Tuesday":
	// occurrences are generated from the anchor, whenever the task is done.
	FromSchedule From = "schedule"
	// FromCompletion counts from the day the task was done, like "change the
	// filter three months after last time".
	FromCompletion From = "completion"
)

// LastDay is the MonthDay of a rule on the last day of every month.
const LastDay = -1

// Weekdays is a set of weekdays, bit 0 for Monday through bit 6 for Sunday.
type Weekdays uint8

// WeekdaysOf returns the set of the given days.
func WeekdaysOf(days ...time.Weekday) Weekdays {
	var w Weekdays
	for _, d := range days {
		w |= 1 << mondayIndex(d)
	}
	return w
}

// Has reports whether the set contains d.
func (w Weekdays) Has(d time.Weekday) bool { return w&(1<<mondayIndex(d)) != 0 }

// Days returns the days in the set, Monday first.
func (w Weekdays) Days() []time.Weekday {
	var days []time.Weekday
	for i := range 7 {
		if w&(1<<i) != 0 {
			days = append(days, time.Weekday((i+1)%7))
		}
	}
	return days
}

// Rule is how a task repeats.
type Rule struct {
	Unit  Unit
	Every int // every N units, 1 to 99
	// Weekdays are the days of a weekly rule. Empty means the anchor's weekday.
	Weekdays Weekdays
	// MonthDay is the day of a monthly rule, 1 to 31 or LastDay. Zero means
	// the anchor's day. Days past the end of a short month fall on its last day.
	MonthDay int
	From     From
}

// ErrInvalidRule is returned by Validate.
var ErrInvalidRule = errors.New("invalid repeat rule")

// Validate checks that the rule is complete and consistent.
func (r Rule) Validate() error {
	switch r.Unit {
	case Daily, Weekly, Monthly:
	default:
		return fmt.Errorf("%w: unknown unit %q", ErrInvalidRule, r.Unit)
	}
	if r.Every < 1 || r.Every > 99 {
		return fmt.Errorf("%w: every must be between 1 and 99", ErrInvalidRule)
	}
	if r.From != FromSchedule && r.From != FromCompletion {
		return fmt.Errorf("%w: unknown origin %q", ErrInvalidRule, r.From)
	}
	if r.Weekdays >= 1<<7 || (r.Weekdays != 0 && r.Unit != Weekly) {
		return fmt.Errorf("%w: weekdays only apply to weekly rules", ErrInvalidRule)
	}
	if r.MonthDay != 0 && (r.Unit != Monthly || r.MonthDay < LastDay || r.MonthDay > 31) {
		return fmt.Errorf("%w: invalid day of the month", ErrInvalidRule)
	}
	// Counting from completion has no fixed calendar, so particular weekdays
	// or days of the month mean nothing.
	if r.From == FromCompletion && (r.Weekdays != 0 || r.MonthDay != 0) {
		return fmt.Errorf("%w: weekdays and days of the month need a fixed schedule", ErrInvalidRule)
	}
	return nil
}

// Next returns the next occurrence after a task has been done.
//
// With a fixed schedule it is the first date the rule generates from anchor
// that lies after both the occurrence that was just done (scheduled) and
// today, so that missed occurrences are skipped rather than piled up. When
// counting from completion it is today plus the interval.
func (r Rule) Next(anchor, scheduled, today Date) Date {
	if r.From == FromCompletion {
		return r.step(today)
	}
	after := scheduled
	if today.After(after) {
		after = today
	}
	return r.firstAfter(anchor, after)
}

// step adds one interval to d.
func (r Rule) step(d Date) Date {
	switch r.Unit {
	case Weekly:
		return d.AddDays(7 * r.Every)
	case Monthly:
		return d.AddMonths(r.Every)
	}
	return d.AddDays(r.Every)
}

// firstAfter returns the first date the rule generates from anchor that is
// later than after. The anchor itself is the first occurrence when it falls
// on the rule; dates before it are never generated.
func (r Rule) firstAfter(anchor, after Date) Date {
	start := after.AddDays(1)
	if start.Before(anchor) {
		start = anchor
	}
	switch r.Unit {
	case Weekly:
		days := r.Weekdays
		if days == 0 {
			days = WeekdaysOf(anchor.Weekday())
		}
		base := anchor.weekStart()
		// Within N weeks the cycle comes round, and every week in the cycle
		// has at least one chosen day.
		for d := start; ; d = d.AddDays(1) {
			weeks := base.DaysUntil(d.weekStart()) / 7
			if weeks%r.Every == 0 && days.Has(d.Weekday()) {
				return d
			}
		}
	case Monthly:
		day := r.MonthDay
		if day == 0 {
			day = anchor.Day()
		}
		months := monthsBetween(anchor, start)
		// Round up to the next month in the cycle.
		if rem := months % r.Every; rem != 0 {
			months += r.Every - rem
		}
		for {
			d := monthDay(anchor.Year(), anchor.Month()+time.Month(months), day)
			if !d.Before(start) {
				return d
			}
			months += r.Every
		}
	}
	// Daily: the first anchor + k·N on or after start.
	k := (anchor.DaysUntil(start) + r.Every - 1) / r.Every
	return anchor.AddDays(k * r.Every)
}

// monthsBetween counts whole calendar months from a's month to b's month.
func monthsBetween(a, b Date) int {
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// Group is where a task belongs in a list sorted by date.
type Group int

const (
	Overdue Group = iota
	DueToday
	Upcoming
	Undated
)

// Classify places a task with the given planned date and deadline:
//
//   - Overdue: the deadline has passed, or the planned date has passed and
//     there is no deadline.
//   - DueToday: the planned date or the deadline is today, or the planned
//     date has passed while the deadline still lies ahead.
//   - Upcoming: everything else with a date.
//   - Undated: no dates.
func Classify(planned, deadline When, now time.Time, loc *time.Location) Group {
	today := Today(now, loc)
	switch {
	case planned.IsZero() && deadline.IsZero():
		return Undated
	case deadline.Passed(now, loc):
		return Overdue
	case planned.Passed(now, loc) && deadline.IsZero():
		return Overdue
	case planned.Passed(now, loc):
		return DueToday
	case !planned.IsZero() && planned.Date.Equal(today):
		return DueToday
	case !deadline.IsZero() && deadline.Date.Equal(today):
		return DueToday
	}
	return Upcoming
}
