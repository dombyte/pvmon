-- Energy whose time pvmon does not know, because it flowed in an outage: a counter delta
-- over the slots first..last, without a share per slot (spec 5.3). Wh in mWh.
CREATE TABLE unplaced_energy (
  series_id INTEGER NOT NULL,
  first     INTEGER NOT NULL,  -- first slot of the span
  last      INTEGER NOT NULL,  -- last slot of the span
  wh        INTEGER NOT NULL,
  PRIMARY KEY (series_id, first, last)
) WITHOUT ROWID;
