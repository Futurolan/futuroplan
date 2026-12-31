-- Cabling of an event. The device with the lowest identifier always comes
-- first, so that the same cable is never entered twice. A device cannot leave
-- the event while it has links: they are removed with it, and come back with it.
CREATE TABLE link (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id   INTEGER NOT NULL,
    device_a   INTEGER NOT NULL,
    port_a     TEXT    NOT NULL DEFAULT '' COLLATE NOCASE,
    device_b   INTEGER NOT NULL,
    port_b     TEXT    NOT NULL DEFAULT '' COLLATE NOCASE,
    origin     TEXT    NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual', 'lldp')),
    created_at INTEGER NOT NULL,
    created_by TEXT    NOT NULL,
    CHECK (device_a < device_b),
    UNIQUE (event_id, device_a, device_b, port_a, port_b),
    FOREIGN KEY (event_id, device_a) REFERENCES deployment (event_id, device_id),
    FOREIGN KEY (event_id, device_b) REFERENCES deployment (event_id, device_id)
) STRICT;
CREATE INDEX link_b ON link (event_id, device_b);

-- Where the server is connected: the paths to the other devices start there.
ALTER TABLE deployment ADD COLUMN root INTEGER NOT NULL DEFAULT 0 CHECK (root IN (0, 1));

-- A change on a link belongs to the history of both devices.
CREATE INDEX operation_change_link ON operation_change (json_extract(COALESCE(after, before), '$.device_b')) WHERE table_name = 'link';
