-- Screens that show the plans without anyone signed in. The settings are JSON,
-- see internal/store/displays.go.
CREATE TABLE display (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    token_hash BLOB    NOT NULL UNIQUE,
    settings   TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    created_by TEXT    NOT NULL
) STRICT;
