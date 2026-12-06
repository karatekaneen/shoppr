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
    <th>Store order and running low</th>
    <th>Fuzzy finding</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/01-home.png" alt="Start page with an invitation and the household's lists"></td>
    <td width="33%"><img src="docs/screenshots/02-list.png" alt="A planned trip sorted in store order, with staples that are running low"></td>
    <td width="33%"><img src="docs/screenshots/03-fuzzy-search.png" alt="Fuzzy finding of previous items"></td>
  </tr>
  <tr>
    <th>Moving an item</th>
    <th>Shopping, with undo</th>
    <th>Offline in the store</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/04-move-item.png" alt="The item menu with lists to move the item to"></td>
    <td width="33%"><img src="docs/screenshots/05-shopping.png" alt="An active trip with checked items and the undo toast"></td>
    <td width="33%"><img src="docs/screenshots/06-offline.png" alt="A check-off waiting to be sent while offline"></td>
  </tr>
  <tr>
    <th>Finishing with a cost</th>
    <th>History</th>
    <th>A finished trip</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/07-finish-with-cost.png" alt="Finishing a trip and entering what it cost"></td>
    <td width="33%"><img src="docs/screenshots/08-history.png" alt="History grouped by month with costs"></td>
    <td width="33%"><img src="docs/screenshots/09-trip.png" alt="A finished trip with its cost and items"></td>
  </tr>
  <tr>
    <th>Statistics</th>
    <th>Rhythm and favourites</th>
    <th>Household and invitations</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/10-statistics.png" alt="Key figures and spending per week"></td>
    <td width="33%"><img src="docs/screenshots/11-statistics-charts.png" alt="Weekday chart, most bought items and records"></td>
    <td width="33%"><img src="docs/screenshots/12-household.png" alt="Household page with members and invitations"></td>
  </tr>
  <tr>
    <th>Dark mode</th>
    <th>Swipe to check off</th>
    <th>To-do list</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/13-dark-mode.png" alt="The list in dark mode"></td>
    <td width="33%"><img src="docs/screenshots/14-swipe.png" alt="An item swiped to the right, about to be checked off"></td>
    <td width="33%"><img src="docs/screenshots/15-todo.png" alt="A to-do list grouped into overdue, today and upcoming"></td>
  </tr>
  <tr>
    <th>Editing a task</th>
    <th>Manual order</th>
    <th>Checklist</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/16-task.png" alt="A task with a planned date, a deadline, an assignee and a weekly repeat rule"></td>
    <td width="33%"><img src="docs/screenshots/17-todo-manual.png" alt="A to-do list in the household's own order, with drag handles"></td>
    <td width="33%"><img src="docs/screenshots/18-checklist.png" alt="A packing list where packed things stay under Klart until Avbocka alla"></td>
  </tr>
  <tr>
    <th>To-do list settings</th>
    <th>Switching household</th>
    <th>Handla på, from a shopping list</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/19-todo-settings.png" alt="Settings of a to-do list: name, checklist and delete"></td>
    <td width="33%"><img src="docs/screenshots/20-account-menu.png" alt="The account menu opened from the avatar, with the user's households"></td>
    <td width="33%"><img src="docs/screenshots/21-shopping-task.png" alt="The menu that adds Handla på ICA Kvantum to a to-do list"></td>
  </tr>
  <tr>
    <th>Households</th>
    <th>Quick choices on a task</th>
    <th>A new task with every setting</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/22-households.png" alt="The households page with invitations, the user's households and a form for a new one"></td>
    <td width="33%"><img src="docs/screenshots/23-task-quick-choices.png" alt="A task's menu with quick dates and assignees"></td>
    <td width="33%"><img src="docs/screenshots/24-new-task.png" alt="The full form for a new task, opened by holding the add button"></td>
  </tr>
  <tr>
    <th>Quick search</th>
    <th>The week</th>
    <th>Notifications</th>
  </tr>
  <tr>
    <td width="33%"><img src="docs/screenshots/25-search.png" alt="Search results for pa across lists, items, staples and tasks, with the matched letters marked"></td>
    <td width="33%"><img src="docs/screenshots/26-week.png" alt="The household's tasks on the coming seven days, overdue first"></td>
    <td width="33%"><img src="docs/screenshots/27-notifications.png" alt="The notifications page: this device, the daily summary time and deadline reminders"></td>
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
  lists. The start page shows one household at a time; the avatar opens a
  menu that switches between them, leads to the members and to the
  households page, where new households are created and archived ones
  restored. Members invite other users, who accept or decline. The owner can
  archive (soft delete) and restore a household.
