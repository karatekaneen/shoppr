package views

import (
	"fmt"

	"github.com/karatekaneen/shoppr/internal/store"
)

// NotificationsView is the data of the notifications page.
type NotificationsView struct {
	// PublicKey is the VAPID key the browser subscribes with.
	PublicKey string
	Settings  store.ReminderSettings
	// Devices counts the user's subscribed browsers.
	Devices int
	// Test is the outcome of a test notification: "sent", "none" or empty.
	Test string
}

// summaryTime is the time of the daily summary for the time input; 07:00
// when the summary is off.
func (v NotificationsView) summaryTime() string {
	m := v.Settings.SummaryMinute
	if m == store.NoSummary {
		m = 7 * 60
	}
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func deviceWord(n int) string {
	switch n {
	case 0:
		return "Inga enheter får notiser ännu."
	case 1:
		return "1 enhet får notiser."
	}
	return itoa(n) + " enheter får notiser."
}
