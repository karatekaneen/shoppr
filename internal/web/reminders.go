package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/karatekaneen/shoppr/internal/push"
	"github.com/karatekaneen/shoppr/internal/recur"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

// vapidKeyName is the name of the VAPID key in the store's server keys.
const vapidKeyName = "vapid"

// pushClient returns the client that sends push messages. It loads the
// VAPID key, which is made the first time it is needed.
func (s *Server) pushClient(ctx context.Context) (*push.Client, error) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	if s.push != nil {
		return s.push, nil
	}
	c, err := s.newPushClient(ctx)
	if err != nil {
		return nil, err
	}
	s.push = c
	return c, nil
}

func (s *Server) newPushClient(ctx context.Context) (*push.Client, error) {
	saved, err := s.store.ServerKey(ctx, vapidKeyName, func() (string, error) {
		keys, err := push.GenerateKeys()
		return keys.String(), err
	})
	if err != nil {
		return nil, err
	}
	keys, err := push.ParseKeys(saved)
	if err != nil {
		return nil, err
	}
	contact := s.cfg.PushContact
	if contact == "" {
		contact = s.cfg.BaseURL
	}
	c := push.NewClient(keys, contact)
	if s.cfg.PushHTTP != nil {
		c.HTTP = s.cfg.PushHTTP
	}
	if s.cfg.PushAllowHost != nil {
		c.AllowHost = s.cfg.PushAllowHost
	}
	return c, nil
}

// deadlineLead is how long before a deadline with a time the reminder goes out.
const deadlineLead = time.Hour

// summaryWindow is how late a missed daily summary is still sent, for
// example after a restart.
const summaryWindow = time.Hour

// RunReminders sends due reminders once a minute until ctx ends.
func (s *Server) RunReminders(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := s.SendReminders(ctx, time.Now()); err != nil && ctx.Err() == nil {
			s.log.Error("send reminders", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// notification is the payload the service worker shows.
type notification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// SendReminders sends the daily summaries and deadline reminders that are
// due at now. Each reminder is sent once.
func (s *Server) SendReminders(ctx context.Context, now time.Time) error {
	recipients, err := s.store.Recipients(ctx)
	if err != nil {
		return err
	}
	loc := s.cfg.Location
	local := now.In(loc)
	minute := local.Hour()*60 + local.Minute()
	today := recur.Today(now, loc)
	for _, rc := range recipients {
		tasks, err := s.store.ReminderTasks(ctx, rc.UserID)
		if err != nil {
			return err
		}
		var due []notification
		if m := rc.SummaryMinute; m != store.NoSummary && minute >= m && minute < m+int(summaryWindow.Minutes()) {
			if n, ok := summary(tasks, now, loc); ok {
				due = append(due, s.once(ctx, rc.UserID, "summary:"+today.String(), n)...)
			}
		}
		if rc.Deadlines {
			for _, t := range tasks {
				if !t.Deadline.HasTime() {
					continue
				}
				at := t.Deadline.Time(loc)
				if now.Before(at.Add(-deadlineLead)) || !now.Before(at) {
					continue
				}
				key := fmt.Sprintf("deadline:%d:%d:%s", t.ID, t.Occurrence, t.Deadline.Date)
				due = append(due, s.once(ctx, rc.UserID, key, deadlineReminder(t, now, loc))...)
			}
		}
		for _, n := range due {
			s.deliver(ctx, rc.Subscriptions, n)
		}
	}
	return s.store.DeleteSentBefore(ctx, now.AddDate(0, 0, -30))
}

// once returns n if the key has not been sent to the user before.
func (s *Server) once(ctx context.Context, userID int64, key string, n notification) []notification {
	first, err := s.store.MarkSent(ctx, userID, key)
	if err != nil {
		s.log.ErrorContext(ctx, "mark reminder sent", "err", err)
		return nil
	}
	if !first {
		return nil
	}
	return []notification{n}
}

// deliver sends a notification to every subscription and forgets the ones
// that the push service no longer knows. It reports how many got it.
func (s *Server) deliver(ctx context.Context, subs []store.PushSubscription, n notification) int {
	if len(subs) == 0 {
		return 0
	}
	client, err := s.pushClient(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "load push key", "err", err)
		return 0
	}
	payload, err := json.Marshal(n)
	if err != nil {
		return 0
	}
	sent := 0
	for _, sub := range subs {
		err := client.Send(ctx, push.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth},
			push.Message{Payload: payload, TTL: 12 * time.Hour, Topic: n.Tag})
		switch {
		case err == nil:
			sent++
		case errors.Is(err, push.ErrGone), errors.Is(err, push.ErrEndpoint):
			if err := s.store.DeleteGoneSubscription(ctx, sub.Endpoint); err != nil {
				s.log.ErrorContext(ctx, "delete push subscription", "err", err)
			}
		default:
			s.log.WarnContext(ctx, "send push", "user", sub.UserID, "err", err)
		}
	}
	return sent
}

// summary describes today's and overdue tasks, if there are any.
func summary(tasks []store.Task, now time.Time, loc *time.Location) (notification, bool) {
	var titles []string
	overdue := 0
	for _, t := range tasks {
		switch recur.Classify(t.Planned, t.Deadline, now, loc) {
		case recur.Overdue:
			overdue++
		case recur.DueToday:
		default:
			continue
		}
		titles = append(titles, t.Title)
	}
	if len(titles) == 0 {
		return notification{}, false
	}
	title := views.TaskCount(len(titles)) + " idag"
	if overdue > 0 {
		title += ", " + strconv.Itoa(overdue) + " försenad"
		if overdue > 1 {
			title += "e"
		}
	}
	const show = 3
	body := strings.Join(titles[:min(show, len(titles))], ", ")
	if len(titles) > show {
		body += " och " + strconv.Itoa(len(titles)-show) + " till"
	}
	return notification{Title: title, Body: body, URL: "/", Tag: "summary"}, true
}

// deadlineReminder tells that a task's deadline is coming up.
func deadlineReminder(t store.Task, now time.Time, loc *time.Location) notification {
	left := max(t.Deadline.Time(loc).Sub(now).Round(time.Minute), time.Minute)
	body := "Klart senast " + t.Deadline.Clock() + ", om " + strconv.Itoa(int(left.Minutes())) + " min"
	if t.ListName != "" {
		body += " · " + t.ListName
	}
	return notification{Title: t.Title, Body: body, URL: views.TodoURL(t.ListID), Tag: "deadline-" + strconv.FormatInt(t.ID, 10)}
}

func (s *Server) notificationsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	ctx := r.Context()
	client, err := s.pushClient(ctx)
	if err != nil {
		return err
	}
	v := views.NotificationsView{PublicKey: client.Keys.PublicKey(), Test: r.URL.Query().Get("test")}
	if v.Settings, err = s.store.Reminders(ctx, u.ID); err != nil {
		return err
	}
	subs, err := s.store.PushSubscriptions(ctx, u.ID)
	if err != nil {
		return err
	}
	v.Devices = len(subs)
	return s.render(w, r, http.StatusOK, views.NotificationsPage(s.page(r, u, "Notiser"), v))
}

