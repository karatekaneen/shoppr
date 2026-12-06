package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ServerKey returns the value saved under name. When there is none, it
// saves the value that generate makes. Concurrent callers get the same value.
func (s *Store) ServerKey(ctx context.Context, name string, generate func() (string, error)) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM server_keys WHERE name = ?`, name).Scan(&value)
	if err == nil {
		return value, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read server key: %w", err)
	}
	if value, err = generate(); err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO server_keys (name, value) VALUES (?, ?) ON CONFLICT DO NOTHING`, name, value); err != nil {
		return "", fmt.Errorf("save server key: %w", err)
	}
	err = s.db.QueryRowContext(ctx, `SELECT value FROM server_keys WHERE name = ?`, name).Scan(&value)
	return value, err
}

// PushSubscription is a browser that receives a user's notifications.
type PushSubscription struct {
	UserID   int64
	Endpoint string
	P256dh   string
	Auth     string
}

// SavePushSubscription stores a browser's subscription for the user. A
// browser that was subscribed for another account moves to this one.
func (s *Store) SavePushSubscription(ctx context.Context, userID int64, endpoint, p256dh, auth string) error {
	if endpoint == "" || p256dh == "" || auth == "" {
		return fmt.Errorf("%w: incomplete push subscription", ErrInvalid)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET
			user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth`,
		userID, endpoint, p256dh, auth, unix(s.now()))
	if err != nil {
		return fmt.Errorf("save push subscription: %w", err)
	}
	return nil
}

// DeletePushSubscription removes one of the user's subscriptions.
func (s *Store) DeletePushSubscription(ctx context.Context, userID int64, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint = ?`, userID, endpoint)
	return err
}

// PushSubscriptions returns the user's subscriptions.
func (s *Store) PushSubscriptions(ctx context.Context, userID int64) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id, endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, fmt.Errorf("query push subscriptions: %w", err)
	}
	defer rows.Close()
	var subs []PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.UserID, &p.Endpoint, &p.P256dh, &p.Auth); err != nil {
			return nil, err
		}
		subs = append(subs, p)
	}
	return subs, rows.Err()
}

// NoSummary is the summary minute of a user who turned the summary off.
const NoSummary = -1

// ReminderSettings say which notifications a user wants.
type ReminderSettings struct {
	// SummaryMinute is when the daily summary is sent, in minutes after
	// midnight, or NoSummary.
	SummaryMinute int
	// Deadlines turns on reminders before deadlines that have a time.
	Deadlines bool
}

// Reminders returns the user's notification settings.
func (s *Store) Reminders(ctx context.Context, userID int64) (ReminderSettings, error) {
	var (
		r      ReminderSettings
		minute sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx, `SELECT summary_minute, deadline_reminders FROM users WHERE id = ?`, userID).
		Scan(&minute, &r.Deadlines)
	if err != nil {
		return r, notFound(err)
	}
	r.SummaryMinute = summaryMinute(minute)
	return r, nil
}

func summaryMinute(v sql.NullInt64) int {
	if !v.Valid {
		return NoSummary
	}
	return int(v.Int64)
}

// SetReminders saves the user's notification settings.
func (s *Store) SetReminders(ctx context.Context, userID int64, r ReminderSettings) error {
	minute := sql.NullInt64{Int64: int64(r.SummaryMinute), Valid: r.SummaryMinute != NoSummary}
	if minute.Valid && (r.SummaryMinute < 0 || r.SummaryMinute >= 24*60) {
		return fmt.Errorf("%w: summary time out of range", ErrInvalid)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE users SET summary_minute = ?, deadline_reminders = ? WHERE id = ?`,
		minute, r.Deadlines, userID)
	return err
}

// Recipient is a user with at least one push subscription.
type Recipient struct {
	UserID int64
	ReminderSettings
	Subscriptions []PushSubscription
}

// Recipients returns every user who has a push subscription.
func (s *Store) Recipients(ctx context.Context) ([]Recipient, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.summary_minute, u.deadline_reminders, p.endpoint, p.p256dh, p.auth
		FROM push_subscriptions p
		JOIN users u ON u.id = p.user_id
		ORDER BY u.id, p.id`)
	if err != nil {
		return nil, fmt.Errorf("query push recipients: %w", err)
	}
	defer rows.Close()
	var out []Recipient
	for rows.Next() {
		var (
			r      Recipient
			minute sql.NullInt64
			p      PushSubscription
		)
		if err := rows.Scan(&r.UserID, &minute, &r.Deadlines, &p.Endpoint, &p.P256dh, &p.Auth); err != nil {
			return nil, err
		}
		p.UserID = r.UserID
		if n := len(out); n > 0 && out[n-1].UserID == r.UserID {
			out[n-1].Subscriptions = append(out[n-1].Subscriptions, p)
			continue
		}
		r.SummaryMinute = summaryMinute(minute)
		r.Subscriptions = []PushSubscription{p}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteGoneSubscription removes a subscription that the push service no
// longer knows, whoever it belongs to.
func (s *Store) DeleteGoneSubscription(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ?`, endpoint)
	return err
}

// ReminderTasks returns the open tasks with a date that the user should be
// reminded of: those assigned to the user and those assigned to nobody, in
// the user's households that are not archived. ListName is set.
func (s *Store) ReminderTasks(ctx context.Context, userID int64) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+taskColumns+`, l.name
		FROM tasks t`+taskJoins+`
		JOIN households h ON h.id = l.household_id AND h.archived_at IS NULL
		JOIN household_members m ON m.household_id = h.id AND m.user_id = ?1
		WHERE t.done_at IS NULL
			AND (t.assignee_id = ?1 OR t.assignee_id IS NULL)
			AND (t.planned_date IS NOT NULL OR t.deadline_date IS NOT NULL)
		ORDER BY t.position, t.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("query reminder tasks: %w", err)
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		var listName string
		t, err := scanTask(rows, &listName)
		if err != nil {
			return nil, err
		}
		t.ListName = listName
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// MarkSent records that the reminder key was sent to the user. It reports
// false when it had already been sent.
func (s *Store) MarkSent(ctx context.Context, userID int64, key string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO push_sent (user_id, key, sent_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		userID, key, unix(s.now()))
	if err != nil {
		return false, fmt.Errorf("mark reminder sent: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// DeleteSentBefore forgets reminders sent before t.
func (s *Store) DeleteSentBefore(ctx context.Context, t time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_sent WHERE sent_at < ?`, unix(t))
	return err
}
