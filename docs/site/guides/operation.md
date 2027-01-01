# Backups and operation

## Data directory

The data directory contains the database file of `storage.path`. The default is `./data`.

| Entry | Content |
| --- | --- |
| `pvmon.db` | Database |
| `secret.key` | Key for the stored device passwords |
| `backups/` | Backups of the database |

## Backups

pvmon makes a backup at the interval `storage.backup_interval` (default 24 h). It does a
check of each backup. It keeps the newest backups, as set in `storage.max_backups`
(default 3). It also keeps the first backup of each of the last 3 months. With a correct
clock, at most 6 backups stay with 3, and at most 10 with 7.

Copy the backups to a second storage device.

The backups do not contain `secret.key`. Keep a copy of this file in a different, safe
location. Without it, you must enter the device passwords again.

You can also download a copy of the database: **Settings** → **Data and backup** →
**Download the database**. pvmon asks for your password again. An API token cannot do this.
The copy of a large database can take some minutes. It ends when you close the page.

## Restore a backup

pvmon has no command for this task.

::: warning
Do not delete the current database before the restored database operates correctly.
:::

1. Stop pvmon.
2. Move `pvmon.db`, `pvmon.db-wal` and `pvmon.db-shm` to a different directory. The last
   two files are not always there.
3. Copy `pvmon-<time>.db` from `backups/` to `pvmon.db`.
4. Make sure that your `secret.key` is in the data directory.
5. Start pvmon.

## Retention

::: warning
pvmon deletes data that is older than `storage.retention`. You cannot get it back. It
deletes only when it also has data from yesterday and from about a month ago. Before
you update from an earlier version, examine this setting.
:::

- Lifetime totals do not change.
- pvmon deletes whole days. A month or year that is only partly kept shows only the kept days.
- Before pvmon deletes more than one day at once, it makes a backup. Later backups replace it.
- pvmon deletes nothing if it has no data of yesterday.
- After the first deletion, `import-solis` does not run.

As an example, a site with one hybrid inverter, a grid meter and two wallboxes uses
approximately 22 MB each year.

## Update

1. Replace the program file, or download the new image.
2. Run `pvmon config validate` with the new version. Correct the errors that it shows.
3. Start pvmon.

Pvmon does not start with an invalid configuration, and then it does not change the database.

Before pvmon changes the database structure, it makes a backup. An older version does not
open a newer database.

## Health and logs

- `GET /health` gives the status 200 (`ok` or `degraded`) or 503.
  `degraded` means that a device is offline, or that pvmon cannot write to the database.
- After a start of the machine, pvmon can delay the booking until the clock is correct.
  Refer to [A wrong server clock](/concepts/energy#a-wrong-server-clock). A board with a
  battery clock is still better.
- pvmon writes logs in JSON format to stdout. To also write a log file, set `log.file`.
- pvmon can use 30 seconds to stop. Set the stop timeout of your supervisor to a larger
  value.

**Settings** → **System log** shows the newest 5000 lines since the start. It uses the level
of `app.log_level`. You can filter the lines and download them as JSON.