- **Lists and staples.** Each list has staples, things that should always be
  at home, shown as quick picks while writing the list. They are never added
  automatically.
- **Snart slut?** Staples that have usually run out by now (more time has
  passed since they were last bought than they normally last) are offered
  first.
- **Store order.** The list sorts itself in the order you usually pick things
  up in the store, learned from the order items were checked off on earlier
  trips. New items go last.
- **Move items** between the lists of a household, e.g. from ICA to Lidl, from
  each item's menu. An item with the same name on the target list is merged.
- **Fuzzy finding** of previously added items, done in the browser: `hmj`
  finds *Havremjölk*.
- **Shopping trips.** *Starta handling* starts a trip and keeps the screen on.
  Checked items glide to *I korgen* with an undo button, and a bar shows how
  much of the list is in the basket. *Avsluta* finishes the
  trip, optionally with what it cost, and carries unchecked items over to the
  next trip.
- **Made for the phone.** Swipe an item right to check it off (or back), left
  to delete it (with undo), and press and hold to open its menu. Taps answer
  at once, before the server does, with a light vibration where the phone
  supports it. On a computer, `/` jumps to the add field, or opens the search
  on pages without one, and `Ctrl K` (`⌘ K`) opens the search.
- **Calm motion.** Items glide to their new place when the list changes,
  pages fade softly into each other, menus and toasts ease in and charts draw
  themselves. Everything is short, and turned off when the system asks for
  reduced motion.
- **Live sync** with server-sent events: a change on one phone shows up on the
  other at once, including a trip starting or stopping. A 30 second poll is
  the fallback.
- **Offline in the store.** Check-offs and completed tasks made without
  coverage are kept on the phone and sent when the connection is back; list
  and to-do list pages are cached so they can be opened offline.
- **History** per month with costs, editable afterwards.
- **Statistics:** spending per week, which weekdays you shop on, the most
  bought items, records such as the fastest trip, and suggestions for new
  staples (items bought on at least half of the last 10 trips).
- **To-do lists.** Each household has named to-do lists next to its shopping
  lists. A task has a title, an optional note, an optional planned date and
  deadline (each with an optional time), and at most one assignee. Each user
  sorts a list by date (*Försenat*, *Idag*, *Kommande*, *Utan datum*) or in
  the household's shared manual order, and *Mina* shows only their own tasks.
  The start page lists the user's overdue tasks and today's tasks across all
  households, under *Att göra idag*. Completed one-off tasks stay under
  *Klart* for 7 days and can be undone.
- **Checklists.** A to-do list that is used again and again, like a packing
  list, can be made a checklist in its settings. Its completed tasks then stay
  under *Klart* until someone presses *Avbocka alla*, which unchecks them all
  for the next time.
- **Quick choices on tasks.** Pressing and holding a task (or its menu
  button) offers *Idag*, *Imorgon*, *I helgen* and *Nästa vecka*, and the
  household's members to assign it to. A repeating task only moves its open
  occurrence. Pressing and holding the add button (or right-clicking it)
  opens the full form for a new task with the title written so far.
- **Handla på.** From a shopping list that is being written, *Uppgift* adds
  "Handla på ICA" to a to-do list of the household. The task links back to
  the list, and while it is open, asking again does not add another. When a
  trip on that list is finished, its open "Handla på" tasks are completed.
- **Quick search** across the household from the magnifier in the top bar:
  shopping lists, to-do lists, open tasks, items on the lists and staples.
  Matching is fuzzy (`hmj` finds *Havremjölk*) and happens on the server,
  which sends back only the 20 best results as HTML, so the browser never
  downloads the household's data. Matched letters are marked.
- **The week.** *Veckan* on the start page shows the household's open tasks
  on each of the coming seven days, overdue tasks first. A task goes on its
  planned date, or on its deadline when it has none. Later occurrences of
  repeating tasks on a fixed schedule are shown dashed, so the week is
  complete; they cannot be completed ahead of time. *Mina* shows only the
  user's own tasks.
