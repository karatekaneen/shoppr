# Agent instructions

Guidance for AI agents (and humans) working in this repository. Read
[README.md](README.md) first: it describes the architecture, data model,
permission model and security measures that the rules below protect.

## Commands

| What | Command |
|---|---|
| Run locally | `SHOPPR_DEV_USER=you@example.com go run ./cmd/shoppr` |
| Go tests | `go test ./...` |
| JavaScript tests | `node --test "internal/web/jstest/*.test.mjs"` |
| Vet and format | `go vet ./... && gofmt -l .` |
| Regenerate templates | `go generate ./... && go tool templ fmt internal/web/views` |
| Regenerate screenshots | `tools/screenshots/run.sh` |

Before you consider a change done, all tests pass, `go vet` is clean and
`gofmt -l .` prints nothing.

## Keep the README screenshots current

The README shows screenshots of the current design from `docs/screenshots`.
They must never fall behind the app.

- **Whenever a change affects what the user sees** (any `.templ` file,
  `internal/web/static/app.css`, `app.js`, `fuzzy.js`, `offline.js`, icons or
  fonts, or text
  shown in the interface), run `tools/screenshots/run.sh` and commit the
  updated images in the same change.
- **Look at the images** before committing. Check that nothing overflows,
  overlaps or is cut off, in both the light and the dark screenshot.
- **A new page or a visible new feature** gets a capture step in
  `tools/screenshots/capture.cjs` and a cell in the README's screenshot table.
  If it needs data to look realistic, extend `tools/screenshots/seed/main.go`,
  which only uses the store API.
- The capture script must not leave odd data behind in what it photographs,
  for example a shopping trip that lasted zero minutes. Capture views that
  show history before doing anything that finishes a trip.
- If the script cannot run (no Node or Playwright), say so plainly in your
  summary instead of leaving the screenshots stale without comment.

## Conventions

- **Language:** all code, identifiers, comments, commit messages and
  documentation in English. Text shown in the interface is Swedish.
- **Go:** modern Go (1.26). Log with `log/slog`. Route with `http.ServeMux`
  patterns. Wrap errors with context; the store returns the sentinel errors
  `ErrNotFound`, `ErrInvalid`, `ErrConflict` and `ErrForbidden`, which
  `handleError` maps to HTTP statuses.
- **Tests:** use `github.com/matryer/is` for assertions. Store tests use real
  SQLite databases in `t.TempDir()`; web tests go through the full HTTP stack.
- **Dependencies:** do not add one unless it is clearly needed (database and
  authentication libraries are fine). Prefer the standard library. Explain any
  new dependency in the README's dependency table.
- **Generated code:** commit the `*_templ.go` files together with the
  `.templ` change that produced them.

## Rules that keep the app secure

- **Tenancy.** Every handler for a list starts with `listFromPath`
  (`store.ListForUser`), every handler for a to-do list with `todoFromPath`
  (`store.TodoListForUser`); every handler for a household starts with
  `householdFromPath` (`store.Household`), or calls a store method that checks
  the user itself. Every store query on list data is scoped by household id.
  Never look anything up by id alone.
- **Not found, not forbidden.** Resources in households the user is not a
  member of are reported as `ErrNotFound`, so they cannot be detected.
  `ErrForbidden` is only for members who lack the owner role.
- **New routes** go into `TestEveryRouteIsScopedToMembers`
  (`internal/web/web_test.go`), which checks that a non-member gets 404.
- **SQL:** always placeholders. Never build SQL from input.
- **HTML and JavaScript:** let templ escape output. Never use `templ.Raw`,
  `x-html` or `innerHTML` with data. Never put user data into Alpine (`x-*`,
  `@`, `:`) or htmx (`hx-*`) expressions; pass data through `data-` attributes
  instead. Keep the Content-Security-Policy strict: no inline scripts and no
  CDNs; vendor assets into `internal/web/static`.
- **htmx** is configured not to run scripts from responses and drops `<script>`
  elements from swapped content, and it must not settle `class` or `style`
  attributes, which Alpine owns.
- **State changes** only on POST, so that the cross-origin protection applies.
- **Live updates.** Every handler that changes a list calls
  `s.events.publish(listID)` (item changes do it through `renderItems`).
  Events never carry data: the browser refetches through the normal routes.
- **Offline replay.** Requests that the browser may queue offline must be
  idempotent and match the allow-list in `static/offline.js` (today
  `/check` and `/uncheck` on items, and `/done/{n}` and `/undone/{n}` on
  tasks, keyed by the occurrence they complete).

## Data

- **Migrations** are numbered SQL files in `internal/store/migrations`. Add a
  new file for every schema change and never edit one that has been released.
  Test migrations that move data against a database in the old shape, like
  `TestMigrateSingleHouseholdDatabase`.
- **Money** is stored in öre (`int64`) and parsed and formatted with
  `internal/money`.
- **Times** are stored as Unix seconds and shown in the configured time zone.
  The exception is the planned date and deadline of a task: calendar dates
  (`YYYY-MM-DD`) plus optional minutes after midnight, handled by
  `internal/recur`.
