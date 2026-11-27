CREATE TABLE households (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL
);

-- Single-tenant for now: every user and list belongs to this household.
INSERT INTO households (id, name) VALUES (1, 'Home');

CREATE TABLE users (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id),
    name         TEXT    NOT NULL,
    email        TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    created_at   INTEGER NOT NULL
);

CREATE TABLE sessions (
    token_hash TEXT    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

CREATE TABLE lists (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id),
    name         TEXT    NOT NULL,
    created_at   INTEGER NOT NULL
);

CREATE INDEX lists_household ON lists (household_id);

CREATE TABLE staples (
    id      INTEGER PRIMARY KEY,
    list_id INTEGER NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
    name    TEXT    NOT NULL
);

CREATE UNIQUE INDEX staples_list_name ON staples (list_id, name COLLATE NOCASE);

CREATE TABLE trips (
    id         INTEGER PRIMARY KEY,
    list_id    INTEGER NOT NULL REFERENCES lists (id) ON DELETE CASCADE,
    status     TEXT    NOT NULL CHECK (status IN ('planned', 'active', 'finished')),
    created_at INTEGER NOT NULL,
    started_at INTEGER,
    ended_at   INTEGER
);

-- A list has exactly one open (planned or active) trip at a time.
CREATE UNIQUE INDEX trips_one_open_per_list ON trips (list_id) WHERE status <> 'finished';
CREATE INDEX trips_list_status ON trips (list_id, status);

CREATE TABLE items (
    id         INTEGER PRIMARY KEY,
    trip_id    INTEGER NOT NULL REFERENCES trips (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    quantity   TEXT    NOT NULL DEFAULT '',
    added_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    checked    INTEGER NOT NULL DEFAULT 0,
    checked_at INTEGER,
    created_at INTEGER NOT NULL
);

CREATE INDEX items_trip ON items (trip_id);