- **Reminders** with Web Push, set up under *Notiser* in the account menu.
  Each browser is turned on separately. A daily summary at a chosen time
  lists today's and overdue tasks, and a reminder goes out an hour before
  each deadline that has a time. Both cover tasks assigned to the user and
  tasks assigned to nobody, in all of the user's households, and each is sent
  once. On iPhone and iPad, notifications only work once Shoppr has been
  added to the home screen.
- **Repeating tasks** every N days, weeks or months, on chosen weekdays, or on
  a day of the month (or its last day), counted either from the schedule or
  from when the task was done. A repeating task has one open occurrence;
  completing it jumps to the next date in the future, and the deadline keeps
  its distance to the planned date. The open occurrence can be moved without
  changing the rule. Each task keeps a log of who did it and when.
- **PWA** with a web manifest and a service worker that caches static assets.

## Architecture

```
cmd/shoppr            entry point: configuration from the environment, logging, HTTP server
internal/store        SQLite data access, migrations, per-item statistics
internal/insights     trip statistics for the statistics page (pure functions)
internal/money        parsing and formatting of kronor; amounts are stored in öre
internal/recur        calendar dates, repeat rules and sorting tasks by date (pure functions)
internal/fuzzy        fuzzy matching for the server-side search, a port of static/fuzzy.js
internal/push         Web Push: VAPID signing and aes128gcm payload encryption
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
- **Server-sent events instead of WebSockets.** Changes only flow from the
  server to the browser, so plain HTTP streaming from the standard library is
  enough. Events carry no data, only "this list changed"; the browser then
  fetches the list through the normal, access-checked route.
- **Offline as a queue, not a sync engine.** Only check-offs and completing
  tasks work offline. They are idempotent requests (`/check`, `/uncheck`, and
  `/done/{n}`, `/undone/{n}` keyed by the task's occurrence counter), so
  replaying them later is safe whatever happened meanwhile: completing an
  occurrence that is already done changes nothing.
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
    households ||--o{ todo_lists : owns
    todo_lists ||--o{ tasks : has
    users ||--o{ tasks : "assigned to"
    tasks ||--o{ task_completions : logs
    users ||--o{ task_completions : "done by"
    users ||--o{ todo_list_prefs : chooses
    todo_lists ||--o{ todo_list_prefs : "sorted by"
    lists ||--o{ tasks : "Handla på"
    users ||--o{ push_subscriptions : "notified on"
    users ||--o{ push_sent : "reminded of"
```

- **users:** everyone who has signed in. `current_household_id` is the
  household the start page shows; when it is gone, the first active one is
  shown instead. `summary_minute` is when the daily summary is sent (NULL
  turns it off) and `deadline_reminders` turns deadline reminders on.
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
- **todo_lists:** a household's to-do list. `checklist` keeps completed tasks
  until the list is reset.
- **tasks:** a task with its open occurrence. `planned_*` and `deadline_*`
  hold the dates, `repeat_*` the rule, `scheduled_date` the date the rule
  gave the open occurrence before any move, `deadline_offset` the days from
  it to the deadline, `occurrence` a counter of completions and `position`
  the household's manual order. `done_at` marks a completed one-off task.
  `shopping_list_id` links a "Handla på" task to its shopping list.
- **task_completions:** the log, one row per completed occurrence
  (`UNIQUE (task_id, occurrence)`), with the dates before completing so that
  it can be undone.
- **todo_list_prefs:** each user's sort order (`date` or `manual`) per list.
- **push_subscriptions:** the browsers that receive a user's notifications:
  the push service endpoint and the browser's keys.
- **push_sent:** reminders already sent, keyed like `summary:2026-12-06` or
  `deadline:<task>:<occurrence>:<date>`, so that each goes out once. Rows
  older than 30 days are deleted.
- **server_keys:** keys the server makes for itself on first start: the
  VAPID key pair that identifies it to push services.

Times are stored as Unix seconds and shown in `SHOPPR_TIMEZONE`. Planned
dates and deadlines of tasks are the exception: they are calendar dates
(`YYYY-MM-DD`) with an optional time in minutes after midnight, interpreted in
`SHOPPR_TIMEZONE`, so that "Saturday" stays Saturday. The date and repeat
arithmetic lives in the pure package `internal/recur`.

### Migrations

Migrations are numbered SQL files in `internal/store/migrations`, embedded into
the binary and applied on start-up. `PRAGMA user_version` records how far a
database has come. Each migration runs in a transaction with foreign key
enforcement turned off, so that tables can be rebuilt the way SQLite
recommends, and `PRAGMA foreign_key_check` must pass before it commits.

