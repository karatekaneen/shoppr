-- Keys the server makes for itself, such as the VAPID key for Web Push.
CREATE TABLE server_keys (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- A browser that receives push notifications for a user.
CREATE TABLE push_subscriptions (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    endpoint   TEXT NOT NULL UNIQUE,
    p256dh     TEXT NOT NULL,
    auth       TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX push_subscriptions_user ON push_subscriptions (user_id);

-- Reminders already sent, so that each is sent once.
CREATE TABLE push_sent (
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key     TEXT NOT NULL,
    sent_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, key)
);

-- When the daily summary is sent, in minutes after midnight; NULL turns it
-- off. Deadline reminders are sent before deadlines that have a time.
ALTER TABLE users ADD COLUMN summary_minute INTEGER DEFAULT 420;
ALTER TABLE users ADD COLUMN deadline_reminders INTEGER NOT NULL DEFAULT 1;
