package web_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/push"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web"
	"github.com/matryer/is"
)

// pushService is a fake push service that keeps what it receives.
type pushService struct {
	*httptest.Server
	mu       sync.Mutex
	bodies   [][]byte
	status   int
	browser  *ecdh.PrivateKey
	authCode []byte
}

func newPushService(t *testing.T) *pushService {
	p := &pushService{status: http.StatusCreated}
	p.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		if strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") {
			p.bodies = append(p.bodies, body)
		}
		w.WriteHeader(p.status)
	}))
	t.Cleanup(p.Close)
	var err error
	if p.browser, err = ecdh.P256().GenerateKey(rand.Reader); err != nil {
		t.Fatal(err)
	}
	p.authCode = make([]byte, 16)
	rand.Read(p.authCode)
	return p
}

// subscription is the form the browser posts to subscribe.
func (p *pushService) subscription(path string) url.Values {
	b64 := base64.RawURLEncoding
	return url.Values{
		"endpoint": {p.URL + path},
		"p256dh":   {b64.EncodeToString(p.browser.PublicKey().Bytes())},
		"auth":     {b64.EncodeToString(p.authCode)},
	}
}

// received decrypts and returns the notifications received so far, and
// forgets them.
func (p *pushService) received(t *testing.T) []map[string]string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []map[string]string
	for _, body := range p.bodies {
		plain, err := push.Decrypt(body, p.browser, p.authCode)
		if err != nil {
			t.Fatal(err)
		}
		var n map[string]string
		if err := json.Unmarshal(plain, &n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	p.bodies = nil
	return out
}

func newPushApp(t *testing.T, service *pushService) *testApp {
	t.Helper()
	app := newApp(t, web.Config{
		DevUserEmail:  devEmail,
		PushHTTP:      service.Client(),
		PushAllowHost: func(host string) bool { return host == "127.0.0.1" },
	})
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/todos", url.Values{"name": {"Hemmet"}})
	return app
}

func TestPushSubscription(t *testing.T) {
	is := is.New(t)
	service := newPushService(t)
	app := newPushApp(t, service)

	page := app.get("/notifications").body
	is.True(strings.Contains(page, `x-data="pushToggle" data-key="B`)) // an uncompressed P-256 key
	is.True(strings.Contains(page, "Inga enheter får notiser ännu."))
	is.True(strings.Contains(app.get("/").body, `href="/notifications"`)) // in the account menu

	is.Equal(app.post("/notifications/subscribe", service.subscription("/one")).status, http.StatusNoContent)
	is.Equal(app.post("/notifications/subscribe", service.subscription("/one")).status, http.StatusNoContent) // again is fine
	is.True(strings.Contains(app.get("/notifications").body, "1 enhet får notiser."))

	// Only https endpoints on push services are accepted.
	for _, endpoint := range []string{"https://localhost/push", "http://127.0.0.1/push", "https://10.0.0.1/push"} {
		form := service.subscription("")
		form.Set("endpoint", endpoint)
		is.Equal(app.post("/notifications/subscribe", form).status, http.StatusBadRequest)
	}
	form := service.subscription("/two")
	form.Set("p256dh", "bad")
	is.Equal(app.post("/notifications/subscribe", form).status, http.StatusBadRequest)

	// A test notification reaches the device.
	resp := app.post("/notifications/test", nil)
	is.Equal(resp.header.Get("Location"), "/notifications?test=sent")
	got := service.received(t)
	is.Equal(len(got), 1)
	is.Equal(got[0]["title"], "Det fungerar")
	is.True(strings.Contains(app.get("/notifications?test=sent").body, "Testnotisen är skickad."))

	// Another user cannot unsubscribe the device; its owner can.
	other := app.as("other@example.com")
	is.Equal(other.post("/notifications/unsubscribe", url.Values{"endpoint": {service.URL + "/one"}}).status, http.StatusNoContent)
	is.True(strings.Contains(app.get("/notifications").body, "1 enhet får notiser."))
	is.Equal(app.post("/notifications/unsubscribe", url.Values{"endpoint": {service.URL + "/one"}}).status, http.StatusNoContent)
	is.Equal(app.post("/notifications/test", nil).header.Get("Location"), "/notifications?test=none")

	// Cross-origin posts are refused, like every other state change.
	resp = app.do(http.MethodPost, "/notifications/subscribe", service.subscription("/one"),
		map[string]string{"Sec-Fetch-Site": "cross-site"})
	is.Equal(resp.status, http.StatusForbidden)
}

func TestReminders(t *testing.T) {
	is := is.New(t)
	service := newPushService(t)
	app := newPushApp(t, service)
	ctx := t.Context()

	// Another member, whose tasks are not this user's business.
	other, err := app.store.UpsertUser(ctx, "other@example.com", "Kim")
	is.NoErr(err)
	is.NoErr(app.store.Invite(ctx, 1, 1, other.ID))
	invitations, err := app.store.PendingInvitations(ctx, other.ID)
	is.NoErr(err)
	_, err = app.store.AcceptInvitation(ctx, other.ID, invitations[0].ID)
	is.NoErr(err)

	now := time.Now()
	day := func(days, hour, minute int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+days, hour, minute, 0, 0, time.Local)
	}
	date := func(days int) string { return day(days, 0, 0).Format("2006-01-02") }
	for _, title := range []string{"Städa", "Ring rörmokaren", "Gammal", "Senare", "Kims", "Utan datum"} {
		app.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {title}})
	}
	app.post("/todos/1/tasks/1", url.Values{"title": {"Städa"}, "planned_date": {date(0)}})
	app.post("/todos/1/tasks/2", url.Values{"title": {"Ring rörmokaren"}, "deadline_date": {date(0)},
		"deadline_time": {"18:00"}, "assignee": {"1"}})
	app.post("/todos/1/tasks/3", url.Values{"title": {"Gammal"}, "planned_date": {date(-1)}})
	app.post("/todos/1/tasks/4", url.Values{"title": {"Senare"}, "planned_date": {date(1)}})
	app.post("/todos/1/tasks/5", url.Values{"title": {"Kims"}, "planned_date": {date(0)},
		"assignee": {strconv.FormatInt(other.ID, 10)}})

	is.Equal(app.post("/notifications/subscribe", service.subscription("/phone")).status, http.StatusNoContent)
	resp := app.post("/notifications/settings", url.Values{"summary": {"on"}, "summary_time": {"07:30"}, "deadlines": {"on"}})
	is.Equal(resp.header.Get("Location"), "/notifications")
	page := app.get("/notifications").body
	is.True(strings.Contains(page, `value="07:30"`))

	// Nothing before the summary time.
	is.NoErr(app.web.SendReminders(ctx, day(0, 7, 0)))
	is.Equal(len(service.received(t)), 0)

	// The summary lists today's and overdue tasks of the user and of nobody.
	is.NoErr(app.web.SendReminders(ctx, day(0, 7, 31)))
	got := service.received(t)
	is.Equal(len(got), 1)
	is.Equal(got[0]["title"], "3 uppgifter idag, 1 försenad")
	is.Equal(got[0]["body"], "Städa, Ring rörmokaren, Gammal")
	is.Equal(got[0]["url"], "/")

	// It is sent once a day.
	is.NoErr(app.web.SendReminders(ctx, day(0, 7, 45)))
	is.Equal(len(service.received(t)), 0)

	// An hour before a deadline with a time, once.
	is.NoErr(app.web.SendReminders(ctx, day(0, 16, 50)))
	is.Equal(len(service.received(t)), 0)
	is.NoErr(app.web.SendReminders(ctx, day(0, 17, 15)))
	got = service.received(t)
	is.Equal(len(got), 1)
	is.Equal(got[0]["title"], "Ring rörmokaren")
	is.Equal(got[0]["body"], "Klart senast 18:00, om 45 min · Hemmet")
	is.Equal(got[0]["url"], "/todos/1")
	is.NoErr(app.web.SendReminders(ctx, day(0, 17, 30)))
	is.Equal(len(service.received(t)), 0)

	// Turned off, nothing is sent.
	app.post("/notifications/settings", url.Values{"summary_time": {"07:30"}})
	is.NoErr(app.web.SendReminders(ctx, day(1, 7, 31)))
	is.Equal(len(service.received(t)), 0)
	settings, err := app.store.Reminders(ctx, 1)
	is.NoErr(err)
	is.Equal(settings, store.ReminderSettings{SummaryMinute: store.NoSummary})

	// A subscription the push service has forgotten is deleted.
	app.post("/notifications/settings", url.Values{"summary": {"on"}, "summary_time": {"07:30"}})
	service.mu.Lock()
	service.status = http.StatusGone
	service.mu.Unlock()
	is.NoErr(app.web.SendReminders(ctx, day(2, 7, 31)))
	subs, err := app.store.PushSubscriptions(ctx, 1)
	is.NoErr(err)
	is.Equal(len(subs), 0)
}