Before migrating a database that already has a schema, Shoppr copies it with
`VACUUM INTO '<db>.pre-v<N>.bak'`, where `N` is the version before the
migration, and keeps the newest 3 copies. `SHOPPR_BACKUP_BEFORE_MIGRATE=false`
turns this off. The migration and each applied file are logged. If the
database's version is newer than the binary knows (an older image started
after a newer one migrated), Shoppr refuses to start and names the backup to
restore.

To change the schema, add the next numbered file. Never edit a migration that
has been released. `TestMigrateSingleHouseholdDatabase` shows how to test a
migration against a database in the old shape.

## Multi-tenancy and permissions

Households are the tenants. The rule is simple: **users only ever see
households they are members of**, and everything else is reached through a
household.

- Every list route starts with `store.ListForUser`, and every to-do list route
  with `store.TodoListForUser`, which finds the list and
  checks that the signed in user is a member of its active household. Every
  later query is also scoped to that household (`WHERE ... household_id = ?`),
  so an item, staple, trip or task from another household is never found even if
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
| Use, create, rename and delete to-do lists and tasks | ✓ | ✓ |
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
| Server-side request forgery through push | Push endpoints must be `https` URLs on a known push service (Google, Mozilla, Apple, Microsoft); redirects are not followed; endpoints that answer 404 or 410 are deleted |
| Reading notifications in transit | Payloads are encrypted for the browser (RFC 8291) and carry only a title, a short text and a path in the app |

Alpine.js evaluates its attribute expressions with `new Function`, so the
policy allows `'unsafe-eval'` for scripts. User data never ends up in Alpine
or htmx attributes. Inline styles are allowed because the charts size their
bars with `style` attributes.

## Frontend

- **templ** components in `internal/web/views`. Pages that belong to a list
  share `listShell` (title and tabs). Handlers render either a full page or an
  HTML fragment for htmx: adding or checking an item returns the `Items`
  fragment plus an out-of-band `Toast` (undo after a check-off or a delete, a
  link after a move). Undoing a delete posts the item to the normal add route.
- **htmx 2** boosts navigation and swaps `#items`, which refreshes itself on a
  `refresh` event and every 30 seconds. When the trip has started, stopped or
  been replaced since the page was rendered, the server answers the refresh
  with `HX-Refresh` and the page reloads.
- **Live updates:** each list has an event stream (`/lists/{id}/events`).
  Every change publishes to an in-memory hub (`internal/web/events.go`), which
  sends `change` to the browsers showing the list; `static/app.js` turns that
  into a `refresh` of `#items`. Before each event the server checks that the
  user still has access, and streams end on shutdown.
- **Offline check-offs:** when a check-off cannot reach the server, `app.js`
  toggles the item on the page and queues the request in `localStorage`
  (`static/offline.js`, tested with Node). The queue is sent in order when the
  browser is online again; checking and unchecking the same item offline
  cancels out. The service worker keeps the latest copy of each list page,
  network first, and signing out deletes the copies.
- **To-do lists** share the same patterns: `todoShell`, the `Tasks` fragment
  in `#tasks` with an out-of-band toast (undo after completing, with the next
  date of a repeating task, and after deleting), and an event stream per
  to-do list (`/todos/{id}/events`). The event hub is keyed by kind and id, so
  shopping and to-do list ids never collide. Completing a task from the start
  page sends `HX-Target: my-tasks`, and the server answers with that section
  only. In manual order, rows are dragged by their handle (pointer events)
  and the move posts `after` (the task to go after, or 0 for first); the item
  menu also has *Flytta upp* and *Flytta ner*. The task page shows the repeat
  controls with Alpine, reading its state from `data-` attributes.
- **Store order** (`store.LearnStoreOrder`) compares items pairwise on the
  recent trips where both were bought and ranks each by the share of items it
  usually comes before, which works even for items never bought together.
- **Alpine.js 3** for the item picker, the elapsed time while shopping, the
  cost panel, the item menu and the toasts. htmx must not "settle" `class` and
  `style` attributes, because Alpine owns them. While an item menu is open,
  refreshes of the list are held back so that it does not close.
