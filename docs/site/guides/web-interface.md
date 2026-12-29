# Web interface

The interface shows only the devices and values of your site. It is available in English
and German, with a light theme and a dark theme.

| Page | Content |
| --- | --- |
| Overview | Live energy flow, energy of today, month, year and total, trend of 14 days |
| Day view | Power of one day in intervals of 15 minutes, or its energies and their sources |
| History | Bars for days, months or years in a range that you select, with self-sufficiency and self-consumption |
| Reports | Preview of a period, comparison, download as PDF or CSV |
| Devices | State, live power and status history of all devices; one page per device with all values and messages |
| Settings | App: language, theme, version and login, open without a login. Admin areas: plant, devices and meters, access, data and backup (with the database download), system log, change log |

## Reports

- A report uses local days. The maximum range is 3660 days.
- If the range ends today, the report ends yesterday.
- You can compare with the previous period or with the same period of the last year. A report starts without a comparison. The browser remembers your choice.
- The comparison uses only the days that have data in the two periods.
- The mark ≈ shows an estimate.

## Status

The profile gives each device code the level **ok**, **notice** or **fault**. The browser
can show a notification for a new fault. pvmon must be open, but not in focus. Set the
notifications to on in each browser, under **Settings** → **App**. Browsers permit this only
with HTTPS or on `localhost`.

## Installation as an app

You can install the interface as a progressive web app (PWA). Offline use is available only
with HTTPS or on `localhost`.

After an update of the server, the interface shows a message. Select **Reload** to load the
new version.
