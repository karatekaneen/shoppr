// Package web serves the shopping list user interface over HTTP.
package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/karatekaneen/shoppr/internal/push"
	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

// Config configures the web server.
type Config struct {
	// BaseURL is the public URL of the app, e.g. https://shoppr.example.ts.net.
	BaseURL string
	// Google enables sign in with Google. It is optional when DevUserEmail is set.
	Google *GoogleConfig
	// AllowedEmails lists the Google accounts that may sign in.
	AllowedEmails []string
	// DevUserEmail enables a sign in button that logs in as this user without
	// any external provider. Only meant for local development.
	DevUserEmail string
	// Location is the time zone used when showing times. Defaults to time.Local.
	Location *time.Location
	// PushContact is the contact address push services see, a mailto: or
	// https: URL. Defaults to BaseURL.
	PushContact string
	// PushHTTP and PushAllowHost replace the client that delivers push
	// messages and the check of push service hosts. Only tests set them.
	PushHTTP      *http.Client
	PushAllowHost func(host string) bool
}

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	cfg          Config
	store        *store.Store
	log          *slog.Logger
	assetVersion string
	events       *hub
	google       *googleAuth
	sw           []byte
	// push is made from the stored VAPID key on first use; see pushClient.
	pushMu sync.Mutex
	push   *push.Client
}

// New creates a Server.
func New(cfg Config, st *store.Store, log *slog.Logger) (*Server, error) {
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/")
	if cfg.Google == nil && cfg.DevUserEmail == "" {
		return nil, errors.New("no sign in method configured: set up Google or a development user")
	}
	if cfg.Google != nil && len(cfg.AllowedEmails) == 0 {
		return nil, errors.New("google sign in requires at least one allowed email")
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("invalid base URL %q", cfg.BaseURL)
	}
	// The development sign in lets anyone who can reach the server in as the
	// development user, so it must never be enabled on a reachable server.
	if cfg.DevUserEmail != "" && !isLoopback(base.Hostname()) {
		return nil, errors.New("development sign in is only allowed when the base URL is localhost")
	}

	version, err := hashFS(staticFS)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, store: st, log: log, assetVersion: version, events: newHub()}
	if cfg.Google != nil {
		s.google = newGoogleAuth(*cfg.Google, cfg.BaseURL+googleCallbackPath)
	}
	if s.sw, err = serviceWorker(version); err != nil {
		return nil, err
	}
	return s, nil
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public routes.
	mux.Handle("GET /static/", s.staticHandler())
	mux.HandleFunc("GET /manifest.webmanifest", s.manifest)
	mux.HandleFunc("GET /sw.js", s.serviceWorker)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.Handle("GET /login", s.handle(s.loginPage))
	mux.Handle("POST /login/dev", s.handle(s.devLogin))
	mux.Handle("GET /auth/google", s.handle(s.googleStart))
	mux.Handle("GET "+googleCallbackPath, s.handle(s.googleCallback))
	mux.Handle("POST /logout", s.handle(s.logout))

	// Routes that require a signed in user.
	mux.Handle("GET /{$}", s.authed(s.home))
	mux.Handle("GET /households", s.authed(s.householdsPage))
	mux.Handle("POST /households", s.authed(s.createHousehold))
	mux.Handle("POST /households/{household}/select", s.authed(s.selectHousehold))
	mux.Handle("GET /households/{household}/search", s.authed(s.search))
	mux.Handle("GET /households/{household}/week", s.authed(s.weekPage))
	mux.Handle("GET /households/{household}", s.authed(s.householdPage))
	mux.Handle("POST /households/{household}/rename", s.authed(s.renameHousehold))
	mux.Handle("POST /households/{household}/archive", s.authed(s.archiveHousehold))
	mux.Handle("POST /households/{household}/restore", s.authed(s.restoreHousehold))
	mux.Handle("POST /households/{household}/lists", s.authed(s.createList))
	mux.Handle("POST /households/{household}/invitations", s.authed(s.invite))
	mux.Handle("POST /households/{household}/invitations/{invitation}/revoke", s.authed(s.revokeInvitation))
	mux.Handle("POST /households/{household}/members/{user}/remove", s.authed(s.removeMember))
	mux.Handle("GET /notifications", s.authed(s.notificationsPage))
	mux.Handle("POST /notifications/subscribe", s.authed(s.subscribePush))
	mux.Handle("POST /notifications/unsubscribe", s.authed(s.unsubscribePush))
	mux.Handle("POST /notifications/settings", s.authed(s.saveReminders))
	mux.Handle("POST /notifications/test", s.authed(s.testPush))
	mux.Handle("POST /invitations/{invitation}/accept", s.authed(s.acceptInvitation))
	mux.Handle("POST /invitations/{invitation}/decline", s.authed(s.declineInvitation))
	mux.Handle("GET /lists/{list}", s.authed(s.listView))
	mux.Handle("GET /lists/{list}/items", s.authed(s.itemsPartial))
	mux.Handle("POST /lists/{list}/items", s.authed(s.addItem))
	mux.Handle("GET /lists/{list}/events", s.authed(s.listEvents))
	mux.Handle("POST /lists/{list}/items/{item}/check", s.authed(s.checkItem))
	mux.Handle("POST /lists/{list}/items/{item}/move/{target}", s.authed(s.moveItem))
	mux.Handle("POST /lists/{list}/items/{item}/uncheck", s.authed(s.uncheckItem))
	mux.Handle("POST /lists/{list}/items/{item}/delete", s.authed(s.deleteItem))
	mux.Handle("POST /lists/{list}/start", s.authed(s.startTrip))
	mux.Handle("POST /lists/{list}/stop", s.authed(s.stopTrip))
	mux.Handle("GET /lists/{list}/settings", s.authed(s.settingsPage))
	mux.Handle("POST /lists/{list}/rename", s.authed(s.renameList))
	mux.Handle("POST /lists/{list}/delete", s.authed(s.deleteList))
	mux.Handle("POST /lists/{list}/staples", s.authed(s.addStaple))
	mux.Handle("POST /lists/{list}/staples/{staple}/delete", s.authed(s.deleteStaple))
	mux.Handle("POST /lists/{list}/staples/{staple}/add", s.authed(s.addStapleItem))
	mux.Handle("GET /lists/{list}/history", s.authed(s.historyPage))
	mux.Handle("GET /lists/{list}/history/{trip}", s.authed(s.tripPage))
	mux.Handle("POST /lists/{list}/history/{trip}/cost", s.authed(s.setTripCost))
	mux.Handle("GET /lists/{list}/stats", s.authed(s.statsPage))
	mux.Handle("POST /households/{household}/todos", s.authed(s.createTodoList))
	mux.Handle("POST /lists/{list}/todos/{todo}", s.authed(s.shoppingTask))
	mux.Handle("GET /todos/{todo}", s.authed(s.todoView))
	mux.Handle("GET /todos/{todo}/tasks", s.authed(s.tasksPartial))
	mux.Handle("POST /todos/{todo}/tasks", s.authed(s.addTask))
	mux.Handle("GET /todos/{todo}/events", s.authed(s.todoEvents))
	mux.Handle("GET /todos/{todo}/tasks/new", s.authed(s.newTaskPage))
	mux.Handle("GET /todos/{todo}/tasks/{task}", s.authed(s.taskPage))
	mux.Handle("POST /todos/{todo}/tasks/{task}/plan", s.authed(s.planTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}/assign", s.authed(s.assignTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}", s.authed(s.saveTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}/done/{n}", s.authed(s.completeTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}/undone/{n}", s.authed(s.uncompleteTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}/reorder", s.authed(s.reorderTask))
	mux.Handle("POST /todos/{todo}/tasks/{task}/delete", s.authed(s.deleteTask))
	mux.Handle("POST /todos/{todo}/sort", s.authed(s.setTodoSort))
	mux.Handle("GET /todos/{todo}/settings", s.authed(s.todoSettingsPage))
	mux.Handle("POST /todos/{todo}/rename", s.authed(s.renameTodoList))
	mux.Handle("POST /todos/{todo}/checklist", s.authed(s.setChecklist))
	mux.Handle("POST /todos/{todo}/reset", s.authed(s.resetTodoList))
	mux.Handle("POST /todos/{todo}/delete", s.authed(s.deleteTodoList))
	mux.Handle("/", s.handle(func(http.ResponseWriter, *http.Request) error { return store.ErrNotFound }))

	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(s.cfg.BaseURL); err != nil {
		s.log.Warn("base URL is not a valid trusted origin", "err", err)
	}

	var h http.Handler = mux
	h = csrf.Handler(h)
	h = limitBody(h)
	h = securityHeaders(h, s.secureCookies())
	h = s.recoverPanics(h)
	h = s.logRequests(h)
	return h
}

