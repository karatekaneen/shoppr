# Spec: to-do lists and migrations on start-up

Status: **implemented**.

Households get to-do lists next to their shopping lists. A task can have a
planned date and a deadline, an assignee, and a repeat rule. The decisions
below were made with the product owner, including the answers to the
questions that were open in the draft (marked **Decided**).

## Scope

In scope:

- Several named to-do lists per household, shown on the start page in their
  own section, next to the shopping lists.
- A task has a title and an optional note.
- A task has an optional planned date and an optional deadline. Each of the
  two dates can also have a time of day.
- A task has at most one assignee, who must be a member of the household. A
  task can also have no assignee. When a member is removed from the
  household, or leaves it, their tasks lose their assignee.
- Each user chooses how a list is sorted: by date or manually. The manual
  order is shared by the whole household.
- A "Mina" filter in the list view.
- A start page section with the signed in user's overdue tasks and today's
  tasks across all households, with a count badge.
- Repeating tasks:
  - every N days, weeks or months
  - on chosen weekdays
  - on a day of the month, or on the last day of the month
- Each repeating task counts the next time either from its schedule or from
  when it was done.
- A repeating task has exactly one open occurrence at a time. Completing it
  jumps to the next date that lies in the future. The deadline keeps the same
  distance to the planned date.
- The open occurrence can be moved without changing the rule.
- A log of who completed what and when, shown on the task.
- Completed one-off tasks stay in a collapsed "Klart" section for 7 days and
  can be undone there.
