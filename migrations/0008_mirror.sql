-- The online instance. These tables stay empty on the local one.

-- What it knows of the local instance: see internal/store/replica.go.
CREATE TABLE mirror (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT, WITHOUT ROWID;

-- Browsers that asked for the notifications. Signing out, or being signed out,
-- ends them.
CREATE TABLE push_subscription (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    session    BLOB    NOT NULL UNIQUE REFERENCES session (token_hash) ON DELETE CASCADE,
    endpoint   TEXT    NOT NULL UNIQUE,
    key        BLOB    NOT NULL,
    auth       BLOB    NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

-- What each person does not want. JSON lists of type keys and of plan
-- identifiers: what is added later is notified.
CREATE TABLE push_preference (
    user_id     INTEGER PRIMARY KEY REFERENCES user (id) ON DELETE CASCADE,
    muted_types TEXT    NOT NULL DEFAULT '[]',
    muted_plans TEXT    NOT NULL DEFAULT '[]',
    muted_until INTEGER
) STRICT;