// handlerFunc is an HTTP handler that may fail.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// userHandlerFunc is a handler for a signed in user.
type userHandlerFunc func(w http.ResponseWriter, r *http.Request, u store.User) error

func (s *Server) handle(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			s.handleError(w, r, store.User{}, err)
		}
	})
}

func (s *Server) authed(h userHandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if errors.Is(err, errNoSession) {
			redirect(w, r, "/login")
			return
		}
		if err == nil {
			err = h(w, r, u)
		}
		if err != nil {
			s.handleError(w, r, u, err)
		}
	})
}

// handleError maps errors to HTTP responses.
func (s *Server) handleError(w http.ResponseWriter, r *http.Request, u store.User, err error) {
	var (
		status  int
		title   string
		message string
	)
	switch {
	case errors.Is(err, store.ErrNotFound):
		status, title, message = http.StatusNotFound, "Hittades inte", "Sidan eller saken du letar efter finns inte."
	case errors.Is(err, store.ErrInvalid):
		status, title, message = http.StatusBadRequest, "Ogiltig uppgift", "Kontrollera det du skrev och försök igen."
	case errors.Is(err, store.ErrConflict):
		status, title, message = http.StatusConflict, "Det gick inte", "Listan har ändrats. Ladda om sidan och försök igen."
	case errors.Is(err, errForbidden), errors.Is(err, store.ErrForbidden):
		status, title, message = http.StatusForbidden, "Ingen behörighet", "Kontot har inte behörighet att använda appen."
	case errors.Is(err, context.Canceled):
		return
	default:
		status, title, message = http.StatusInternalServerError, "Något gick fel", "Försök igen om en stund."
		s.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}

	if isHTMX(r) {
		// htmx does not swap error responses; keep the body short.
		http.Error(w, message, status)
		return
	}
	if err := s.render(w, r, status, views.ErrorPage(s.page(r, u, title), message)); err != nil {
		s.log.ErrorContext(r.Context(), "render error page", "err", err)
	}
}

