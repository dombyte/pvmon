# pvmon — User interface

This file specifies the behaviour of the web UI. [SPEC.md](SPEC.md) specifies the backend.
Code comments refer to the numbers 11.x. "Section N" with another number is in SPEC.md.

## 11. Frontend

The UI builds its structure from `GET /api/v1/site`. It has no device, register or role list
of its own. A role or category that the site does not have is not shown. The Playwright
screenshots in `frontend/e2e/__screenshots__` are the visual reference.

### 11.1 Stack

- Vue 3, TypeScript (strict), Vite, Vue Router, Pinia, vue-i18n, Tailwind 4, ECharts
  (tree-shaken from `echarts/core`) and `@lucide/vue` as the only icon source.
- The logo is a ring in the PV, battery and grid colours around a house in the home colour. It
  swings in place of the page until the first site model or a load error arrives.
- The initial bundle is below 250 KB gzip, with ECharts loaded lazily. The overview paints
  below 1 s on a LAN.

### 11.2 Layout

- The **compact layout** applies when the pointer is coarse or the width is below 768 px. It
  has no top bar, safe-area insets, no page zoom and a bottom navigation with Overview, Day,
  History, Reports and More (Devices, Settings).
- The desktop layout has a sidebar (232 px, or 72 px collapsed, per browser). Content is at
  most 1600 px wide.
- The **phone** flow applies only when the pointer is coarse and the width is below 768 px.
  Tablets get the desktop components in the compact layout.
- Breakpoints are 768, 1024 (two-column cards) and 1280 px (two columns on the overview).
- On phones, dialogs are bottom sheets with a handle and "Done". A swipe down closes them.
  The page behind an open dialog does not scroll.
- The header has the **data quality** button: five bars for the percentage of expected values
  (`GET /api/v1/quality`) of the days on screen, default today. One bar from 1 %, then from 40,
  60, 80 and 95 %. Levels: excellent from 95 %, good from 80 %, patchy from 60 %, else poor. Its
  popover lists each meter (missing and estimated time) and the devices with their last poll.

### 11.3 Pages

**Overview**

- Desktop has two columns from 1280 px, else one. Row 1 is the energy flow and the list
  "Today". Row 2 is the 14-day PV and consumption trend and the energy table (month, year, total).
- Phone: "Power now", a period list (today, month, year, total) and the last 7 days.
- A strip above shows the worst problem that stops the recording and the number of the others.
  It reads `/health` every 30 s. It shows an offline device or a failed backup at once. It
  shows a collector that cannot store while its devices answer only when that lasted 70 s.

**Day view**

- A date from the calendar, and a switch between **Power** (first) and **Energy**.
- Power has these 15-minute charts:
  - PV, with the min/max band as a chip
  - house and loadpoints, stacked, split per meter if chosen
  - grid (import up, export down)
  - battery (charge up) with SoC
- In Power, a slot without a house value draws no stack. A negative house value shows below
  zero.
- Energy has:
  - PV, consumption and ratio tiles
  - running totals, which end at the first slot without data, with a note
  - sources per hour (≈)
  - where consumption came from and PV went (≈, as in section 12)
  - 15-minute peaks, SoC range and the lowest load before 06:00 (without the running slot)
  - full battery cycles, only when every battery has a capacity
- A day summary is beside the charts from 1024 px.

**History**

- Day, month or year bars with a range picker (11.8) and series toggles.
- Energy chart: PV and consumption. With loadpoints, house and categories are stacked in place
  of consumption; a period without a house value shows consumption.
- Grid chart (import up, feed-in down) and ratio chart (self-sufficiency, and
  self-consumption with PV).
- The range sum has no consumption or house value when a period with grid data lacks it. The
  running day does not count for this.
- A selected bar fills the card below; without a selection, the newest period. A second tap or
  Esc clears it.

**Reports**

- A control bar: preset, date range, comparison and PDF or CSV download. Phones have a period
  button and an "Export" button.
