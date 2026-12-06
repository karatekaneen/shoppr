package web_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web"
	"github.com/matryer/is"
)

const devEmail = "dev@example.com"

type testApp struct {
	t      *testing.T
	store  *store.Store
	server *httptest.Server
	client *http.Client
	web    *web.Server
}

func newApp(t *testing.T, cfg web.Config) *testApp {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	log := slog.New(slog.DiscardHandler)
	ts := httptest.NewUnstartedServer(nil)
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://" + ts.Listener.Addr().String()
	}
	srv, err := web.New(cfg, st, log)
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = srv.Handler()
	ts.Start()
	t.Cleanup(ts.Close)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &testApp{t: t, store: st, server: ts, client: client, web: srv}
}

func newDevApp(t *testing.T) *testApp {
	return newApp(t, web.Config{DevUserEmail: devEmail})
}

type response struct {
	status int
	header http.Header
	body   string
}

func (a *testApp) do(method, path string, form url.Values, headers map[string]string) response {
	a.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(a.t.Context(), method, a.server.URL+path, body)
	if err != nil {
		a.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return response{status: resp.StatusCode, header: resp.Header, body: string(b)}
}

func (a *testApp) get(path string) response { return a.do(http.MethodGet, path, nil, nil) }

func (a *testApp) post(path string, form url.Values) response {
	if form == nil {
		form = url.Values{}
	}
	return a.do(http.MethodPost, path, form, nil)
}

func (a *testApp) htmx(method, path string, form url.Values) response {
	return a.do(method, path, form, map[string]string{"HX-Request": "true"})
}

// as returns a copy of the app whose requests are made as a new user with the
// given email, signed in through a session created directly in the store.
func (a *testApp) as(email string) *testApp {
	a.t.Helper()
	u, err := a.store.UpsertUser(a.t.Context(), email, "")
	if err != nil {
		a.t.Fatal(err)
	}
	token := "token-" + email
	sum := sha256.Sum256([]byte(token))
	if err := a.store.CreateSession(a.t.Context(), hex.EncodeToString(sum[:]), u.ID, time.Now().Add(time.Hour)); err != nil {
		a.t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	base, _ := url.Parse(a.server.URL)
	jar.SetCookies(base, []*http.Cookie{{Name: "shoppr_session", Value: token}})
	other := *a
	other.client = &http.Client{Jar: jar, CheckRedirect: a.client.CheckRedirect}
	return &other
}

// createHousehold creates a household as the current user.
func (a *testApp) createHousehold(name string) {
	a.t.Helper()
	if resp := a.post("/households", url.Values{"name": {name}}); resp.status != http.StatusSeeOther {
		a.t.Fatalf("create household: status %d", resp.status)
	}
}

func (a *testApp) devLogin() {
	a.t.Helper()
	resp := a.post("/login/dev", nil)
	if resp.status != http.StatusSeeOther {
		a.t.Fatalf("dev login: status %d", resp.status)
	}
}

func TestNewRequiresSignInMethod(t *testing.T) {
	is := is.New(t)
	_, err := web.New(web.Config{}, nil, slog.New(slog.DiscardHandler))
	is.True(err != nil) // neither Google nor a development user

	_, err = web.New(web.Config{Google: &web.GoogleConfig{ClientID: "id", ClientSecret: "secret"}}, nil, slog.New(slog.DiscardHandler))
	is.True(err != nil) // Google without an allow list
}

func TestRequiresLogin(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)

	resp := app.get("/")
	is.Equal(resp.status, http.StatusSeeOther)
	is.Equal(resp.header.Get("Location"), "/login")

	// htmx polling gets a client side redirect instead of a login page in #items.
	resp = app.htmx(http.MethodGet, "/lists/1/items", nil)
	is.Equal(resp.status, http.StatusOK)
	is.Equal(resp.header.Get("HX-Redirect"), "/login")

	resp = app.get("/login")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "Logga in som dev@example.com"))
	is.True(!strings.Contains(resp.body, "Logga in med Google"))
}

