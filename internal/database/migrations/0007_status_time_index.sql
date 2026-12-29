-- Day bars read the changes of a device in time order, without a limit. Without this index
-- SQLite sorts them in a temporary file, and the container image has no place for one. It
-- does not cover "code": SQLite would then use it to group by register, and sort again.
CREATE INDEX status_event_time ON status_event(device_id, at, register);
