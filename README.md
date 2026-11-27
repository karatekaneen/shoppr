# Shoppr

A shared shopping list for households. You write the list at home, start a
shopping trip in the store, check things off, and the other phone follows
along. Finished trips become history and statistics.

Shoppr is a small, server-rendered Go application backed by a single SQLite
file. It is meant to run on something like a Raspberry Pi behind Tailscale and
be installed on phones as a PWA.

The user interface is in Swedish; all source code, comments and documentation
are in English.

## Screenshots

<table>
  <tr>
    <th>Households and lists</th>
    <th>Writing the list</th>
    <th>Fuzzy finding</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/01-home.png" alt="Start page with an invitation and the household's lists"></td>
    <td width="33%"><img src="docs/screenshots/02-list.png" alt="A planned trip with staples as quick picks"></td>
    <td width="33%"><img src="docs/screenshots/03-fuzzy-search.png" alt="Fuzzy finding of previous items"></td>
  </tr>
  <tr>
    <th>Shopping, with undo</th>
    <th>Finishing with a cost</th>
    <th>History</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/04-shopping.png" alt="An active trip with checked items and the undo toast"></td>
    <td width="33%"><img src="docs/screenshots/05-finish-with-cost.png" alt="Finishing a trip and entering what it cost"></td>
    <td width="33%"><img src="docs/screenshots/06-history.png" alt="History grouped by month with costs"></td>
  </tr>
  <tr>
    <th>A finished trip</th>
    <th>Statistics</th>
    <th>Rhythm and favourites</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/07-trip.png" alt="A finished trip with its cost and items"></td>
    <td width="33%"><img src="docs/screenshots/08-statistics.png" alt="Key figures and spending per week"></td>
    <td width="33%"><img src="docs/screenshots/09-statistics-charts.png" alt="Weekday chart, most bought items and records"></td>
  </tr>
  <tr>
    <th>Household and invitations</th>
    <th>Dark mode</th>
    <th></th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/10-household.png" alt="Household page with members and invitations"></td>
    <td width="33%"><img src="docs/screenshots/11-dark-mode.png" alt="The list in dark mode"></td>
    <td width="33%"></td>
  </tr>
</table>

The screenshots are generated from demo data with `tools/screenshots/run.sh`
and are kept up to date with the design (see [AGENTS.md](AGENTS.md)).

## Contents