- The comparison is off at first. The browser remembers a choice; `?compare=` wins.
- With a comparison, each key figure shows both periods and the change.
- Cards for energy flows, battery, PV sources, load profile, patterns and loadpoints, as the
  site has them, and a period table, folded until opened.
- Missing and estimated days are in the data quality popover.
- A note tells when no data is stored yet, or the whole period is before the first data.

**Devices** (`/status` redirects here)

- A summary and a card per device. A card has vendor, model, one state line with "since", live
  power per meter and 30 days of status bars. It notes a failed poll and an unverified profile
  ("Profile untested"). A day opens the detail page on that day.
- The detail page groups meters by role or category with power, charge and energy; "Details"
  shows the other values. Status bars show 30 or 90 days (compact: 30). Registers can be shown
  alone. The message list shows today, 7 days, the bar range or one day, newest first; a
  selected day also lists problems that began before it. It says when the server cut the list.

**Settings**

- "App" (language, theme, notifications, version and update check, login, logout) is open without a login
  when data is public.
- Admins also have these areas:
  - plant
  - devices and meters
  - access: users, API tokens
  - data and backup: retention, backups, database download with the password again
  - system log and change log (audit)
- The system log follows new lines every 3 s while the reader is at the bottom. It filters by
  level, component, device and text, shows 500 lines with older ones on demand and downloads
  the filtered lines as JSON. It marks gaps and a lost connection.
- A shorter retention needs a second click that names the first day that stays. Delete and
  revoke need a second click that names the object; a double-click does not count.
- Unsaved device changes show a bar, and leaving asks first.
- An object or setting from the config file or the environment is locked, with a lock icon and
  a hint.
- Devices can export `config.yaml`.

### 11.4 Data rules of the overview

- Rows and flow nodes come from the site capabilities and the series of the site.
- A meter that is offline has no value and is grey.
- The overview and history also show PV, battery and loadpoints of `past_series`, marked
  "former", while a shown period has their energy. The history has no battery. The day view
  shows only configured meters.

### 11.5 Desktop energy flow

- At most one node for PV, battery, grid and house, and one per loadpoint category. Only
  the PV node shows a count, from two sources.
- House is `site/house_rest`. `backup` meters are part of its breakdown.
- Positions: PV top, grid left, battery bottom, consumers right (house, wallbox, heat pump,
  heater, other). `layout()` computes the geometry; edges never cross and the SVG never
  scrolls.
- Battery and grid show the direction after the value and no sign. The battery label has the
  SoC.
- Edges animate in flow direction and are static at 0 W. Missing data greys the node.
- A node opens its breakdown per meter (popover; phone: bottom sheet) with links to the devices
  and the day view, and today's energy.

### 11.6 Phone "Power now"

- The header has the total of the sources, missing while a source has no value. With a battery
  it also has the SoC (amber below 30 %, red below 15 %). A tap opens the battery breakdown.
- Two rows: **From** (PV, discharge, import) and **To** (loadpoints, house, charge, export).
  Each is one bar of full width; a segment is its share of the row and at least 20 px wide.
- Below each bar, a list of all items. A 0 W item stays in the list without a segment.
- A tap on an item or segment opens its breakdown, with direction words in place of signs.
- The card height does not change with the values.
- The title folds the card to the bars. The browser remembers it.

### 11.7 Charts

- Every chart has a tooltip on hover or tap with all visible series; a tap outside closes it.
- Crosshairs are synchronised across the charts of the day view and of the history.
- No zoom and no drag. History bar charts scroll sideways when the range does not fit, and
  start at the newest value.
- Hidden series do not count in the axis scale.
- A period without data is a gap, never 0. A tooltip says "no data".
- A tap on the overview trend pins the day and offers "Day view" and, for a finished day, "Day
  report". A tap never navigates directly.
- Feed-in and battery charging marks are rings; other marks are dots.
- Loadpoints are named by category only.
- Dates come from the themed calendar (Monday first, keyboard). Selects are the themed select.

