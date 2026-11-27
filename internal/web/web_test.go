package web_test

import (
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
	return &testApp{t: t, store: st, server: ts, client: client}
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
	resp = app.htmx(http.MethodPost, "/lists/1/items/2/toggle", url.Values{})
	is.Equal(resp.status, http.StatusOK)
	is.True(strings.Contains(resp.body, `class="item checked"`))
	is.True(strings.Contains(resp.body, `hx-swap-oob="true"`))
	is.True(strings.Contains(resp.body, "/lists/1/items/2/uncheck"))

	resp = app.htmx(http.MethodPost, "/lists/1/items/2/uncheck", url.Values{})
	is.Equal(resp.status, http.StatusOK)
	is.True(!strings.Contains(resp.body, `class="item checked"`))

	resp = app.htmx(http.MethodPost, "/lists/1/items/2/toggle", url.Values{})
	is.Equal(resp.status, http.StatusOK)

	resp = app.post("/lists/1/stop", url.Values{"cost": {"tolv kronor"}})
	is.Equal(resp.status, http.StatusBadRequest) // an invalid cost does not stop the trip

	resp = app.post("/lists/1/stop", url.Values{"cost": {"1 245,50"}})
	is.Equal(resp.header.Get("Location"), "/lists/1")

	// Coffee was not bought, so it is carried over to the next trip.
	resp = app.get("/lists/1")
	is.True(strings.Contains(resp.body, `<span class="name">Kaffe</span>`))
	is.True(!strings.Contains(resp.body, `<span class="name">Mjölk</span>`))
	is.True(strings.Contains(resp.body, `"Mjölk"`)) // names for fuzzy finding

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
	is.True(strings.Contains(resp.body, "Logga ut anna@example.com"))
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