- **Fuzzy finding** (`static/fuzzy.js`, no dependencies) scores matches with a
  small dynamic programme: every query letter must appear in order, word starts
  and consecutive letters score higher, case and diacritics are ignored, and
  ties go to the most used item.
- **Motion:** htmx swaps run as
  [view transitions](https://developer.mozilla.org/en-US/docs/Web/API/View_Transition_API).
  Items, staples, the tab underline and the trip progress carry a
  `view-transition-name` (`transitionName` in `views/views.go`), so the
  browser animates them to their new places; whole-page swaps get a soft
  fade. Taps pass through a running transition. Checking an item is
  optimistic: `app.js` toggles it on tap and reverts if the request fails.
  Browsers without view transitions simply swap. With reduced motion, there
  are no transitions or animations.
- **Gestures** (`app.js`) use pointer events on items, for touch and pen only:
  a horizontal drag reveals the action and commits past 72 px; vertical drags
  scroll as usual (`touch-action: pan-y`); a 450 ms hold opens the menu. The
  click that ends a gesture is swallowed so the item is not also toggled.
- **Styling** is plain CSS with design tokens and a dark mode, Inter as the
  font (bundled, SIL Open Font License) and inline SVG icons.
- **Search** (`/households/{id}/search`) is an htmx form: typing swaps
  `#search-results` after 150 ms and keeps the query in the URL. The server
  loads the household's names in one `UNION ALL` query
  (`store.SearchEntries`), ranks them with `internal/fuzzy` and renders the
  best 20 with the matched letters in `<mark>`.
- **The week** (`/households/{id}/week`) reuses the task rows. Completing a
  task there sends `HX-Current-URL`, and the server answers with the week
  instead of a to-do list; the week refreshes every 30 seconds.
- **Push notifications:** the `pushToggle` Alpine component on `/notifications`
  subscribes with the server's VAPID key (`data-key`) and posts the
  subscription to `/notifications/subscribe`. The service worker shows each
  push and opens its path in the app when clicked. A goroutine
  (`Server.RunReminders`) checks every minute which summaries and deadline
  reminders are due and sends them with `internal/push`, which uses only the
  standard library (`crypto/ecdh`, `crypto/ecdsa`, `crypto/hkdf`, AES-GCM)
  and is tested against the example in RFC 8291.
- **PWA:** `/manifest.webmanifest` and `/sw.js`, which pre-caches the static
  assets under a version derived from their contents and keeps list pages for
  offline use. Static URLs carry the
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
  several users at once and include a fake Google for the OAuth flow and a
  fake push service, which decrypts what it receives.
- Assertions use [`github.com/matryer/is`](https://github.com/matryer/is).

### Screenshots

```sh
tools/screenshots/run.sh
```

Builds the app, fills a temporary database with demo data
(`tools/screenshots/seed`), starts the server and captures the screens with
Playwright (`tools/screenshots/capture.cjs`) into `docs/screenshots`. It needs
Node with Playwright and the full Chromium (not only the headless shell, which
refuses notifications), and runs it with a Swedish locale so that date and
time fields look as they do for the users.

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
| `SHOPPR_TIMEZONE` | `Europe/Stockholm` | Time zone used when showing times, for the dates of tasks and for when reminders go out. |
| `SHOPPR_PUSH_CONTACT` | the base URL | Contact that push services see in the VAPID token, a `mailto:` or `https:` URL. Apple requires one of these, so set it when the base URL is not `https`. |
| `SHOPPR_BACKUP_BEFORE_MIGRATE` | `true` | Copy the database to `<db>.pre-v<N>.bak` before applying migrations. The newest 3 copies are kept. |
| `SHOPPR_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. List refreshes and event streams log at `debug`. |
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

### Rollouts with Flux

Migrations run when the app starts, so a new image migrates the database
itself; nothing has to be run by hand.

- SQLite allows one writer process. Run a single replica and give the
  Deployment `strategy: Recreate` (or use a StatefulSet), so that the old and
  the new pod never use the database file at the same time.
- Keep `SHOPPR_BACKUP_BEFORE_MIGRATE` on and the backups on the same volume
  as the database.
- **Rolling back** an image that migrated the database: scale to zero,
  restore the backup (`cp shoppr.db.pre-v<N>.bak shoppr.db` and delete the
  `-wal` and `-shm` files), then pin the old image in Git and let Flux roll it
  out. Without the restore, the old image refuses to start because the schema
  is newer than it knows.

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
