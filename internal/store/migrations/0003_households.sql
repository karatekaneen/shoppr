-- Multi-tenancy: users can belong to several households, households can be
-- archived (soft deleted), and members can invite other users.

ALTER TABLE households ADD COLUMN created_by INTEGER REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE households ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE households ADD COLUMN archived_at INTEGER;

CREATE TABLE household_members (
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         TEXT    NOT NULL CHECK (role IN ('owner', 'member')),
    joined_at    INTEGER NOT NULL,
    PRIMARY KEY (household_id, user_id)
);

CREATE INDEX household_members_user ON household_members (user_id);

CREATE TABLE invitations (
    id           INTEGER PRIMARY KEY,
    household_id INTEGER NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    invited_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at   INTEGER NOT NULL,
    UNIQUE (household_id, user_id)
);

CREATE INDEX invitations_user ON invitations (user_id);

-- Everyone who used the single household becomes a member of it; the first
-- user becomes its owner.
INSERT INTO household_members (household_id, user_id, role, joined_at)
SELECT u.household_id, u.id,
       CASE WHEN u.id = (SELECT MIN(o.id) FROM users o WHERE o.household_id = u.household_id)
            THEN 'owner' ELSE 'member' END,
       u.created_at
FROM users u;

UPDATE households SET
    created_by = (SELECT m.user_id FROM household_members m WHERE m.household_id = households.id AND m.role = 'owner'),
    created_at = COALESCE(
        (SELECT MIN(l.created_at) FROM lists l WHERE l.household_id = households.id),
        (SELECT MIN(m.joined_at) FROM household_members m WHERE m.household_id = households.id),
        CAST(strftime('%s', 'now') AS INTEGER));

UPDATE households SET name = 'Hemmet' WHERE name = 'Home';

-- The seeded household is not needed in a database nobody has used yet.
DELETE FROM households
WHERE id NOT IN (SELECT household_id FROM household_members)
  AND id NOT IN (SELECT household_id FROM lists);

-- Users no longer belong to exactly one household. SQLite cannot drop a
-- column that is a foreign key, so the table is rebuilt (foreign key checks
-- are off while migrations run).
CREATE TABLE users_new (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL,
    email      TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    created_at INTEGER NOT NULL
);
INSERT INTO users_new (id, name, email, created_at) SELECT id, name, email, created_at FROM users;
DROP TABLE users;
ALTER TABLE users_new RENAME TO users;
