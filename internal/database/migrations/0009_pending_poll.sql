-- Readings that wait until the server clock is confirmed (spec 5.2). boot and up say how
-- long ago a reading was taken, also after a restart of pvmon.
CREATE TABLE pending_poll (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device TEXT NOT NULL,
  boot TEXT NOT NULL,
  up INTEGER NOT NULL,   -- ms since the boot of the machine
  at INTEGER NOT NULL,   -- unix ms of the unconfirmed clock
  source TEXT NOT NULL,  -- device settings and registers that raw was read with
  raw BLOB NOT NULL      -- JSON of the raw register words or endpoint bodies
);
CREATE INDEX pending_poll_device ON pending_poll (device, id);
