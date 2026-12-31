-- When the event went live, NULL during the setup.
ALTER TABLE event ADD COLUMN live_at INTEGER;

-- Set aside on purpose, NULL otherwise.
ALTER TABLE deployment ADD COLUMN maintenance_at INTEGER;
ALTER TABLE deployment ADD COLUMN maintenance_by TEXT;

-- How this device is checked, NULL for the default value.
ALTER TABLE device ADD COLUMN ping_interval  INTEGER CHECK (ping_interval BETWEEN 2 AND 300); -- seconds
ALTER TABLE device ADD COLUMN ping_failures  INTEGER CHECK (ping_failures BETWEEN 1 AND 20);
ALTER TABLE device ADD COLUMN ping_successes INTEGER CHECK (ping_successes BETWEEN 1 AND 20);

-- History of the states. The rows of a deleted event stay: deleting it can be
-- undone.
CREATE TABLE state_change (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id  INTEGER NOT NULL,
    device_id INTEGER NOT NULL REFERENCES device (id),
    at        INTEGER NOT NULL,
    state     TEXT    NOT NULL CHECK (state IN ('up', 'down', 'unreachable', 'pending', 'maintenance', 'gone'))
) STRICT;
CREATE INDEX state_change_event ON state_change (event_id, device_id, id);
CREATE INDEX state_change_device ON state_change (device_id);
