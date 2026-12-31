-- What a series counted as when it was written (spec 2, 7.1): totals keep counting it after
-- its meter was removed, renamed or changed. NULL: an older release, unknown.
ALTER TABLE series ADD COLUMN role TEXT;
ALTER TABLE series ADD COLUMN category TEXT;
ALTER TABLE series ADD COLUMN nested INTEGER;
-- The cache keys name the series ID now; the old rows would stay for ever.
DELETE FROM derived_cache;