// redirect sends the client to url; htmx requests are told to navigate fully.
func redirect(w http.ResponseWriter, r *http.Request, url string) {
	if isHTMX(r) && !isBoosted(r) {
		w.Header().Set("HX-Redirect", url)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, url, http.StatusSeeOther)
}

func isHTMX(r *http.Request) bool    { return r.Header.Get("HX-Request") == "true" }
func isBoosted(r *http.Request) bool { return r.Header.Get("HX-Boosted") == "true" }

// isLoopback reports whether host is localhost or a loopback address.
func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// formID parses a numeric form value. Invalid ids are reported as invalid input.
func formID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.FormValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, store.ErrInvalid
	}
	return id, nil
}

// pathID parses a numeric path value. Invalid ids are reported as not found.
func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, store.ErrNotFound
	}
	return id, nil
}

func (s *Server) staticHandler() http.Handler {
	files := http.FileServerFS(staticFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r) // no directory listings
			return
		}
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

const manifestJSON = `{
  "name": "Shoppr",
  "short_name": "Shoppr",
  "description": "Gemensam inköpslista",
  "lang": "sv",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#0d0d0f",
  "theme_color": "#0d0d0f",
  "icons": [
    {"src": "/static/icon-192.png", "sizes": "192x192", "type": "image/png"},
    {"src": "/static/icon-512.png", "sizes": "512x512", "type": "image/png"},
    {"src": "/static/icon-maskable-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"}
  ]
}
`

func (s *Server) manifest(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(manifestJSON))
}

// serviceWorkerTemplate caches static assets for fast start-up. Pages are
// always fetched from the network since the list must be up to date.
var serviceWorkerTemplate = template.Must(template.New("sw").Parse(`// Generated by the server.
const CACHE = "shoppr-{{.Version}}";
const ASSETS = [{{range $i, $a := .Assets}}{{if $i}}, {{end}}"{{$a}}?v={{$.Version}}"{{end}}];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(ASSETS)));
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE && k !== "shoppr-pages").map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

// List and to-do list pages are kept so that a list can be opened without
// coverage. They are fetched from the network first and only served from the
// cache when the network fails. Signing out deletes the copies.
const PAGES = "shoppr-pages";
const LIST_PAGE = /^\/(lists|todos)\/\d+$/;

self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin) {
    return;
  }
  if (LIST_PAGE.test(url.pathname)) {
    event.respondWith(
      fetch(event.request)
        .then((response) => {
          if (response.ok && !response.redirected) {
            const copy = response.clone();
            event.waitUntil(caches.open(PAGES).then((cache) => cache.put(url.pathname, copy)));
          }
          return response;
        })
        .catch(() => caches.open(PAGES).then((cache) => cache.match(url.pathname)).then((cached) => cached || Response.error())),
    );
    return;
  }
  if (url.pathname.startsWith("/static/")) {
    event.respondWith(caches.match(event.request).then((cached) => cached || fetch(event.request)));
  }
});

// Reminders arrive as Web Push messages with a title, a body, the page to
// open and a tag that replaces an earlier notification of the same kind.
self.addEventListener("push", (event) => {
  let data = {};
  try {
    data = event.data ? event.data.json() : {};
  } catch {
    data = { body: event.data ? event.data.text() : "" };
  }
  event.waitUntil(self.registration.showNotification(data.title || "Shoppr", {
    body: data.body || "",
    tag: data.tag || undefined,
    icon: "/static/icon-192.png",
    badge: "/static/icon-192.png",
    data: { url: data.url || "/" },
  }));
});

// A click opens the page of the notification, in an open window if there is one.
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const path = event.notification.data && event.notification.data.url;
  const target = new URL(typeof path === "string" && path.startsWith("/") && !path.startsWith("//") ? path : "/", self.location.origin);
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((windows) => {
      for (const client of windows) {
        if (new URL(client.url).origin === target.origin && "navigate" in client) {
          return client.focus().then(() => client.navigate(target.href));
        }
      }
      return self.clients.openWindow(target.href);
    }),
  );
});
`))

func serviceWorker(version string) ([]byte, error) {
	assets, err := staticAssets()
	if err != nil {
		return nil, err
	}
	slices.Sort(assets)
	var buf bytes.Buffer
	err = serviceWorkerTemplate.Execute(&buf, map[string]any{"Version": version, "Assets": assets})
	if err != nil {
		return nil, fmt.Errorf("render service worker: %w", err)
	}
	return buf.Bytes(), nil
}

func (s *Server) serviceWorker(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(s.sw)
}