func TestPublicAssets(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)

	resp := app.get("/manifest.webmanifest")
	is.Equal(resp.status, http.StatusOK)
	var manifest map[string]any
	is.NoErr(json.Unmarshal([]byte(resp.body), &manifest))
	is.Equal(manifest["display"], "standalone")

	resp = app.get("/sw.js")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `"/static/htmx.min.js?v=`))

	resp = app.get("/static/app.css?v=abc")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.header.Get("Cache-Control"), "immutable"))

	is.Equal(app.get("/healthz").status, http.StatusOK)
	is.Equal(app.get("/does-not-exist").status, http.StatusNotFound)
}

func TestShoppingFlow(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")

	resp := app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	is.Equal(resp.status, http.StatusSeeOther)
	is.Equal(resp.header.Get("Location"), "/lists/1")

	resp = app.post("/lists/1/staples", url.Values{"name": {"Kaffe"}})
	is.Equal(resp.header.Get("Location"), "/lists/1/settings")

	// Staples are offered while writing the list.
	resp = app.get("/lists/1")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `hx-post="/lists/1/staples/1/add"`))
	is.True(strings.Contains(resp.body, "Starta handling"))

	resp = app.htmx(http.MethodPost, "/lists/1/staples/1/add", url.Values{})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `<span class="name">Kaffe</span>`))

	resp = app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}, "quantity": {"2 l"}})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `<span class="name">Mjölk</span>`))
	is.True(strings.Contains(resp.body, `<span class="qty">2 l</span>`))
	is.True(strings.Contains(resp.body, `class="avatar c1" title="dev"`))

	resp = app.post("/lists/1/start", nil)
	is.Equal(resp.header.Get("Location"), "/lists/1")
	resp = app.get("/lists/1")
	is.True(strings.Contains(resp.body, "data-wake-lock"))
	is.True(strings.Contains(resp.body, "Avsluta handling"))

	// Checking off an item shows an undo toast out of band.
	resp = app.htmx(http.MethodPost, "/lists/1/items/2/check", url.Values{})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `class="item checked"`))
	is.True(strings.Contains(resp.body, `hx-swap-oob="true"`))
	is.True(strings.Contains(resp.body, "/lists/1/items/2/uncheck"))

	resp = app.htmx(http.MethodPost, "/lists/1/items/2/uncheck", url.Values{})
	is.Equal(resp.status, http.StatusOK)
	is.True(!strings.Contains(resp.body, `class="item checked"`))

	resp = app.htmx(http.MethodPost, "/lists/1/items/2/check", url.Values{})
	is.Equal(resp.status, http.StatusOK)

	resp = app.post("/lists/1/stop", url.Values{"cost": {"tolv kronor"}})
	is.Equal(resp.status, http.StatusBadRequest) // an invalid cost does not stop the trip

	resp = app.post("/lists/1/stop", url.Values{"cost": {"1 245,50"}})
	is.Equal(resp.header.Get("Location"), "/lists/1")

	// Coffee was not bought, so it is carried over to the next trip.
	resp = app.get("/lists/1")
	is.True(strings.Contains(resp.body, `<span class="name">Kaffe</span>`))
	is.True(!strings.Contains(resp.body, `<span class="name">Mjölk</span>`))
	is.True(strings.Contains(resp.body, `&#34;Mjölk&#34;`)) // names for fuzzy finding

	resp = app.get("/lists/1/history")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "1 vara<"))
	is.True(strings.Contains(resp.body, "/lists/1/history/1"))

	is.True(strings.Contains(resp.body, "1\u202f245,50 kr"))

	resp = app.get("/lists/1/history/1")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "Mjölk"))
	is.True(strings.Contains(resp.body, `value="1245,50"`))

	// The cost can be changed and cleared afterwards.
	resp = app.post("/lists/1/history/1/cost", url.Values{"cost": {"999"}})
	is.Equal(resp.header.Get("Location"), "/lists/1/history/1")
	is.True(strings.Contains(app.get("/lists/1/history").body, "999 kr"))
	app.post("/lists/1/history/1/cost", url.Values{"cost": {""}})
	is.True(!strings.Contains(app.get("/lists/1/history").body, "999 kr"))

	resp = app.get("/lists/1/stats")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "Mest köpta"))
	is.True(strings.Contains(resp.body, "Handlingar per vecka")) // no costs left, so trips are charted

	// The current trip has no history page.
	resp = app.get("/lists/1/history/2")
	is.Equal(resp.status, http.StatusSeeOther)
}

