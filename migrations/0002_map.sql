-- Dates are UTC, in seconds since 1970. Positions are absolute, in units from
-- the top left corner of the plan as displayed: PDF points, or image pixels.

CREATE TABLE device_type (
    key      TEXT PRIMARY KEY,
    name     TEXT    NOT NULL,
    icon     TEXT    NOT NULL,
    position INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
INSERT INTO device_type VALUES
    ('switch',     'Switch',          'access',     1),
    ('ap',         'Borne wifi',      'ap',         2),
    ('controller', 'Contrôleur wifi', 'controller', 3),
    ('firewall',   'Firewall',        'firewall',   4),
    ('tv',         'TV',              'tv',         5),
    ('other',      'Autre',           'generic',    6);

CREATE TABLE device_role (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    name     TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    icon     TEXT    NOT NULL,
    position INTEGER NOT NULL
) STRICT;
INSERT INTO device_role (name, icon, position) VALUES
    ('Cœur',         'core',         1),
    ('Distribution', 'distribution', 2),
    ('Accès',        'access',       3),
    ('Accès PoE',    'access-poe',   4),
    ('Serveurs',     'servers',      5);

-- Permanent inventory, independent of the events.
CREATE TABLE device (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    type       TEXT    NOT NULL REFERENCES device_type (key),
    role_id    INTEGER REFERENCES device_role (id),
    vendor     TEXT    NOT NULL DEFAULT '',
    model      TEXT    NOT NULL DEFAULT '',
    mac        TEXT    UNIQUE,
    ip         TEXT,
    archived   INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX device_role_id ON device (role_id);

CREATE TABLE event (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    mode       TEXT    NOT NULL DEFAULT 'setup' CHECK (mode IN ('setup', 'live')),
    active     INTEGER NOT NULL DEFAULT 0 CHECK (active IN (0, 1)),
    created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX event_active ON event (active) WHERE active = 1;

CREATE TABLE plan (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id  INTEGER NOT NULL REFERENCES event (id),
    name      TEXT    NOT NULL,
    position  INTEGER NOT NULL,
    -- Version shown to everyone. NULL until the first one is converted.
    version_id INTEGER REFERENCES plan_version (id) DEFERRABLE INITIALLY DEFERRED,
    -- Optional useful area. It never changes the coordinates.
    crop_x0 REAL, crop_y0 REAL, crop_x1 REAL, crop_y1 REAL
) STRICT;
CREATE INDEX plan_event ON plan (event_id);

CREATE TABLE plan_version (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    plan_id     INTEGER NOT NULL REFERENCES plan (id) DEFERRABLE INITIALLY DEFERRED,
    -- Directory of the source and of the tiles. Shared by the copies of an event.
    files       TEXT    NOT NULL,
    file_name   TEXT    NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('pdf', 'image')),
    page        INTEGER NOT NULL,
    status      TEXT    NOT NULL CHECK (status IN ('converting', 'ready', 'failed')),
    -- Size in units, pixels per unit of the tiles and their deepest level.
    width       REAL    NOT NULL DEFAULT 0,
    height      REAL    NOT NULL DEFAULT 0,
    scale       REAL    NOT NULL DEFAULT 0,
    max_zoom    INTEGER NOT NULL DEFAULT 0,
    -- Whether it was shown to everyone once, or is still a preview.
    published   INTEGER NOT NULL DEFAULT 0 CHECK (published IN (0, 1)),
    created_at  INTEGER NOT NULL,
    created_by  TEXT    NOT NULL
) STRICT;
CREATE INDEX plan_version_plan ON plan_version (plan_id);

-- A device taking part in an event, placed or not.
CREATE TABLE deployment (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id      INTEGER NOT NULL REFERENCES event (id),
    device_id     INTEGER NOT NULL REFERENCES device (id),
    ip            TEXT,
    plan_id       INTEGER REFERENCES plan (id),
    x             REAL,
    y             REAL,
    placed_at     INTEGER,
    placed_by     TEXT,
    first_seen_at INTEGER,
    UNIQUE (event_id, device_id),
    CHECK ((plan_id IS NULL) = (x IS NULL) AND (x IS NULL) = (y IS NULL))
) STRICT;
CREATE INDEX deployment_device ON deployment (device_id);
CREATE INDEX deployment_plan ON deployment (plan_id);

-- What people did, with the rows before and after: history and undo.
CREATE TABLE operation (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    at        INTEGER NOT NULL,
    username  TEXT    NOT NULL,
    label     TEXT    NOT NULL,
    -- Least role allowed to undo it, NULL when it cannot be undone.
    undo_role TEXT,
    undone    INTEGER NOT NULL DEFAULT 0 CHECK (undone IN (0, 1))
) STRICT;
CREATE TABLE operation_change (
    operation_id INTEGER NOT NULL REFERENCES operation (id),
    table_name   TEXT    NOT NULL,
    row_id       INTEGER NOT NULL,
    device_id    INTEGER,
    before       TEXT, -- JSON, NULL when the row was created
    after        TEXT, -- JSON, NULL when the row was deleted
    PRIMARY KEY (operation_id, table_name, row_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX operation_change_device ON operation_change (device_id);
