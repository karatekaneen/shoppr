package views

import (
	"fmt"
	"time"

	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
)

// WeekDays is how many days the week view shows, today included.
const WeekDays = 7

// WeekView is the coming week of a household's to-do lists.
type WeekView struct {
	Household store.Household
	Mine      bool
	Now       time.Time
	Members   []store.Member
	// Overdue are open tasks whose date has passed.
	Overdue []store.Task
	Days    []WeekDay
	// Undated counts open tasks without a date, which the week leaves out.
	Undated int
}

// WeekDay is one day of the week view.
type WeekDay struct {
	Date  recur.Date
	Tasks []WeekTask
}

// WeekTask is a task on a day: its open occurrence, or a later occurrence
// of a repeating task, projected from its rule.
type WeekTask struct {
	Task      store.Task
	Projected bool
}

// WeekURL is the week view of a household.
func WeekURL(householdID int64, mine bool) string {
	u := householdURL(householdID) + "/week"
	if mine {
		u += "?mine=1"
	}
	return u
}

// weekDayLabel names a day of the week view: "Idag", "Imorgon" or the
// weekday, with the date after it.
func weekDayLabel(today, d recur.Date) string {
	switch today.DaysUntil(d) {
	case 0:
		return "Idag"
	case 1:
		return "Imorgon"
	}
	return capitalize(weekdayNames[d.Weekday()])
}

func weekDayDate(d recur.Date) string {
	return fmt.Sprintf("%d %s", d.Day(), months[d.Month()-1])
}