func TestPollingRefreshesWhenTripChanges(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})

	resp := app.htmx(http.MethodGet, "/lists/1/items?trip=1&status=planned", nil)
	is.Equal(resp.status, http.StatusOK)
	is.Equal(resp.header.Get("HX-Refresh"), "")
	is.True(strings.Contains(resp.body, `id="items"`))

	app.post("/lists/1/start", nil) // the other person starts shopping

	resp = app.htmx(http.MethodGet, "/lists/1/items?trip=1&status=planned", nil)
	is.Equal(resp.header.Get("HX-Refresh"), "true")
}

func TestListSettings(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})

	resp := app.post("/lists/1/rename", url.Values{"name": {"Willys"}})
	is.Equal(resp.header.Get("Location"), "/lists/1/settings")
	is.True(strings.Contains(app.get("/").body, "Willys"))

	resp = app.post("/lists/1/rename", url.Values{"name": {"  "}})
	is.Equal(resp.status, http.StatusBadRequest)

	resp = app.post("/lists/1/staples", url.Values{"name": {"Kaffe"}, "return": {"stats"}})
	is.Equal(resp.header.Get("Location"), "/lists/1/stats")
	resp = app.get("/lists/1/settings")
	is.True(strings.Contains(resp.body, "Kaffe"))

	resp = app.post("/lists/1/staples/1/delete", nil)
	is.Equal(resp.header.Get("Location"), "/lists/1/settings")
	is.True(!strings.Contains(app.get("/lists/1/settings").body, "Ta bort Kaffe"))

	resp = app.post("/lists/1/delete", nil)
	is.Equal(resp.header.Get("Location"), "/")
	is.Equal(app.get("/lists/1").status, http.StatusNotFound)
}

func TestOtherHouseholdsAreHidden(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)

	neighbour := app.as("neighbour@example.com")
	neighbour.createHousehold("Grannarna")
	neighbour.post("/households/1/lists", url.Values{"name": {"Grannens"}})

	app.devLogin()
	home := app.get("/").body
	is.True(!strings.Contains(home, "Grannarna"))
	is.True(!strings.Contains(home, "Grannens"))
	is.True(strings.Contains(home, "Välkommen till Shoppr")) // not a member of anything

	is.Equal(app.get("/households/1").status, http.StatusNotFound)
	is.Equal(app.get("/lists/1").status, http.StatusNotFound)
	is.Equal(app.post("/lists/1/start", nil).status, http.StatusNotFound)
	is.Equal(app.post("/households/1/lists", url.Values{"name": {"Intrång"}}).status, http.StatusNotFound)
	is.Equal(app.post("/households/1/rename", url.Values{"name": {"Hackat"}}).status, http.StatusNotFound)
	is.Equal(app.post("/households/1/archive", nil).status, http.StatusNotFound)
	is.Equal(app.post("/households/1/restore", nil).status, http.StatusNotFound)
	is.Equal(app.post("/households/1/invitations", url.Values{"user": {"2"}}).status, http.StatusNotFound)
}

func TestInviteFlow(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	anna := app.as("anna@example.com")
	erik := app.as("erik@example.com")
	app.as("lisa@example.com")

	anna.createHousehold("Hemmet")
	anna.post("/households/1/lists", url.Values{"name": {"ICA"}})

	// The invite picker shows every user who is not already in the household.
	page := anna.get("/households/1").body
	is.True(strings.Contains(page, "erik (erik@example.com)"))
	is.True(strings.Contains(page, "lisa (lisa@example.com)"))
	is.True(!strings.Contains(page, "anna (anna@example.com)"))

	resp := anna.post("/households/1/invitations", url.Values{"user": {"2"}})
	is.Equal(resp.header.Get("Location"), "/households/1")
	page = anna.get("/households/1").body
	is.True(strings.Contains(page, "Väntar"))
	is.True(!strings.Contains(page, "erik (erik@example.com)")) // already invited

	// Erik sees the invitation but not the household until he accepts.
	home := erik.get("/").body
	is.True(strings.Contains(home, "anna bjöd in dig"))
	is.Equal(erik.get("/lists/1").status, http.StatusNotFound)

	resp = erik.post("/invitations/1/accept", nil)
	is.Equal(resp.header.Get("Location"), "/")
	is.Equal(erik.get("/lists/1").status, http.StatusOK)
	is.True(strings.Contains(erik.get("/").body, "ICA"))

	// Members can invite too, but only the owner can archive.
	is.Equal(erik.post("/households/1/archive", nil).status, http.StatusForbidden)
	resp = erik.post("/households/1/members/2/remove", nil)
	is.Equal(resp.header.Get("Location"), "/") // left
	is.Equal(erik.get("/lists/1").status, http.StatusNotFound)
}