- [Screenshots](#screenshots)
- [Features](#features)
- [Architecture](#architecture)
- [Data model](#data-model)
- [Multi-tenancy and permissions](#multi-tenancy-and-permissions)
- [Authentication](#authentication)
- [Security](#security)
- [Frontend](#frontend)
- [Development](#development)
- [Configuration](#configuration)
- [Deployment](#deployment)
- [Conventions](#conventions)

## Features

- **Households.** A user can belong to several households, each with its own
  lists. Members invite other users, who accept or decline. The owner can
  archive (soft delete) and restore a household.
- **Lists and staples.** Each list has staples, things that should always be
  at home, shown as quick picks while writing the list. They are never added
  automatically.
- **Fuzzy finding** of previously added items, done in the browser: `hmj`
  finds *Havremjölk*.
- **Shopping trips.** *Starta handling* starts a trip and keeps the screen on.
  Checked items move to *I korgen* with an undo button. *Avsluta* finishes the
  trip, optionally with what it cost, and carries unchecked items over to the
  next trip.
- **Sync** by polling every 10 seconds; the other phone switches to shopping
  mode by itself when a trip starts or stops.
- **History** per month with costs, editable afterwards.
- **Statistics:** spending per week, which weekdays you shop on, the most
  bought items, records such as the fastest trip, and suggestions for new
  staples (items bought on at least half of the last 10 trips).
- **PWA** with a web manifest and a service worker that caches static assets.

## Architecture

```
cmd/shoppr            entry point: configuration from the environment, logging, HTTP server
internal/store        SQLite data access, migrations, per-item statistics
internal/insights     trip statistics for the statistics page (pure functions)
internal/money        parsing and formatting of kronor; amounts are stored in öre
internal/web          HTTP handlers, authentication, middleware, static files
internal/web/views    templ components (*.templ) and their generated Go code
internal/web/static   CSS, JavaScript, fonts and icons, embedded into the binary
internal/web/jstest   tests for the client-side fuzzy matcher
tools/screenshots     demo data and a Playwright script for the README screenshots
docs/screenshots      the generated screenshots
```

The binary is self-contained: templates are compiled Go, and static files and
SQL migrations are embedded with `go:embed`. The only runtime state is the
SQLite database file.

A request flows like this:

```mermaid
flowchart LR
    B[Browser] -->|HTML form or htmx request| M[Middleware]
    M --> H[Handler in internal/web]
    H -->|scoped by user and household| S[internal/store]
    S --> DB[(SQLite)]
    H --> V[templ component in internal/web/views]
    V -->|full page or HTML fragment| B
```

The middleware chain, outermost first: request logging (`slog`), panic
recovery, security headers, request body limit, cross-origin (CSRF)
protection, then routing with Go's `http.ServeMux` patterns.

Handlers come in two shapes: `handle` for public routes and `authed` for
routes that need a signed in user. Both return errors, which are mapped to
responses in one place (`handleError`): `store.ErrNotFound` becomes 404,
`ErrInvalid` 400, `ErrConflict` 409, `ErrForbidden` 403, and anything else is
logged and becomes 500.

### Design choices

- **Server-rendered HTML.** Every page works as plain HTML forms with redirects
  (POST, redirect, GET). htmx boosts links and forms to avoid full reloads and
  swaps the item list in place; Alpine.js adds small client-side behaviour.
- **SQLite with a pure Go driver** (`modernc.org/sqlite`), so the binary
  cross-compiles for the Raspberry Pi without cgo. WAL mode and
  `BEGIN IMMEDIATE` transactions keep concurrent writers simple.
- **Polling instead of realtime.** Two people sharing a list do not need
  WebSockets; a 10 second poll is simple and robust behind Tailscale.
- **Few dependencies.** See [Conventions](#conventions).

## Data model

```mermaid
erDiagram
    users ||--o{ household_members : "belongs to"
    households ||--o{ household_members : has
    households ||--o{ invitations : has
    users ||--o{ invitations : receives
    households ||--o{ lists : owns
    lists ||--o{ staples : has
    lists ||--o{ trips : has
    trips ||--o{ items : contains
    users ||--o{ items : "added by"
    users ||--o{ sessions : has
```

- **households:** the tenants. `archived_at` marks a soft delete.
- **household_members:** who belongs to which household, with the role
  `owner` or `member`.
- **invitations:** pending invitations; accepting turns one into a membership.
- **lists:** a shopping list, e.g. one per store.
- **trips:** one round of shopping. A list always has exactly one open trip,
  `planned` while the list is written and `active` while shopping, enforced by
  a partial unique index. Stopping a trip marks it `finished` and opens the
  next one. `cost` is in öre and optional.
- **items:** something to buy on a trip; checked items record when.
- **sessions:** SHA-256 hashes of session tokens, never the tokens themselves.

Times are stored as Unix seconds and shown in `SHOPPR_TIMEZONE`.

### Migrations

Migrations are numbered SQL files in `internal/store/migrations`, embedded into
the binary and applied on start-up. `PRAGMA user_version` records how far a
database has come. Each migration runs in a transaction with foreign key
enforcement turned off, so that tables can be rebuilt the way SQLite
recommends, and `PRAGMA foreign_key_check` must pass before it commits.

To change the schema, add the next numbered file. Never edit a migration that
has been released. `TestMigrateSingleHouseholdDatabase` shows how to test a
migration against a database in the old shape.

## Multi-tenancy and permissions

Households are the tenants. The rule is simple: **users only ever see
households they are members of**, and everything else is reached through a
household.

- Every list route starts with `store.ListForUser`, which finds the list and
  checks that the signed in user is a member of its active household. Every
  later query is also scoped to that household (`WHERE ... household_id = ?`),
  so an item, staple or trip from another household is never found even if
  its id is guessed.
- Household routes start with `store.Household`, which only finds active
  households the user is a member of.
- Anything the user may not see is reported as **not found** (404), so other
  households cannot even be detected.
- The one deliberate exception is the invite picker, which lists every user
  who has signed in, so that members can invite them.

| Action | Owner | Member |
|---|:-:|:-:|
| See the household, its lists and members | ✓ | ✓ |
| Use, create, rename and delete lists | ✓ | ✓ |
| Rename the household | ✓ | ✓ |
| Invite users and revoke invitations | ✓ | ✓ |
| Remove other members | ✓ | |
| Archive and restore the household | ✓ | |
| Leave the household | | ✓ |

Archiving hides a household and its lists from all members; nothing is
deleted. The owner finds archived households at the bottom of the start page
and can restore them.

## Authentication

- **Sign in with Google** using the authorization code flow with PKCE and a
  `state` value kept in a short-lived cookie. The app reads the account from
  Google's userinfo endpoint with the access token it just received, requires
  a verified email and checks it against `SHOPPR_ALLOWED_EMAILS`.
- **Sessions** are random 128-bit tokens in an `HttpOnly`, `SameSite=Lax`
  cookie (also `Secure` when the base URL is HTTPS), valid for 90 days. Only a
  SHA-256 hash is stored, so a leaked database does not leak sessions. Logging
  out deletes the session.
- **Development sign in** (`SHOPPR_DEV_USER`) logs in as a fixed user without
  Google. It is refused at start-up unless the base URL is `localhost` or a
  loopback address.

## Security

The code was reviewed for access control, injection and web security. What
protects what:

| Threat | Protection |
|---|---|
| Seeing or changing another household's data | Every query is reached through the user's memberships and scoped by household; tests try every route as a non-member |
| SQL injection | All queries use placeholders; no SQL is built from input |
| Cross-site scripting | templ escapes all output, including attributes and the JSON data attribute; no `x-html` or raw HTML; a strict Content-Security-Policy allows only the app's own scripts |
| Script injection through htmx | htmx is configured with `allowEval: false`, `allowScriptTags: false` and `selfRequestsOnly: true` |
| Cross-site request forgery | Go's `http.CrossOriginProtection` rejects cross-origin state-changing requests; session cookies are `SameSite=Lax`; no GET request changes state except the OAuth callback, which is bound to the `state` cookie |
| Login CSRF and code interception | OAuth `state` checked in constant time, PKCE |
| Session theft | Random tokens, only hashes stored, `HttpOnly`, `Secure` on HTTPS, HSTS on HTTPS |
| Clickjacking | `frame-ancestors 'none'` and `X-Frame-Options: DENY` |
| Private pages in caches | `Cache-Control: private, no-cache`; the service worker only caches static assets |
| Oversized requests | Bodies are capped at 64 KB; names and amounts are length and range checked |
| Open redirects | All redirects go to paths the server builds itself |
| Development login left on | Refused unless the base URL is localhost |

Alpine.js evaluates its attribute expressions with `new Function`, so the
policy allows `'unsafe-eval'` for scripts. User data never ends up in Alpine
or htmx attributes. Inline styles are allowed because the charts size their
bars with `style` attributes.

## Frontend

- **templ** components in `internal/web/views`. Pages that belong to a list
  share `listShell` (title and tabs). Handlers render either a full page or an
  HTML fragment for htmx: adding or checking an item returns the `Items`
  fragment plus an out-of-band `Undo` toast.
- **htmx 2** boosts navigation and swaps `#items`. The item list polls itself
  every 10 seconds; when the trip has started, stopped or been replaced since
  the page was rendered, the server answers the poll with `HX-Refresh`.
- **Alpine.js 3** for the item picker, the elapsed time while shopping, the
  cost panel and the undo toast. htmx must not "settle" `class` and `style`
  attributes, because Alpine owns them.
- **Fuzzy finding** (`static/fuzzy.js`, no dependencies) scores matches with a
  small dynamic programme: every query letter must appear in order, word starts
  and consecutive letters score higher, case and diacritics are ignored, and
  ties go to the most used item.
- **Styling** is plain CSS with design tokens and a dark mode, Inter as the
  font (bundled, SIL Open Font License) and inline SVG icons.
- **PWA:** `/manifest.webmanifest` and `/sw.js`, which pre-caches the static
  assets under a version derived from their contents. Static URLs carry the
  same version (`?v=`) and are cached for a year.

htmx, Alpine.js and Inter are vendored into `internal/web/static`, so nothing
is loaded from a CDN.

## Development

Requires Go 1.26 or later.

```sh
SHOPPR_DEV_USER=you@example.com go run ./cmd/shoppr
```

Open <http://localhost:8080>, sign in as the development user and create a
household.

### Tests

```sh
go test ./...
node --test "internal/web/jstest/*.test.mjs"   # fuzzy matcher, no npm packages needed
```

- `internal/store` tests run against real SQLite databases in temporary
  directories, with a controllable clock.
- `internal/web` tests run the whole HTTP stack with `httptest`, sign in
  several users at once and include a fake Google for the OAuth flow.
- Assertions use [`github.com/matryer/is`](https://github.com/matryer/is).

### Screenshots

```sh
tools/screenshots/run.sh
```

Builds the app, fills a temporary database with demo data
(`tools/screenshots/seed`), starts the server and captures the screens with
Playwright (`tools/screenshots/capture.cjs`) into `docs/screenshots`. It needs
Node with Playwright and Chromium installed.

### Templates

After changing a `.templ` file, regenerate the Go code:

```sh
go generate ./...
go tool templ fmt internal/web/views
```

The generated `*_templ.go` files are committed so that `go build` works
without the templ CLI. The CLI itself is pinned as a Go tool in `go.mod`.

## Configuration

All configuration is read from environment variables.

| Variable | Default | Description |
|---|---|---|
| `SHOPPR_ADDR` | `127.0.0.1:8080` | Address to listen on. |
| `SHOPPR_DB` | `shoppr.db` | Path to the SQLite database. Created and migrated on start. |
| `SHOPPR_BASE_URL` | `http://localhost:8080` | Public URL. Used for the OAuth redirect, secure cookies, HSTS and the trusted origin. |
| `SHOPPR_GOOGLE_CLIENT_ID` | | OAuth client id. Enables sign in with Google. |
| `SHOPPR_GOOGLE_CLIENT_SECRET` | | OAuth client secret. |
| `SHOPPR_ALLOWED_EMAILS` | | Comma-separated Google accounts allowed to sign in. Required with Google. |
| `SHOPPR_DEV_USER` | | Enables a sign-in button for this email. Only allowed with a localhost base URL. |
| `SHOPPR_TIMEZONE` | `Europe/Stockholm` | Time zone used when showing times. |
| `SHOPPR_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Polling requests log at `debug`. |
| `SHOPPR_LOG_FORMAT` | `text` | `text` or `json`. |

### Sign in with Google

1. In Google Cloud Console, create an OAuth client of type *Web application*.
2. Add `https://<your-host>/auth/google/callback` as an authorized redirect URI.
3. Set `SHOPPR_BASE_URL`, `SHOPPR_GOOGLE_CLIENT_ID`,
   `SHOPPR_GOOGLE_CLIENT_SECRET` and `SHOPPR_ALLOWED_EMAILS`.

The redirect happens in the browser, so this works on a host that is only
reachable over Tailscale.

## Deployment

The binary is pure Go, so it cross-compiles directly for the Raspberry Pi:

```sh
GOOS=linux GOARCH=arm64 go build -o shoppr ./cmd/shoppr
```

A PWA needs HTTPS. Keep Shoppr on localhost and let Tailscale terminate TLS
with its certificate for the MagicDNS name:

```sh
tailscale serve --bg 8080
```

Then set `SHOPPR_BASE_URL=https://<machine>.<tailnet>.ts.net`. Back up the
database file (and its `-wal` file) or use `sqlite3 shoppr.db ".backup ..."`.

Whether to run the binary with systemd or in Docker is still open.

## Conventions

- **Modern Go:** `log/slog` for logging, `http.ServeMux` patterns for routing,
  `http.CrossOriginProtection`, generics and iterators where they help.
- **Errors** are wrapped with context and mapped to HTTP responses in one
  place. The store returns the sentinel errors `ErrNotFound`, `ErrInvalid`,
  `ErrConflict` and `ErrForbidden`.
- **English** for all code, comments and docs; Swedish only for text shown in
  the interface.
- **Dependencies only where they earn their place:**

  | Dependency | Why |
  |---|---|
  | `modernc.org/sqlite` | SQLite without cgo |
  | `golang.org/x/oauth2` | Google sign in |
  | `github.com/a-h/templ` | Type-checked HTML templates |
  | `github.com/matryer/is` | Test assertions |

  The templ CLI is a tool dependency only and is not linked into the binary.