### 11.8 History range picker

- Days, months or years; default 30 days, 12 months, 5 years, ending today.
- The arrows shift the range by its length, not beyond today.
- Presets: 7, 30, 90, 365 days; 6, 12, 24, 36 months; 3, 5, 10 years. Or two picks of a custom
  range, which is not stored.
- Periods without data or in the future are disabled.
- The browser stores the last granularity and preset.

### 11.9 Design system "Graphite"

The tokens are in `frontend/src/styles/main.css`. These rules are MUST:

- Flat, calm surfaces, one soft shadow, hairline borders. Colour is in marks, icons and bars.
  No gloss, bevels, gradients or stacked shadows (except hatched compare bars and striped
  status bars).
- Only floating layers are translucent, and opaque with `prefers-reduced-transparency`.
- Rounded containers never get a coloured border.
- Colours only from tokens. Role colours are for marks and icons, not body text. Each
  loadpoint category has its own token.
- Text contrast is at least 4.5:1 (3:1 from 24 px).
- System font with tabular numbers. Spacing in steps of 4.
- Light and dark theme. The default follows the OS; the browser stores the choice.
- Motion is short and off with `prefers-reduced-motion`.

### 11.10 Language and formatting

- `de` and `en`, one JSON file each. A missing or unused key fails CI.
- The default is the browser language, else `en`. The browser stores the choice. The language
  of a user profile wins at login.
- Numbers and dates use `Intl` with the locale of the chosen language, never the browser
  region. Power below 1 kW shows in whole watts. Report values show 1 decimal, as in the PDF.
- The UI translates API errors from their `code`.

### 11.11 PWA and updates

- The app has a manifest (`standalone`, maskable icons, shortcuts) and no push.
- The service worker needs HTTPS or `localhost`. It always serves the **accepted** build; a new
  build waits until the user accepts the update notice. First installs and `dev` builds take
  over at once.
- API `GET`s are network-first. With a kept answer it waits 6 s, then shows "Offline: data
  from …". It keeps at most 300 answers, and never version, health, WebSocket, docs,
  downloads, admin answers or non-`GET` requests. The UI deletes them when a session ends.
- The client reads `/api/v1/version` every 5 min and on focus. A different version shows a
  notice with "Reload" and "Later". It reloads only when the new worker carries another UI.
- "Check for updates" asks at once. The UI never looks up releases on the internet. A `dev`
  build never reports an update.

### 11.12 Live data and notifications

- Live data comes only over WebSocket through `useSubscription(keys)`. The client pings every
  20 s and on tab focus, and reconnects when no frame arrives within 5 s.
- Status levels: `ok`, `notice` ("warning", amber), `fault` (red), `offline` (grey), `none`.
- Browser notifications are opt-in per browser. They report a new status fault or a stale
  device, only while the app is open and not focused.

### 11.13 Accessibility

- Real buttons and links, visible focus, labels on icon-only controls.
- Charts have a text label. The trend, day and history pages also have a table for screen
  readers.
- Touch targets are at least 24 px, primary controls 44 px.
- Colour is never the only carrier of meaning: bar segments have labels, warning and fault
  bars have different stripes.

### 11.14 Setup and settings flow

- While no user exists: enter the setup code, create the admin and choose the language. An
  empty site leads to "Add device". `GET /api/v1/auth/me` selects setup, login or dashboard.
- **Add device** has four steps: profile, connection, meters, and check with save.
  - Profile: a built-in one or the path of a local file.
  - Connection: "Test" shows live values before saving.
  - Meters: proposed from the profile. A dedicated meter is proposed as `grid`. Each consumer
    gets a category and a parent. "Reverse direction" is for grid and consumer meters.
  - Check and save: live values, the balance and the netting check (section 6), then one
    revision. Several devices can join the draft, because a save needs exactly one grid meter.
- A stored device is edited in its row. Removing it asks first. It names the meters that
  stop, and says that past totals keep their energy and their own history is hidden.