func TestArchiveAndRestoreHousehold(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	anna := app.as("anna@example.com")
	anna.createHousehold("Hemmet")
	anna.post("/households/1/lists", url.Values{"name": {"ICA"}})

	resp := anna.post("/households/1/archive", nil)
	is.Equal(resp.header.Get("Location"), "/")
	is.Equal(anna.get("/lists/1").status, http.StatusNotFound)
	home := anna.get("/").body
	is.True(strings.Contains(home, "Arkiverade hushåll"))
	is.True(strings.Contains(home, "/households/1/restore"))

	anna.post("/households/1/restore", nil)
	is.Equal(anna.get("/lists/1").status, http.StatusOK)
}

func TestCrossOriginPostIsRejected(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()

	resp := app.do(http.MethodPost, "/households", url.Values{"name": {"Evil"}}, map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Origin":         "https://evil.example.com",
	})
	is.Equal(resp.status, http.StatusForbidden)

	users, err := app.store.Users(t.Context())
	is.NoErr(err)
	households, err := app.store.Households(t.Context(), users[0].ID)
	is.NoErr(err)
	is.Equal(len(households), 0)
}

func TestLogout(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	is.Equal(app.get("/").status, http.StatusOK)

	resp := app.post("/logout", nil)
	is.Equal(resp.header.Get("Location"), "/login")
	is.Equal(app.get("/").status, http.StatusSeeOther)
}

// fakeGoogle implements the parts of Google's OAuth endpoints the app uses.
func fakeGoogle(t *testing.T, email string, verified bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "good-code" || r.FormValue("code_verifier") == "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"access","token_type":"Bearer","expires_in":3600}`))
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"email":          email,
			"email_verified": verified,
			"name":           "Anna Svensson",
			"given_name":     "Anna",
		})
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func newGoogleApp(t *testing.T, email string, verified bool) *testApp {
	google := fakeGoogle(t, email, verified)
	return newApp(t, web.Config{
		AllowedEmails: []string{"anna@example.com"},
		Google: &web.GoogleConfig{
			ClientID:     "client",
			ClientSecret: "secret",
			AuthURL:      google.URL + "/auth",
			TokenURL:     google.URL + "/token",
			UserInfoURL:  google.URL + "/userinfo",
		},
	})
}

// startGoogleLogin follows the app's redirect to Google and returns the state.
func (a *testApp) startGoogleLogin() string {
	a.t.Helper()
	resp := a.get("/auth/google")
	if resp.status != http.StatusFound {
		a.t.Fatalf("start login: status %d", resp.status)
	}
	loc, err := url.Parse(resp.header.Get("Location"))
	if err != nil {
		a.t.Fatal(err)
	}
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != a.server.URL+"/auth/google/callback" {
		a.t.Fatalf("unexpected auth URL %s", loc)
	}
	return q.Get("state")
}

func TestGoogleLogin(t *testing.T) {
	is := is.New(t)
	app := newGoogleApp(t, "Anna@Example.com", true)

	resp := app.get("/login")
	is.True(strings.Contains(resp.body, "Fortsätt med Google"))
	is.True(!strings.Contains(resp.body, "Utvecklingsläge"))
	is.Equal(app.post("/login/dev", nil).status, http.StatusNotFound)

	state := app.startGoogleLogin()
	resp = app.get("/auth/google/callback?code=good-code&state=" + url.QueryEscape(state))
	is.Equal(resp.status, http.StatusSeeOther)
	is.Equal(resp.header.Get("Location"), "/")

	resp = app.get("/")
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "<span>anna@example.com</span>")) // in the account menu
}