// subscribePush saves the browser's push subscription. The browser posts it
// with fetch, so it answers without a body.
func (s *Server) subscribePush(w http.ResponseWriter, r *http.Request, u store.User) error {
	sub := push.Subscription{
		Endpoint: r.PostFormValue("endpoint"),
		P256dh:   r.PostFormValue("p256dh"),
		Auth:     r.PostFormValue("auth"),
	}
	client, err := s.pushClient(r.Context())
	if err != nil {
		return err
	}
	if err := push.CheckSubscription(sub, client.AllowHost); err != nil {
		return fmt.Errorf("%w: %v", store.ErrInvalid, err)
	}
	if err := s.store.SavePushSubscription(r.Context(), u.ID, sub.Endpoint, sub.P256dh, sub.Auth); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) unsubscribePush(w http.ResponseWriter, r *http.Request, u store.User) error {
	if err := s.store.DeletePushSubscription(r.Context(), u.ID, r.PostFormValue("endpoint")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) saveReminders(w http.ResponseWriter, r *http.Request, u store.User) error {
	settings := store.ReminderSettings{SummaryMinute: store.NoSummary, Deadlines: r.PostFormValue("deadlines") == "on"}
	if r.PostFormValue("summary") == "on" {
		m, err := recur.ParseClock(r.PostFormValue("summary_time"))
		if err != nil {
			return fmt.Errorf("%w: %v", store.ErrInvalid, err)
		}
		settings.SummaryMinute = m
	}
	if err := s.store.SetReminders(r.Context(), u.ID, settings); err != nil {
		return err
	}
	redirect(w, r, "/notifications")
	return nil
}

// testPush sends a notification to all of the user's devices.
func (s *Server) testPush(w http.ResponseWriter, r *http.Request, u store.User) error {
	subs, err := s.store.PushSubscriptions(r.Context(), u.ID)
	if err != nil {
		return err
	}
	n := notification{Title: "Det fungerar", Body: "Så här ser påminnelserna från Shoppr ut.", URL: "/notifications", Tag: "test"}
	result := "none"
	if s.deliver(r.Context(), subs, n) > 0 {
		result = "sent"
	}
	redirect(w, r, "/notifications?test="+result)
	return nil
}
