-- SNMP communities of the devices that have their own, encrypted with a key kept
-- in a file beside the database: see internal/store/secrets.go. They are never
-- sent to the online instance, nor written in the history of the operations.
-- The default one is in the table setting, encrypted too.
CREATE TABLE snmp_community (
    device_id INTEGER PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE,
    value     TEXT    NOT NULL
) STRICT;