func TestGoogleLoginRejectsWrongState(t *testing.T) {
	is := is.New(t)
	app := newGoogleApp(t, "anna@example.com", true)

	app.startGoogleLogin()
	resp := app.get("/auth/google/callback?code=good-code&state=forged")
	is.Equal(resp.header.Get("Location"), "/login?error=failed")
	is.Equal(app.get("/").status, http.StatusSeeOther)
}

func TestGoogleLoginRejectsUnknownAccounts(t *testing.T) {
	for name, tc := range map[string]struct {
		email    string
		verified bool
	}{
		"not allowed":    {"mallory@example.com", true},
		"not verified":   {"anna@example.com", false},
		"empty response": {"", true},
	} {
		t.Run(name, func(t *testing.T) {
			is := is.New(t)
			app := newGoogleApp(t, tc.email, tc.verified)

			state := app.startGoogleLogin()
			resp := app.get("/auth/google/callback?code=good-code&state=" + url.QueryEscape(state))
			is.Equal(resp.header.Get("Location"), "/login?error=forbidden")
			is.Equal(app.get("/").status, http.StatusSeeOther)
		})
	}
}

func TestDevLoginRequiresLocalhost(t *testing.T) {
	is := is.New(t)
	log := slog.New(slog.DiscardHandler)
	for _, base := range []string{"https://shoppr.example.ts.net", "http://192.168.1.10:8080"} {
		_, err := web.New(web.Config{DevUserEmail: devEmail, BaseURL: base}, nil, log)
		is.True(err != nil) // anyone reaching the server could sign in
	}
	for _, base := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		_, err := web.New(web.Config{DevUserEmail: devEmail, BaseURL: base}, nil, log)
		is.NoErr(err)
	}
	_, err := web.New(web.Config{DevUserEmail: devEmail, BaseURL: "not a url"}, nil, log)
	is.True(err != nil)
}

func TestSecurityHeaders(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()

	resp := app.get("/")
	csp := resp.header.Get("Content-Security-Policy")
	is.True(strings.Contains(csp, "default-src 'self'"))
	is.True(strings.Contains(csp, "frame-ancestors 'none'"))
	is.True(!strings.Contains(csp, "script-src 'self' 'unsafe-inline'")) // no inline scripts
	is.Equal(resp.header.Get("X-Frame-Options"), "DENY")
	is.Equal(resp.header.Get("X-Content-Type-Options"), "nosniff")
	is.Equal(resp.header.Get("Cache-Control"), "private, no-cache") // private pages
	is.Equal(resp.header.Get("Strict-Transport-Security"), "")      // plain HTTP in tests

	is.Equal(app.get("/static/").status, http.StatusNotFound) // no directory listing
}

func TestLargeBodiesAreRejected(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()

	resp := app.post("/households", url.Values{"name": {strings.Repeat("x", 100_000)}})
	is.True(resp.status >= 400) // the form cannot be read past the limit

	users, err := app.store.Users(t.Context())
	is.NoErr(err)
	households, err := app.store.Households(t.Context(), users[0].ID)
	is.NoErr(err)
	is.Equal(len(households), 0)
}

func TestUserInputIsEscaped(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	const evil = `<img src=x onerror=alert(1)>"'`
	app.createHousehold(evil)
	app.post("/households/1/lists", url.Values{"name": {evil}})
	app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {evil}, "quantity": {evil}})

	for _, path := range []string{"/", "/households/1", "/lists/1", "/lists/1/settings"} {
		body := app.get(path).body
		is.True(!strings.Contains(body, "<img src=x")) // escaped everywhere
	}
}

