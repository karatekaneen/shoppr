# Shoppr

A small shared shopping list for a household. Server-rendered HTML with
[templ](https://templ.guide), [htmx](https://htmx.org) and
[Alpine.js](https://alpinejs.dev), a Go backend and SQLite. Installable as a PWA.

## Features

- Several lists, each with its own staples and history.
- Staples (things that should always be at home) are shown as a quick
  checklist while writing the list; tap the ones that are running low.
- Items have a name, an optional quantity and remember who added them.
- Fuzzy finding of previously added items, done in the browser: the list page
  embeds all known item names as JSON, so typing `hmj` suggests *Havremjölk*.
  Matching ignores case and diacritics, prefers word starts and consecutive
  letters, and breaks ties by how often an item is used. Pick a suggestion
  with the arrow keys and Enter, or by tapping it.
- **Starta handling / Avsluta** starts and stops a shopping trip. Items not
  checked off are moved to the next trip when a trip is stopped.
- What a trip cost can optionally be entered when stopping it, and added or
  changed afterwards from the trip's page in the history.
- Checked items are struck through and stay on the list, with an undo button.
- The screen is kept on during an active trip (Screen Wake Lock API).
- The list is polled every 10 seconds so both people see each other's changes.
- History of previous trips grouped by month, with what each cost.
- A statistics page: trips, money spent and time in the store, spending per
  week, which weekdays you shop on, the most bought items, records such as the
  fastest trip, and suggestions for new staples (items bought on at least half
  of the last 10 trips).
- Households: a user can belong to several households, each with its own
  lists. Anyone can create a household and becomes its owner. Members can
  rename it, create lists and invite any user who has signed in at least once;
  the invited user accepts or declines on the start page. Only the owner can
  remove members or archive the household (a soft delete that hides it and its
  lists from everyone until the owner restores it). Members can leave.
  Users only ever see households they are members of; every list is looked up
  through the signed in user's memberships.

The user interface is in Swedish; the source code is in English.

## Running locally

Requires Go 1.26 or later.

```sh
SHOPPR_DEV_USER=you@example.com go run ./cmd/shoppr
```

Open <http://localhost:8080> and sign in with the development user, then
create a household. No Google credentials are needed in development.

Databases from before households existed are migrated automatically: everyone
becomes a member of the existing household and the first user its owner.

Run the tests with:

```sh
go test ./...
node --test "internal/web/jstest/*.test.mjs"   # fuzzy matcher, no npm packages needed
```

## Templates

The user interface is written as [templ](https://templ.guide) components in
`internal/web/views/*.templ`. The generated `*_templ.go` files are committed,
so a plain `go build` works without the templ CLI. After changing a `.templ`
file, regenerate them with:

```sh
go generate ./...
```

The templ CLI is pinned as a Go tool in `go.mod` (`go tool templ`), so no
separate installation is needed. `go tool templ fmt internal/web/views`
formats the components.

## Configuration

All configuration is read from environment variables.

| Variable                      | Default                 | Description                                                         |
|-------------------------------|-------------------------|---------------------------------------------------------------------|
| `SHOPPR_ADDR`                 | `127.0.0.1:8080`        | Address to listen on.                                               |
| `SHOPPR_DB`                   | `shoppr.db`             | Path to the SQLite database. Created and migrated on start.         |
| `SHOPPR_BASE_URL`             | `http://localhost:8080` | Public URL. Used for the OAuth redirect and secure cookies.         |
| `SHOPPR_GOOGLE_CLIENT_ID`     |                         | OAuth client id. Enables sign in with Google.                       |
| `SHOPPR_GOOGLE_CLIENT_SECRET` |                         | OAuth client secret.                                                |
| `SHOPPR_ALLOWED_EMAILS`       |                         | Comma-separated Google accounts allowed to sign in.                 |
| `SHOPPR_DEV_USER`             |                         | Enables a sign-in button for this email. **Development only.**      |
| `SHOPPR_TIMEZONE`             | `Europe/Stockholm`      | Time zone used when showing times.                                  |
| `SHOPPR_LOG_LEVEL`            | `info`                  | `debug`, `info`, `warn` or `error`. Polling requests log at debug.  |
| `SHOPPR_LOG_FORMAT`           | `text`                  | `text` or `json`.                                                   |

Either Google or a development user must be configured.

### Sign in with Google

1. In Google Cloud Console, create an OAuth client of type *Web application*.
2. Add `https://<your-host>/auth/google/callback` as an authorized redirect URI.
3. Set `SHOPPR_BASE_URL`, `SHOPPR_GOOGLE_CLIENT_ID`,
   `SHOPPR_GOOGLE_CLIENT_SECRET` and `SHOPPR_ALLOWED_EMAILS`, and leave
   `SHOPPR_DEV_USER` unset.

The redirect happens in the browser, so this works on a host that is only
reachable over Tailscale.

## Deploying on a Raspberry Pi behind Tailscale

The binary is pure Go (no cgo), so it cross-compiles directly:

```sh
GOOS=linux GOARCH=arm64 go build -o shoppr ./cmd/shoppr
```

A PWA requires HTTPS. The simplest option is to keep Shoppr listening on
localhost and let Tailscale terminate TLS with its certificate for the
MagicDNS name:

```sh
tailscale serve --bg 8080
```

Then set `SHOPPR_BASE_URL=https://<machine>.<tailnet>.ts.net`.

Whether to run the binary with systemd or in Docker is still an open question.

## Layout

```
cmd/shoppr          entry point and configuration
internal/store      SQLite data access, migrations and per-item statistics
internal/insights   trip statistics for the statistics page
internal/money      parsing and formatting of kronor
internal/web        HTTP handlers, authentication and static files
internal/web/views  templ components
```
