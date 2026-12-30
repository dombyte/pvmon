-- The register that a counter state was read from and how (spec 5.3): a state of another
-- register is not used. NULL means a state of an older release.
ALTER TABLE counter_state ADD COLUMN source TEXT;
-- What each series was read from, from a slot on, only when it changes: after a wrong
-- profile or setting, this says which data is affected (spec 7.1).
CREATE TABLE series_source (
  series_id INTEGER NOT NULL, slot INTEGER NOT NULL, source TEXT NOT NULL,
  PRIMARY KEY (series_id, slot)
) WITHOUT ROWID;