// TestEveryRouteIsScopedToMembers creates a household with data in every
// table and then tries every route on it as a user who is not a member.
func TestEveryRouteIsScopedToMembers(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)

	owner := app.as("owner@example.com")
	owner.createHousehold("Hemmet")
	owner.post("/households/1/lists", url.Values{"name": {"ICA"}})
	owner.post("/lists/1/staples", url.Values{"name": {"Kaffe"}})
	owner.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}})
	owner.post("/lists/1/start", nil)
	owner.htmx(http.MethodPost, "/lists/1/items/1/check", nil)
	owner.post("/lists/1/stop", url.Values{"cost": {"100"}}) // trip 1 is finished, trip 2 is open
	owner.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Bröd"}})
	owner.post("/households/1/todos", url.Values{"name": {"Hemmet"}})
	owner.htmx(http.MethodPost, "/todos/1/tasks", url.Values{"title": {"Städa"}})
	invitee := app.as("invitee@example.com")
	owner.post("/households/1/invitations", url.Values{"user": {"2"}})

	outsider := app.as("outsider@example.com")
	outsider.createHousehold("Eget") // a real member elsewhere, household 2

	routes := []struct{ method, path string }{
		{"GET", "/households/1"},
		{"POST", "/households/1/rename"},
		{"POST", "/households/1/select"},
		{"GET", "/households/1/search?q=ica"},
		{"GET", "/households/1/week"},
		{"POST", "/households/1/archive"},
		{"POST", "/households/1/restore"},
		{"POST", "/households/1/lists"},
		{"POST", "/households/1/invitations"},
		{"POST", "/households/1/invitations/1/revoke"},
		{"POST", "/households/1/members/1/remove"},
		{"POST", "/invitations/1/accept"},
		{"POST", "/invitations/1/decline"},
		{"GET", "/lists/1"},
		{"GET", "/lists/1/items?trip=2&status=planned"},
		{"POST", "/lists/1/items"},
		{"GET", "/lists/1/events"},
		{"POST", "/lists/1/items/2/check"},
		{"POST", "/lists/1/items/2/move/1"},
		{"POST", "/lists/1/items/2/uncheck"},
		{"POST", "/lists/1/items/2/delete"},
		{"POST", "/lists/1/start"},
		{"POST", "/lists/1/stop"},
		{"GET", "/lists/1/settings"},
		{"POST", "/lists/1/rename"},
		{"POST", "/lists/1/delete"},
		{"POST", "/lists/1/staples"},
		{"POST", "/lists/1/staples/1/delete"},
		{"POST", "/lists/1/staples/1/add"},
		{"GET", "/lists/1/history"},
		{"GET", "/lists/1/history/1"},
		{"POST", "/lists/1/history/1/cost"},
		{"GET", "/lists/1/stats"},
		{"POST", "/households/1/todos"},
		{"POST", "/lists/1/todos/1"},
		{"GET", "/todos/1"},
		{"GET", "/todos/1/tasks"},
		{"POST", "/todos/1/tasks"},
		{"GET", "/todos/1/events"},
		{"GET", "/todos/1/tasks/new"},
		{"GET", "/todos/1/tasks/1"},
		{"POST", "/todos/1/tasks/1/plan"},
		{"POST", "/todos/1/tasks/1/assign"},
		{"POST", "/todos/1/tasks/1"},
		{"POST", "/todos/1/tasks/1/done/0"},
		{"POST", "/todos/1/tasks/1/undone/0"},
		{"POST", "/todos/1/tasks/1/reorder"},
		{"POST", "/todos/1/tasks/1/delete"},
		{"POST", "/todos/1/sort"},
		{"GET", "/todos/1/settings"},
		{"POST", "/todos/1/rename"},
		{"POST", "/todos/1/checklist"},
		{"POST", "/todos/1/reset"},
		{"POST", "/todos/1/delete"},
	}
	form := url.Values{"name": {"Intrång"}, "title": {"Intrång"}, "user": {"3"}, "cost": {"1"}, "quantity": {"1"}, "sort": {"manual"}}
	for _, rt := range routes {
		var resp response
		if rt.method == "GET" {
			resp = outsider.do(rt.method, rt.path, nil, map[string]string{"HX-Request": "true"})
		} else {
			resp = outsider.do(rt.method, rt.path, form, map[string]string{"HX-Request": "true"})
		}
		if resp.status != http.StatusNotFound {
			t.Errorf("%s %s as a non-member: status %d, want 404", rt.method, rt.path, resp.status)
		}
	}

	// Nothing changed: the owner still sees everything as it was.
	h, err := app.store.Household(t.Context(), 1, 1)
	is.NoErr(err)
	is.Equal(h.Name, "Hemmet")
	is.True(!h.Archived())
	page := owner.get("/lists/1").body
	is.True(strings.Contains(page, `<span class="name">Bröd</span>`))
	is.True(strings.Contains(owner.get("/lists/1/settings").body, "Ta bort Kaffe"))
	is.True(strings.Contains(owner.get("/lists/1/history").body, "100 kr"))
	is.True(strings.Contains(invitee.get("/").body, "owner bjöd in dig")) // invitation intact
	todo := owner.get("/todos/1").body
	is.True(strings.Contains(todo, `<span class="name">Städa</span>`))
	is.True(!strings.Contains(todo, "Intrång"))
}

