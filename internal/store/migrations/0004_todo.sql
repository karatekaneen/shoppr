-- To-do lists: tasks with planned dates, deadlines, assignees and repeat
-- rules, and a log of who completed what.
--
-- Planned dates and deadlines are calendar dates (YYYY-MM-DD) with an
-- optional time of day in minutes after midnight, interpreted in the
-- configured time zone. Instants (created_at, done_at) are Unix seconds.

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
    planned_date    TEXT,
    planned_time    INTEGER CHECK (planned_time BETWEEN 0 AND 1439),
    deadline_date   TEXT,
    deadline_time   INTEGER CHECK (deadline_time BETWEEN 0 AND 1439),
    repeat_unit     TEXT    CHECK (repeat_unit IN ('day', 'week', 'month')),
    repeat_every    INTEGER,
    repeat_weekdays INTEGER NOT NULL DEFAULT 0,
    repeat_monthday INTEGER NOT NULL DEFAULT 0,
    repeat_from     TEXT    CHECK (repeat_from IN ('schedule', 'completion')),
    -- The first date of a fixed schedule.
    repeat_anchor   TEXT,
    -- The open occurrence as the rule generated it, before any move.
    scheduled_date  TEXT,
    -- Days from scheduled_date to the deadline, when both dates are set.
    deadline_offset INTEGER,
    -- Counts completions; the key that makes completing idempotent.
    occurrence      INTEGER NOT NULL DEFAULT 0,
    -- The household's shared manual order.
    position        INTEGER NOT NULL,
    -- When a one-off task was completed.
    done_at         INTEGER,
    created_by      INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at      INTEGER NOT NULL,
    CHECK (planned_time IS NULL OR planned_date IS NOT NULL),
    CHECK (deadline_time IS NULL OR deadline_date IS NOT NULL),
    CHECK ((repeat_unit IS NULL) = (repeat_every IS NULL)),
    CHECK ((repeat_unit IS NULL) = (repeat_from IS NULL))
);

CREATE INDEX tasks_list ON tasks (todo_list_id, position);
CREATE INDEX tasks_assignee ON tasks (assignee_id) WHERE assignee_id IS NOT NULL;

CREATE TABLE task_completions (
    id                 INTEGER PRIMARY KEY,
    task_id            INTEGER NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    occurrence         INTEGER NOT NULL,
    done_by            INTEGER REFERENCES users (id) ON DELETE SET NULL,
    done_at            INTEGER NOT NULL,
    -- The open occurrence before it was completed, so that it can be undone.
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

CREATE INDEX todo_list_prefs_list ON todo_list_prefs (todo_list_id);
