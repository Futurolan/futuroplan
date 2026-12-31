-- Links that someone deleted. LLDP may still see their cable, but must not
-- create them again. The online instance never creates any: they stay here.
CREATE TABLE refused_link (
    event_id INTEGER NOT NULL REFERENCES event (id) ON DELETE CASCADE,
    device_a INTEGER NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port_a   TEXT    NOT NULL COLLATE NOCASE,
    device_b INTEGER NOT NULL REFERENCES device (id) ON DELETE CASCADE,
    port_b   TEXT    NOT NULL COLLATE NOCASE,
    PRIMARY KEY (event_id, device_a, device_b, port_a, port_b)
) STRICT, WITHOUT ROWID;