func TestCheckAndUncheckAreIdempotent(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}})

	// Replaying a queued check-off twice must not undo it.
	for range 2 {
		resp := app.htmx(http.MethodPost, "/lists/1/items/1/check", nil)
		is.Equal(resp.status, http.StatusOK)
		is.True(strings.Contains(resp.body, `class="item checked"`))
		is.True(strings.Contains(resp.body, `hx-post="/lists/1/items/1/uncheck"`))
		is.True(strings.Contains(resp.body, "avbockad")) // undo toast
	}
	for range 2 {
		resp := app.htmx(http.MethodPost, "/lists/1/items/1/uncheck", nil)
		is.True(!strings.Contains(resp.body, `class="item checked"`))
		is.True(strings.Contains(resp.body, `hx-post="/lists/1/items/1/check"`))
	}
}

func TestMoveItemBetweenLists(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	app.post("/households/1/lists", url.Values{"name": {"Lidl"}})
	app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Tvättmedel"}})

	page := app.get("/lists/1").body
	is.True(strings.Contains(page, "Flytta till"))
	is.True(strings.Contains(page, `hx-post="/lists/1/items/1/move/2"`))

	resp := app.htmx(http.MethodPost, "/lists/1/items/1/move/2", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(!strings.Contains(resp.body, "Tvättmedel</span>"))
	is.True(strings.Contains(resp.body, "flyttad till Lidl"))
	is.True(strings.Contains(app.get("/lists/2").body, `<span class="name">Tvättmedel</span>`))

	// Another household's list is not a valid target.
	neighbour := app.as("neighbour@example.com")
	neighbour.createHousehold("Grannarna")
	neighbour.post("/households/2/lists", url.Values{"name": {"Grannens"}})
	app.htmx(http.MethodPost, "/lists/2/items", url.Values{"name": {"Kaffe"}})
	is.Equal(app.htmx(http.MethodPost, "/lists/2/items/2/move/3", nil).status, http.StatusNotFound)
	is.True(strings.Contains(app.get("/lists/2").body, `<span class="name">Kaffe</span>`))
}

func TestEventsAreSentWhenTheListChanges(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	anna := app.as("anna@example.com")
	anna.createHousehold("Hemmet")
	anna.post("/households/1/lists", url.Values{"name": {"ICA"}})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+"/lists/1/events", nil)
	is.NoErr(err)
	resp, err := anna.client.Do(req)
	is.NoErr(err)
	defer resp.Body.Close()
	is.Equal(resp.StatusCode, http.StatusOK)
	is.Equal(resp.Header.Get("Content-Type"), "text/event-stream")

	lines := bufio.NewScanner(resp.Body)
	readUntil := func(want string) bool {
		for lines.Scan() {
			if lines.Text() == want {
				return true
			}
		}
		return false
	}
	is.True(readUntil("retry: 3000")) // the stream is open

	anna.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}})
	is.True(readUntil("event: change"))

	anna.post("/lists/1/start", nil)
	is.True(readUntil("event: change"))
}

func TestDeleteItemCanBeUndone(t *testing.T) {
	is := is.New(t)
	app := newDevApp(t)
	app.devLogin()
	app.createHousehold("Hemmet")
	app.post("/households/1/lists", url.Values{"name": {"ICA"}})
	app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}, "quantity": {"2 l"}})

	resp := app.htmx(http.MethodPost, "/lists/1/items/1/delete", nil)
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "borttagen")) // undo toast
	is.True(strings.Contains(resp.body, `name="name" value="Mjölk"`))
	is.True(strings.Contains(resp.body, `name="quantity" value="2 l"`))

	// The toast's form adds the item again through the normal route.
	resp = app.htmx(http.MethodPost, "/lists/1/items", url.Values{"name": {"Mjölk"}, "quantity": {"2 l"}})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, "Mjölk"))
}