- Every member may do everything, as with shopping lists.
- Live sync with server-sent events, the same mechanism as shopping lists.
- Completing a task works offline.
- Migrations are made safe for automatic rollouts. See
  [Migrations on start-up](#migrations-on-start-up).
- Everything ships in one change.

Out of scope:

- Notifications and Web Push.
- Rotating assignees.
- Subtasks, priorities and labels.
- Statistics.
- Links to shopping lists.
- Several assignees on one task.

## Checklists

Added after the first version. Some lists are used again and again, e.g.
"Packlista bebis", where the same things are packed every time.

- A to-do list can be made a **checklist** in its settings (migration
  `0005_checklists.sql` adds `todo_lists.checklist`).
- On a checklist, completed one-off tasks stay under "Klart" without the
  7-day limit, shown open rather than collapsed.
- "Avbocka alla" (`POST /todos/{todo}/reset`, after a confirmation) unchecks
  every completed one-off task of the list. Repeating tasks are not touched.
- The completion log is kept, and each task's occurrence counter stays where
  it is, so a completion or an undo queued offline before the reset does
  nothing afterwards.

## Handla på

Added after the first version. From a shopping list that is being written,
*Uppgift* opens a menu of the household's to-do lists. Choosing one adds a
task "Handla på <list>" to it (`POST /lists/{list}/todos/{todo}`, migration
`0006_current_household.sql` adds `tasks.shopping_list_id`). The task shows
the shopping list in its row and links to it from its page. While the to-do
list already has an open task for that shopping list, the same task is
returned instead of a new one. Both lists must be in the same household.

## Dates and times

Planned dates and deadlines are **calendar dates**, not instants. "Clean the
bathroom on Saturday" means Saturday wherever the server's clock is. They are
stored as `TEXT` in `YYYY-MM-DD` format. The optional time is stored as
minutes after midnight (`INTEGER`, 0 to 1439), interpreted in
`SHOPPR_TIMEZONE`.

This departs from the convention that times are stored as Unix seconds. The
convention still holds for instants: when something was created or
completed. Storing a calendar date as an instant would shift it when daylight
saving time or the time zone changes, and it would make the date arithmetic
in repeat rules harder.

A new pure package, `internal/recur`, holds the following, all covered by
table tests:

- a `Date` type for civil dates, with parsing, formatting, adding days and
  months, and the weekday
- the repeat rule and the function that computes the next occurrence
- the classification of a task as overdue, today, upcoming or undated, given
  "now" in the configured zone

The store takes "today" from the caller (the web layer computes it from
`Config.Location`), so the store itself stays independent of time zones.

### Grouping when sorted by date

| Group | Rule |
|---|---|
| **Försenat** | The deadline has passed, or the planned date has passed and there is no deadline. |
| **Idag** | The planned date is today, or the deadline is today. Also a planned date that has passed while the deadline still lies ahead. |
| **Kommande** | Everything else that has a date. |
| **Utan datum** | No dates. |

Within a group, tasks are sorted by the earlier of the planned date and the
deadline (date, then time), then by title.

A date without a time has passed when that day has ended. A date with a time
has passed when that time has passed.

**Decided:** a task whose planned date has passed but whose deadline lies
ahead is placed under "Idag".

## Repeat rules

A rule has the following fields:

- `unit`: `day`, `week` or `month`
- `every`: N, from 1 to 99
- `weekdays`: a bitmask, only for weekly rules. Empty means the weekday of
  the anchor.
- `monthday`: 1 to 31, or -1 for the last day of the month. Only for monthly
  rules. Empty means the day of the anchor. Days beyond the end of a month
  are moved back to its last day.
- `from`: `schedule` or `completion`

A repeating task must have at least one date. The rule moves the planned
date. If the task only has a deadline, the rule moves the deadline instead.

### `from = schedule` (a fixed schedule, like "the bins every Tuesday")

The occurrences are the dates that the rule generates from the anchor
(`repeat_anchor`, the first date of the series):

- **Days:** anchor + k·N days.
- **Weeks:** dates in weeks where (week − anchor week) mod N = 0, on the
  chosen weekdays. Weeks start on Monday.
- **Months:** dates in months where (month − anchor month) mod N = 0, on
  `monthday`.

When the task is completed, the next occurrence is the first generated date
after both the open occurrence's scheduled date and today. This keeps
"exactly one open occurrence, jump into the future".

### `from = completion` ("change the filter 3 months after last time")

The next occurrence is the completion date + N units. The weekday and month
day choices are not offered for this mode.

**Decided:** counting from completion allows only plain intervals, because
"every 2 weeks on Monday and Thursday, counted from when it was done" has no
obvious meaning.

### Moving the open occurrence

Each task keeps two dates for its open occurrence:

- `scheduled_date`: the date the rule generated
- `planned_date`: the date that is shown and can be changed

Moving the occurrence only changes `planned_date` (and the deadline, if
wanted). With a fixed schedule, the next occurrence is computed from
`scheduled_date`, so the task returns to the schedule afterwards. Changing
the rule or the start date resets the anchor.

### Deadline offset

When the task moves to the next occurrence, the deadline keeps the distance
in days that it had from `scheduled_date`, and it keeps its own time. The
offset is computed from the original dates, so moving a single occurrence
does not change it for the occurrences that follow.

## Data model (migration `0004_todo.sql`)

```sql
CREATE TABLE todo_lists (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    created_at   INTEGER NOT NULL
);
CREATE INDEX todo_lists_household ON todo_lists (household_id);

CREATE TABLE tasks (
    id              INTEGER PRIMARY KEY,
    todo_list_id    INTEGER NOT NULL REFERENCES todo_lists (id) ON DELETE CASCADE,
    title           TEXT    NOT NULL,
    note            TEXT    NOT NULL DEFAULT '',
    assignee_id     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    planned_date    TEXT,               -- YYYY-MM-DD
    planned_time    INTEGER,            -- minutes after midnight, needs planned_date
    deadline_date   TEXT,
    deadline_time   INTEGER,
    repeat_unit     TEXT CHECK (repeat_unit IN ('day', 'week', 'month')),
    repeat_every    INTEGER,
    repeat_weekdays INTEGER,            -- bit 0 = Monday ... bit 6 = Sunday
    repeat_monthday INTEGER,            -- 1-31, or -1 for the last day
    repeat_from     TEXT CHECK (repeat_from IN ('schedule', 'completion')),
    repeat_anchor   TEXT,
    deadline_offset INTEGER,            -- days from scheduled_date to the deadline
    scheduled_date  TEXT,               -- the open occurrence as the rule generated it
    occurrence      INTEGER NOT NULL DEFAULT 0,
    position        INTEGER NOT NULL,   -- shared manual order
    done_at         INTEGER,            -- one-off tasks: when completed
    created_by      INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at      INTEGER NOT NULL
);
CREATE INDEX tasks_list ON tasks (todo_list_id);
CREATE INDEX tasks_assignee ON tasks (assignee_id) WHERE assignee_id IS NOT NULL;

CREATE TABLE task_completions (
    id                 INTEGER PRIMARY KEY,
    task_id            INTEGER NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    occurrence         INTEGER NOT NULL,
    done_by            INTEGER REFERENCES users (id) ON DELETE SET NULL,
    done_at            INTEGER NOT NULL,
    -- the open occurrence before completion, so that it can be undone
    prev_planned_date  TEXT,
    prev_planned_time  INTEGER,
    prev_deadline_date TEXT,
    prev_deadline_time INTEGER,
    prev_scheduled     TEXT,
    UNIQUE (task_id, occurrence)
);

CREATE TABLE todo_list_prefs (
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    todo_list_id INTEGER NOT NULL REFERENCES todo_lists (id) ON DELETE CASCADE,
    sort         TEXT    NOT NULL CHECK (sort IN ('date', 'manual')),
    PRIMARY KEY (user_id, todo_list_id)
);
```

Notes on the schema:

- Validation lives in the store, as it does today:
  - The time fields need their dates.
  - The repeat fields are either all set or all empty.
  - A title is 1 to 200 characters, and a note at most 2000.
  - The assignee must be a member of the household when the task is saved.
- Tasks are scoped by a join with `todo_lists.household_id`, the same way
  items are scoped through trips and lists today.
- **Removing a member:** an `ON DELETE SET NULL` against `household_members`
  cannot be used, because SQLite would also set `household_id` to null. So
  `RemoveMember` clears `assignee_id` on the household's tasks in the same
  transaction. This is tested.
- `occurrence` counts completions and is the idempotency key for offline
  replay. A one-off task has a single occurrence, 0.

## Completing and undoing

- `POST …/tasks/{task}/done/{n}`
  - If the task's `occurrence` is not `n`, nothing happens and the response
    is success. The occurrence has already been completed, by this phone
    offline or by someone else.
  - Otherwise, a completion is logged with the previous dates.
  - A one-off task gets `done_at`.
  - A repeating task moves to the next occurrence, and `occurrence` becomes
    n+1.
- `POST …/tasks/{task}/undone/{n}`
  - Only acts if the latest completion is occurrence `n` and the task stands
    at n+1 (one-off: `done_at` is set).
  - It then restores the previous dates, deletes the log row and clears
    `done_at`.
  - In every other case, nothing happens.

Both requests are idempotent, so they can be queued offline. In
`static/offline.js`, the allow-list gets
`^/todos/\d+/tasks/\d+/(done|undone)/\d+$`, and the rule that cancels a
request against its opposite learns the new form: `done/n` and `undone/n` on
the same task cancel out.

The service worker also caches `/todos/{id}` pages, network first, the same
way as list pages.

## Routes

All routes are in `TestEveryRouteIsScopedToMembers`. Every todo route starts
with `todoListFromPath` (`store.TodoListForUser`), which checks the
membership in the same way as `ListForUser`. Every query on tasks is scoped
by `todo_list_id` and household.

| Method and path | Purpose |
|---|---|
| `POST /households/{household}/todos` | Create a to-do list |
| `GET /todos/{todo}` | The list page. `?mine=1` filters to the user's own tasks. |
| `GET /todos/{todo}/tasks` | Fragment for htmx refreshes |
| `GET /todos/{todo}/events` | Server-sent events |
| `POST /todos/{todo}/tasks` | Add a task (title only, quick add) |
| `GET /todos/{todo}/tasks/{task}` | Edit page: note, dates, times, assignee, repeat rule, log |
| `POST /todos/{todo}/tasks/{task}` | Save the edit |
| `POST /todos/{todo}/tasks/{task}/done/{n}` | Complete an occurrence |
| `POST /todos/{todo}/tasks/{task}/undone/{n}` | Undo a completion |
| `POST /todos/{todo}/tasks/{task}/reorder` | Manual order: `after` = id of the task it now follows, or empty for first |
| `POST /todos/{todo}/tasks/{task}/delete` | Delete, with undo through the toast (recreated from the form values, as items are) |
| `POST /todos/{todo}/sort` | Save the user's sort choice: `date` or `manual` |
| `GET /todos/{todo}/settings` | Rename or delete the list |
| `POST /todos/{todo}/rename` | Rename the list |
| `POST /todos/{todo}/delete` | Delete the list |

Every change calls `s.events.publish`. The hub is keyed by `int64` list ids
today, and todo list ids would collide with them. It becomes keyed by a
small `topic` struct (kind plus id) instead.

## Views

- **Start page:**
  - A "Att göra" section at the top with the user's overdue and today's
    tasks across all households (assigned to the user). Each task is shown
    with its list and household and can be checked off directly.
  - Under each household, its to-do lists, with the number of open tasks and
    a marker for overdue ones.
  - A form to create a to-do list, next to the one for shopping lists.
- **List page:**
  - A quick-add field.
  - A toggle between "Datum" and "Egen ordning", and a filter "Alla / Mina".
  - When sorted by date, the groups described above.
  - When sorted manually, a flat list with drag handles. The drag uses
    pointer events on the handle only, so it does not clash with the
    hold-to-open-menu gesture.
  - Each row shows:
    - the date or deadline (red when overdue)
    - a repeat icon
    - the assignee's initials
  - Swipe right completes a task, and swipe left deletes it with undo, as on
    shopping lists. The "Klart" section is collapsed by default.
- **Edit page:**
  - Title, note, and the planned date and deadline, each with an optional
    time.
  - Assignee: "Ingen" or a household member.
  - Repeat: "Upprepas inte", or a rule built from "Var [N] [dag/vecka/månad]",
    weekday chips or month-day choices, and "Räkna från: schemat / när den
    gjordes".
  - Below the form, the log: "Gjord av Anna 3 dec 18:12".
- Date and time inputs use native `<input type="date">` and
  `<input type="time">`.

## Migrations on start-up

**Migrations already run on start-up:** `store.Open` applies every pending
migration before the server starts listening. So when Flux rolls out a new
image, the new pod migrates the database itself. Nothing has to be run by
hand.

What is missing for unattended rollouts:

1. **Logging.** Each applied migration is logged today without a trace. It
   should log `migrating database` with `from` and `to`, and then each file.
2. **Backup before migrating.** When migrations are pending and the database
   is not empty, it is first copied with `VACUUM INTO
   '<db>.pre-v<N>.bak'` (consistent even in WAL mode). Only the last 3 copies
   are kept. `SHOPPR_BACKUP_BEFORE_MIGRATE=false` turns this off. Without a
   backup, an image rollback through Flux has nothing to go back to.
3. **A newer schema than the binary knows.** If `user_version` is higher
   than the number of embedded migrations (an older image started against a
   migrated database), the app refuses to start with a clear error that
   names the backup file. Today it would quietly run against a schema it
   does not know.
4. **Documentation** in the README's Deployment section:
   - SQLite allows one writer process, so the Kubernetes Deployment must use
     `strategy: Recreate` (or a StatefulSet with one replica). This keeps two
     pods from running against the same database file during a rollout.
   - How to roll back: restore the backup, then pin the old image.

Tests:

- The backup is written only when a migration is pending.
- Rotation keeps only the last 3 copies.
- Start-up is refused for a schema that is too new.
- Migration 0004 runs against a database in the 0003 shape with data.

**Decided:** the app refuses to start against a schema that is too new, even
though a refused start makes an image rollback crash-loop until the backup is
restored, because a later migration may not be additive.

## Tests

- `internal/recur`: table tests for every rule type, including:
  - month ends (the 31st and February, leap years)
  - "last day of the month"
  - every other week across a year boundary
  - daylight saving time days
  - jumping over missed occurrences
  - completion-based rules
- Store tests:
  - creating, editing, completing and undoing tasks
  - idempotent `done` and `undone`
  - the deadline offset
  - moving an occurrence
  - a removed member losing their tasks
  - tenancy: another household's ids are never found
- Web tests:
  - every new route in `TestEveryRouteIsScopedToMembers`
  - non-members get 404
  - events are published on changes
- JavaScript: the offline queue with the new paths, including cancelling.

## Screenshots and README

- New capture steps for:
  - the start page with "Att göra"
  - a to-do list sorted by date
  - the edit page with a repeat rule
- The seed gets to-do lists with realistic tasks: overdue, today, repeating,
  and assigned to different members. The cells are added to the README's
  table.
- The README's Features, Data model (including the date convention), Routes,
  and Offline sections are updated.
