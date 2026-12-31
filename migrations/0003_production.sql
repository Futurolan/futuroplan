-- Optional production period of an event, in UTC seconds: the hours when an
-- outage matters most.
ALTER TABLE event ADD COLUMN production_start INTEGER;
ALTER TABLE event ADD COLUMN production_end INTEGER
    CHECK ((production_start IS NULL) = (production_end IS NULL) AND (production_end IS NULL OR production_end > production_start));
