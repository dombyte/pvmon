# pvmon — Specification

This file specifies the behaviour of the pvmon (PV Monitor) backend.
[UI.md](UI.md) specifies the web UI. [AGENTS.md](AGENTS.md) gives the rules for the
code and the tests.

- **MUST** means the rule is required.
- **SHOULD** means the rule is required unless a written reason exists.
- **MAY** means the rule is optional.

## 1. Purpose and scope

pvmon shows a household where its electricity comes from, where it goes and how
self-sufficient it is. It also shows when a device is faulty. It works with inverters,
batteries, meters and loadpoints from different vendors.

pvmon does the following:

- describes one site through a config file, the API or both
- reads devices over Modbus TCP, Modbus RTU and HTTP/JSON with declarative profiles
- keeps one energy balance for the site
- stores raw data in 15-minute buckets and derives all other values from them
- serves live values over WebSocket, and history, reports and status over REST
- has admin accounts, login and API tokens
- imports a solis database (solis is a monitoring application for Solis inverters)

pvmon does not do the following: energy management, forecasts, cost or savings calculation,
metrics export, cloud connectivity, multiple sites, telemetry, writes to devices.

**Reference setups.** All reference setups MUST work. Golden tests check them.

| ID | Setup |
| --- | --- |
| R1 | One hybrid inverter with battery. It reports PV, battery and grid |
| R2 | Hybrid inverter and a second, AC-coupled PV inverter. Only one device sees the grid |
| R3 | Dedicated grid meter. Grid values come from the meter, not from the inverter |
| R4 | Two wallboxes and a heat pump as measured sub-consumers |
| R5 | Two batteries on two inverters, with capacity-weighted SoC |
| R6 | Micro inverter without energy counter. Energy is integrated from power |
| R7 | PV strings as `pv` meters below the PV total. They are never added to `site/pv` again |

## 2. Domain model

A **device** is what pvmon polls. A **meter** is what pvmon measures and where it is in the
energy flow. Evaluation and storage use only meters and site quantities.

| Term | Definition |
| --- | --- |
| Site | The household. Exactly one. The time zone comes only from `TZ` |
| Connection | A physical access path, identified by its address |
| Device | Connection + unit ID (Modbus) + profile |
| Profile | Declarative description of a device model (section 4) |
| Meter | A logical measuring point with one role. Exactly one device provides it |
| Channel | A normalised quantity of a meter with a fixed unit and sign |
| Series | A stored time series of one meter channel |
| Status | State of a device: `ok`, `notice` or `fault` |

**Roles and signs.** The profile MUST normalise the signs. No other part changes them.

| Role | `power` > 0 means | Energy channels | Per site |
| --- | --- | --- | --- |
| `pv` | generation | `energy_out` | any |
| `grid` | import | `energy_in` (import), `energy_out` (export) | exactly one |
| `battery` | discharge | `energy_in` (charge), `energy_out` (discharge); `soc` in % | any |
| `consumer` | consumption | `energy_in` | any; has a category |
| `backup` | consumption on the backup output | `energy_in` | any |
| `inverter` | AC output of an inverter (diagnostic) | `energy_out`, `energy_in` | any |

- Consumer categories are `wallbox`, `heatpump`, `heater` and `other`.
- Every `consumer` has a `parent`: the site or another meter. A cycle is a validation error.
- The remainder of a parent is its consumption minus its sub-meters.
- One block of one device feeds one meter. A second meter with the same `device` and `source`
  is a validation error.
- A `pv` meter MAY name a top-level `pv` meter as `parent` (one level). It is then a string
  inside the total.
- A profile can split a string out of the counter of another block (`derive: share`). When
  that total is a meter, the string MUST name it as `parent`. When the total is part of
  another meter, the string MUST name that meter.
- Such a string MUST have a meter for its total. A configuration file without it is an error,
  and a save in the UI is refused. A stored configuration without it gets a warning at start.
- When a dedicated grid meter exists, the grid block of another device MAY become an
  `inverter` meter. It keeps the grid direction: `power` > 0 is import.

**Site quantities.** pvmon computes them only from meters.

| Quantity | Definition |
| --- | --- |
| `site/pv` | Σ top-level `pv` meters |
| `site/grid_in`, `site/grid_out` | the `grid` meter, after netting (section 6) |
| `site/battery_in`, `site/battery_out` | Σ `battery` meters |
| `site/soc` | mean SoC, weighted by `capacity` when every battery has one, else marked ≈ |
| `site/consumption` | PV + import − export + discharge − charge |
| `site/loadpoints/<category>` | Σ consumers of the category directly under the site |
| `site/house_rest` | consumption − Σ consumers directly under the site. `backup` meters are inside it. A negative value is a balance difference and is never clamped |
| `site/self_sufficiency` | (consumption − import) / consumption, from summed energy |
| `site/self_consumption` | (PV − export) / PV, from summed energy |
| `site/grid_net` | export − import. Debug value, never in reports |

**Only what is used.** A device polls only:

- the channels of the blocks that configured meters use
- the inputs of their `product` channels
- for a share channel: the shared counter, the power of its block and the weight channel of
  every block that shares it
- all status fields

By default pvmon stores only `power`, `soc` and energy counters. A channel with
`history: false` is not booked, also not as a share, unless `devices.<id>.history` lists it.
A needed channel that belongs to no meter keeps only its counter state.

## 3. Configuration

Configuration has two layers with one schema: `config.yaml` with `PVMON_` environment
variables, and the configuration stored in the database through the API. You MAY use both.

- The order is: defaults → database → file → environment → validate.
- Connections, devices and meters have stable IDs (`[a-z][a-z0-9-]{0,31}`).
- An object whose ID is in the file belongs entirely to the file. pvmon ignores a stored
  object with that ID. Scalar settings in the file, and keys and objects that environment
  variables set, are locked in the same way.
- The API changes objects and only these settings: `site.name`, `site.interval`,
  `auth.public_read`, `status.offline_after`, `storage.retention`,
  `storage.backup_interval`, `storage.max_backups`. All other settings need a restart.
- Every saved change increments `config_rev`. pvmon validates the change as a whole and
  applies it without restart. When connections, devices, meters or `site.interval` changed,
  it rebuilds the collectors and the site calculator. Clients receive `site_changed`.
- A stored configuration that the file or a profile made invalid is a startup error.
- Validation reports every problem with its path (`meters.grid.device: unknown device
  "meterr"`). An invalid file or environment value is a startup error. An invalid API change
  gets HTTP 422 with the full list.
- Every key has a default. Durations, sizes and energies need a unit (`5s`, `30d`, `50MB`,
  `10kWh`).
- Environment variables use the prefix `PVMON_` and `__` for nesting
  (`PVMON_DEVICES__WR1__INTERVAL`). They cannot set lists or IDs that contain `-`.
- In the file, write secrets only as `${env:NAME}` or `${file:/path}`. Secrets never appear
  in logs, `/api/v1/site` or `pvmon config export`. pvmon shows them as `***`.
- A removed or unknown key is a startup warning.

**Application settings:**

| Key | Default | Meaning |
| --- | --- | --- |
| `app.port` | 8080 | HTTP port |
| `app.log_level` | `info` | `debug`, `info`, `warn`, `error` |
| `app.request_timeout` | `30s` | HTTP and storage read timeout (≥ 1s) |
| `app.trusted_proxies` | – | proxies whose forwarded headers count |
| `auth.public_read` | `true` | read access (REST, WS) without login |
| `auth.session_idle` / `auth.session_max` | `7d` / `30d` | session lifetime |
| `storage.path` | `./data/pvmon.db` | database file |
| `storage.retention` | `10y` | retention of all time-dependent data. Minimum `1y`: the API refuses less; a shorter file value counts as `1y` and is logged |
| `storage.backup_interval` / `storage.max_backups` | `24h` / `3` | online backups |
| `status.offline_after` | `15m` | offline time of a `critical` meter before `/health` answers 503 |
| `log.file` | empty | log file in addition to stdout |
| `log.max_size` | `50MB` | rotation size |
| `log.max_backups` | 5 | rotated files to keep |
| `log.max_age` | `30d` | maximum age of rotated files (≥ 1d; 0 = no limit) |
| `log.rotate_at` | none | daily rotation times, for example `["00:00"]` |
| `log.compression` | `gzip` | `gzip`, `zstd` or `none` |

Logs are JSON.

**Site:**

```yaml
site:
  name: Home
  interval: 5s      # poll interval of every device without its own
connections:
  lan: { address: "tcp://10.0.0.20:502", timeout: 2s }
  rs485: { address: "rtu:///dev/ttyUSB0", speed: 9600, parity: N, stop_bits: 1 }
devices:
  wr1:   { connection: lan, unit: 1, profile: solis/s6-hybrid, rollover: "23:59" }
  goe:   { address: "http://10.0.0.40", profile: goe/charger-v2, interval: 10s }
meters:
  pv:        { device: wr1, source: pv, role: pv, kwp: 10, label: "Roof" }
  pv-south:  { device: wr1, source: pv1, role: pv, parent: pv }
  battery:   { device: wr1, source: battery, role: battery, capacity: 10kWh }
  grid:      { device: wr1, source: grid, role: grid, critical: true }
  wb-garage: { device: goe, source: charger, role: consumer, category: wallbox, parent: site }
```

- `source` names a block of the profile. `role` defaults to the role of the block. You MAY
  override it only with a role that the block allows.
- `profile` is a built-in ID or the path of a local profile file (4.5).
- `site.interval` (default 5s, ≥ 1s) is the poll interval of every device.
- Connection options: `timeout` (2s) and, for serial lines, `speed` (9600), `data_bits` (8),
  `parity` (`N`, `E`, `O`; `N`), `stop_bits` (1). Connections with the same address are
  merged. Different serial parameters on one address are a validation error.
- Meter option `reverse` swaps `energy_in` and `energy_out` and inverts `power`. It does not
  change stored data. The counters start again: the first reading books no energy. Only `grid`
  and `consumer` meters allow it, and the block needs both energy counters or none.
- Device options:
  - `interval`: overrides `site.interval` (≥ 1s)
  - `timeout`: request timeout of an HTTP device, or of a Modbus device with its own
    `address`. A Modbus TCP connection uses at most 4 s, a serial one at most 2 s
  - `read`: `range` or `direct` (4.3)
  - `rollover`: strict `HH:MM`, default `00:00`. Local time at which the device is expected
    to reset its daily counters (5.3)
  - `netting`: for grid meters (section 6)
  - `auth.user`, `auth.password`, `insecure_tls`: HTTP devices
  - `history`: extra channels to store
- A configuration with meters MUST have exactly one `grid` meter. A configuration without
  meters is an empty site: the server starts without collectors.

## 4. Device integration

All vendor knowledge is in profiles. A new device model needs no Go code. Go code is only
necessary for a new transport or a special driver behind the same interface.

### 4.1 Layers

| Layer | Responsibility |
| --- | --- |
| Transport | fetch bytes, reconnect, classify errors (Modbus TCP, Modbus RTU, HTTP(S) JSON) |
| Profile | turn raw data into channels with unit, sign, counter kind and status |
| Special driver | devices that a profile cannot describe |

### 4.2 Profile schema

A profile is a YAML file that describes one device model as **blocks**. A block can become one
meter. Unknown keys are an error. pvmon reports every problem of a profile with its path.

**Top level:**

| Key | Rule |
| --- | --- |
| `schema` | MUST be 1 |
| `profile` | ID `<vendor>/<model>`, lower case letters, digits, `-` |
| `version` | ≥ 1; increased on every change |
| `vendor` | not empty |
| `models` | list of model name patterns |
| `verified` | `false` when no real dump confirms the profile |
| `transport` | `modbus` or `http` |
| `modbus`, `read` | required for `modbus`, forbidden for `http` |
| `http` | required for `http`, forbidden for `modbus` |
| `max_power` | W, ≥ 0. Required when a counter is `lifetime` |
| `netting` | `meter` or `app`: default for the grid block (section 6) |
| `blocks` | not empty |
| `status`, `maps` | see below |

**Modbus:** `modbus.function` is `input` (FC 04) or `holding` (FC 03). `modbus.byte_order`
and `modbus.word_order` are `big` (default) or `little`. `word_order: little` puts the low word
first. `byte_order: little` swaps the bytes in each register. `read.mode` is `range` or `direct`.
`read.ranges` is a list of `[first, last]` register addresses, required for `range`.
`read.max_registers` is 1–125 (default 125) and limits each range.

**HTTP:** `http.auth` is `basic`, `digest` (with SHA-256) or absent. `http.endpoints` is a list
of `{ id, url, interval? }`. IDs are unique. A URL starts with `/`, not `//`. `interval` is a
Go duration (`1h`) and polls an endpoint less often than the device.

**Block:** `role` (a role of section 2, or `phase`), `roles_allowed`, `category` (a consumer
category), `channels` (not empty). A `phase` block feeds the netting check and is no meter.

**Field** (where a raw value is): Modbus uses `addr` and `type`; HTTP uses `endpoint`, `path`
and `type`.

- Register types: `u16`, `i16`, `u32`, `i32`, `u64`, `f32`, `f64`, `bitfield`, `string`
  (`length` in registers).
- JSON types: `number`, `bool`, `string`, `list`, `enum`, `u16`, `i16`, `u32`, `i32`. `type`
  MAY be absent: numbers, numeric strings and bools (1/0) are then numbers.
- Only `u32` has overflow detection. An integer type makes one raw count the counter step.
- `path` is a JSONPath subset: `$.a.b[0].c`.
- `addr` is 0–65535, including the width of the type. Only a `bitfield` can have a list of at
  most 3 addresses; the first holds bits 0–15.
- With `read.mode: range`, every address MUST be inside a range.
- Two fields can read the same registers only with the same start and width.

**Channel:** exactly one value source:

| Source | Value |
| --- | --- |
| `addr` or `path` | the raw value |
| `sum: [paths]` | sum of several JSON values of one `endpoint` (HTTP only) |
| `product: [block.channel, block.channel]` | product of two decoded channels. Neither is a product |
| `value_id: { ids: <endpoint>, id: <n> }` | the value of `endpoint` at the index of `n` in a parallel ID array. IDs are cached, and read again every hour and after a length mismatch, which makes the value missing |
| `derive: share`, `of: block.channel`, `by: <channel>` | part of the energy counter `of`, split by the power channel `by` of this block |

Other channel keys:

| Key | Rule |
| --- | --- |
| `unit` | A channel with a counter, and `energy_*` without `derive`, needs `Wh`, `kWh` or `MWh`. A `power` unit is `W` or `kW`; without it the power guard does not apply |
| `scale` (default 1, not 0), `offset` | linear transform |
| `invert` | changes the sign |
| `sign_from: { <field>, discharge_when: <n> }` | the value is a magnitude. It is positive when the direction field equals `n`, else negative |
| `counter` | `lifetime` or `daily_reset`; no key means no counter. A channel `energy_*` needs a counter or `derive` |
| `reset_group` | required for `daily_reset`: counters that reset together |
| `resolution` | counter step, ≥ 0 |
| `history` | overrides whether the channel is stored (section 2) |
| `values: { code: name }` | required for type `enum` (live value only) |

**Decoding order:**

1. Read the value. For `product`, multiply the decoded factors.
2. Multiply by `scale`, then add `offset`.
3. Convert energy to Wh and power to W.
4. Apply `sign_from` (not for `product`), then `invert`.
5. A power of more than 10 × `max_power`, in either direction, is a bad reading.

A value that is absent, not a number, above 9 × 10¹² after conversion (absolute) or bad is
missing. It is never 0.

**Status:** `status.<name>` is a field with exactly one mapping. Names match
`[a-z][a-z0-9_]*`. `label: { de, en }` is the display name. A `string` type is not allowed.

| Mapping | Level applies when | Needs |
| --- | --- | --- |
| `map: <name>` | by the map | – |
| `level` | the value is not 0 | – |
| `nonempty` | the list is not empty (type `list`; an absent list is empty) | `text` |
| `false` | the value is false | `text` |
| `nonzero` | the value is not 0 | `text` |

- Levels are `ok`, `notice`, `fault`. When the mapping does not apply, the status is `ok`. A
  missing or negative value gives no status.
- Every `text` and `label` needs `de` and `en`.
- `maps.<name>` has numeric codes (decimal or `0x` hex) or `bits`, and an optional `default`.
  It needs at least one code or bit. Each entry has `level` and `text: { de, en }`. Unknown
  codes and bits get a generated text, not the text of `default`.
- A code that is not in the map takes the default level, else `notice`.
- For a bitfield, or a map with `bits`, the worst level of the set bits wins. A bit that is not in the map takes the
  default level, else `fault`.

### 4.3 Connections and read modes

- Devices with the same connection address share one connection and one FIFO request queue.
  Only one request runs at a time. The unit ID distinguishes the devices.
- **`range`:** a poll reads, inside each range, only the spans that hold needed registers.
  Spans less than 16 registers apart are one request. A range without needed registers is
  skipped. Dumps read whole ranges.
- **`direct`:** pvmon reads each needed channel with its own request.
- A device MAY switch a `range` profile to `direct`. The reverse is a validation error.
- A Modbus exception "illegal data address" on a range is logged once with the hint
  `read: direct`.
- Every request has the connection timeout. A poll has a budget of interval − 100 ms.
- When a request fails on an open Modbus TCP connection, pvmon closes it and retries once on
  a fresh connection in the same poll. Only a failed fresh connection starts the backoff.
- A serial line has no retry, because a late RTU reply would answer the retry.
- When the address cannot be opened, all devices on the connection wait. When a read fails,
  only that unit waits. If the poll budget ends before the retry, the unit waits from the
  second such failure without a successful read in between.
- HTTP tolerates one failed request before the backoff.
- HTTP follows at most 3 redirects, only on the same host and never from HTTPS to HTTP.
- The backoff doubles from 1 s to 30 s. The first success resets it.

### 4.4 Read-only guarantee

The transport interface has no write method. Modbus uses only function codes 03 and 04. HTTP
uses only `GET`.

### 4.5 Profile management

- The binary embeds the built-in profiles.
- A `profile` value that ends in `.yaml` or `.yml` is a path. Any other value MUST be a
  built-in ID.
- A relative path is relative to the directory of `config.yaml`, or to the data directory for
  the stored configuration.
- pvmon loads a local file at start and on every configuration change. It validates it like
  a built-in profile. Only the devices that name the file use it.
- A local file MAY have the ID of a built-in profile. It then replaces it for these devices.
  pvmon logs this once at `info`.
- An unreadable or invalid local file is a startup error or a rejected API change (422).
  pvmon never falls back to the built-in profile.
- Channel keys are stable. A renamed channel starts a new series. A profile update never
  changes stored data.
- `pvmon profile validate <file>` checks a profile.
- `pvmon dump` records a fixture: Modbus as raw words, HTTP as response bodies. It removes MAC
  addresses and runs of 12 hex digits from strings. An interrupted dump writes what it has.

### 4.6 Built-in profiles

The profiles, their fixtures and golden values are in `profiles/`: `solis/s6-hybrid`,
`eastron/sdm630`, `shelly/pro-3em`, `shelly/3em`, `goe/charger-v2`, `tinkerforge/warp3`,
`opendtu/total`. Every built-in profile MUST have a fixture and golden values. A profile
without a real dump has `verified: false`.

## 5. Data pipeline

pvmon balances energy for each meter from its own counters, then sums the meters to site
quantities. Live power is only for display. Stored and reported energy comes from counters, or
from integrated power when a meter has no counter.

### 5.1 Stages

1. **Scheduler** (one per connection): polls its devices in turn. The next poll of a device
   starts one interval after the start of the previous one. Polls never overlap. The injected
   clock gives the poll instant once.
2. **Normaliser:** the profile gives `Sample{device, meter, channel, value, at}`.
3. **Counter tracker:** turns counter readings into energy deltas (5.3).
4. **Integrator:** for meters without a counter, trapezoid rule between two successful polls.
5. **Bucket accumulator:** keeps the open 15-minute bucket of each series. A gauge bucket has
   avg, min, max and covered seconds. An energy bucket has Wh, last counter and flags. It
   writes every 60 s and at the end of the slot, in one transaction with `counter_state`.
6. **Live cache:** the newest value of each channel. A value older than 3 × its device
   interval is `missing`.
7. **Site calculator:** computes live site quantities after a cache change, debounced by 250 ms.
8. **Derive service:** computes periods, site quantities and ratios from buckets on request.

### 5.2 Time

- A slot is 900 s in UTC (`slot = unix_seconds / 900`). Local days, months and years exist
  only on read, with `TZ`. A DST day has 92 or 100 slots.
- All timestamps come from the server clock, never from devices.
- A clock jump of more than 5 min closes the open bucket and is logged once. The next poll is
  a gap poll.
- The clock can move forward more than the machine uptime since the last poll of a device. A
  difference of more than 5 min means that the clock was behind. pvmon then takes the time of
  that poll from the uptime. The
  correction marks no gap and no span. On Linux the uptime includes a suspend.
  A step that `max_power` cannot explain in 25 h is dropped.
- A time before 2020 comes from a clock that was never set. Energy from such a time goes into
  the slot of the poll.
- When the clock goes back while a counter drop waits for confirmation, the 15 min start again.
- After a backwards step, the time since the last reading is unknown. The `max_power` limit
  then allows 25 h. The energy goes into the slot of the poll.
- **Unconfirmed clock** (Linux only). The clock may be wrong when the kernel does not report it as
  synchronised, and one of these is true:
  - the machine booted less than 5 min ago
  - the clock is before the last booked reading

  pvmon then shows readings and books nothing. It stores each
  reading in `pending_poll` with the time since boot.
  - It books them at the first of these events, on a successful or a failed poll:
    - the clock is synchronised
    - the clock jumps past the last booked reading
    - both conditions end
    - 2 h pass
  - Each reading gets the time: now minus the time since the reading.
  - A device with only counter energy drops readings that are still not after the last booked
    reading. It keeps them on a synchronised clock and after 2 h. A device with netting or
    energy from power books all of them.
  - A restart of pvmon keeps the readings. A reboot removes them. Counters keep their energy;
    energy from power only is lost.
  - A reading of other device settings or registers is left out.
- After a restart and before pvmon accepts a reading, it books a held Δ (5.3) that the next
  reading confirms. `max_power` must produce it in 25 h, and the stored value must not be 0. The
  slot of that energy can be wrong.

### 5.3 Counters

pvmon keeps energy per interval (Δ Wh), never lifetime or daily values. A lifetime value is
`carry + Σ wh`.

| Kind | Raw value | Δ per poll |
| --- | --- | --- |
| `lifetime` | monotonic counter | current − previous |
| `daily_reset` | counter that resets itself each day | current − previous; after a reset: current |
| none | power | power × time (trapezoid), flagged `estimated`; `gap` above the outage limit |

**Terms:**

- **Outage limit:** 5 min, or two device intervals when longer.
- **Gap poll:** a poll after at least one failed poll of the device, or after a time in which
  pvmon did not run.
- **Outage:** a gap poll more than the outage limit after the last successful poll. Shorter
  failures and restarts are bridged. After a restart, the last successful poll is `seen`.
- **Counter step:** the resolution or one raw count of an integer register, whichever is
  larger. The resolution is the larger of the profile `resolution` and the precision of the
  type at the current value. For f32 kWh it is 1 Wh up to about 16 384 kWh, then 2 Wh, and 4 Wh
  above 32 768 kWh.

**Rules for `lifetime`:**

- pvmon detects a `u32` overflow.
- A Δ above `max_power` × allowed time + one counter step is **held**. The allowed time is the
  time since the last reading that was not held.
- A held value is checked again on the next poll. When that reading confirms it, it becomes
  the base. On an HTTP endpoint with an `interval`, only a new answer confirms.
- The held Δ is then booked when `max_power` can produce it since the value last changed. This
  time is at most 5 min, plus the endpoint `interval` if there is one. Otherwise no energy is
  booked and the slots get `gap`.
- Energy below one step at the previous reading is counted later.
- A device can restart from a saved value below the last one. When the counter then climbs in
  steps that `max_power` can explain and passes the old value, pvmon books everything since
  the fall.
- When a decrease of more than one counter step persists for 15 min, the meter was
  replaced. pvmon sets a new base,
  books the energy since the first low reading and logs it once.
- A further fall, or a climb that `max_power` cannot explain, starts the 15 min again.
- A return to the old level before the 15 min end is a glitch: nothing is lost.
- A value of 0 must persist for 25 h. Until then the old value stays the base and the slots
  stay open, so its return is a normal step, also after a restart. Exception: when the other counter of a netted meter is confirmed as replaced, a
  counter at 0 for 15 min is replaced with it.
- When a later confirmed jump returns to the counter from before a replacement, nothing was
  replaced: pvmon books what that counter counted in the meantime. The same applies to a jump
  that `max_power` can explain, when the counter never counted after the replacement. A
  restart forgets the counter from before.

**Rules for `daily_reset`:**

- A reset is a data event. Time never triggers it.
- A drop of a member beyond its resolution is **pending** for 15 min. Meanwhile pvmon holds all
  members of the reset group. Held polls book nothing and their slots stay open.
- After 15 min every member books its value since the reset plus a held pre-reset rise, spread
  from the poll before the drop.
- A value above what `max_power` can produce in 25 h is a glitch and is held as a jump.
- The new base of a member is dated to its last change. For a member that still reads 0, that
  is the poll before the drop; otherwise the poll that first read the new value. After a gap,
  it is the release.
- After a gap, pvmon places the reset at its **expected instant**. This is the wall-clock time
  of the last confirmed reset, or where pvmon placed it after a gap. Before the first reset it
  is the `rollover`. It is never before the last reading before the drop. The rest of the old day stays
  open and never becomes 0. A drop that the first poll after a restart
  shows counts as after a gap: the run before can have seen it already.
- A member that keeps its value is logged as stuck and continues normally.
- **Reset without a reading.** The registers reset in a time without a reading in two cases.
  That time is more than 25 h, or an expected reset lies in it. The reset must be at least 1 h
  after the start of that time and 1 h before its end. Within a run, pvmon measures this time with the uptime, including suspend.
  - This applies also when a register shows more than before.
  - Each member books its whole value. Without a visible drop, it does so at the first valid
    reading, unless the value is more than `max_power` can produce in 25 h. With a drop, it
    confirms after 15 min.
  - When all members that show energy read exactly their last values, the device was off and
    nothing is booked. A device that was off, did not reset and counted before the first poll
    looks like a reset: its value is booked twice.
- A drop is a glitch when the value returns to its old level in one reading before
  confirmation. A climb from the low value in steps that `max_power` can explain is not a return. The reset
  stays, and the member books its value since the reset.
- A false reset that lasts more than 15 min ends in an implausible jump. The jump is held and
  becomes the new base without energy when confirmed.
- pvmon never books energy of a daily register before the last confirmed reset. For a member
  that kept its base at the poll before the drop, the limit is that poll until a restart.
  Before the first reset, the limit is the `rollover`.
- pvmon logs once when no reset occurred for 25 h.

**Counter state.** For each input series, `counter_state` holds:

- the last raw value and time
- the last reset of its group
- the `reverse` direction
- the **source**: device ID, unit, block, channel, address or path, type, scale, offset, unit,
  byte and word order
- `seen`: the last poll that read it
- `gap`: the start of the first outage since the raw value changed

These rules apply:

- A state of another direction or source is not used. The connection address is not part of
  the source. A state without a source is used.
- A held `lifetime` reading does not change `seen`.
- The state is written in the same transaction as the buckets.

**Placing a delta.** A delta covers the time since its **base**, the last reading that changed
the value. After a restart, a `lifetime` base starts at `seen`; a `daily_reset` base keeps its
last change. A delta of 0 Wh is booked only since the last booking. Netting books since the
last successful poll.

- pvmon places a delta in proportion to the power of the same block in the direction of the
  counter. It integrates that power per slot and bridges failed polls. An outage is not bridged. When
  the delta differs from the measured energy and no time is unmeasured, the measured slots are
  scaled.
- A shared counter is split by the power of the poll that books it. Each share is placed like
  its counter.
- Every slot of the time gets a row, also with 0 Wh.
- The time can start after the base, for example at a daily reset. Then only the part of the
  first slot after the start counts. At a daily reset the start is the poll before the drop
  and the power up to it is known. Without that value (reset placed in an outage or earlier
  run, or after a restart), the part is proportional to time.

**Power guard.** A bad power reading (4.2) is missing. pvmon logs a warning once while bad
readings last. It also logs a warning for a replaced or jumping counter. Without `max_power` there is
no guard.

**First step after an outage.** Sometimes a counter is unread for longer than the outage
limit plus the endpoint `interval`. pvmon then holds the next higher reading. It books the step when the
reading after it is not lower and not higher than `max_power` permits. Else that reading waits
in the same way. This also applies to a group that was silent for more than 25 h.

**Unmeasured time and spans.** The time before the first power reading of a run, and every
outage, are unmeasured. A **span** is energy with a known amount in a known range of slots, but
with unknown times inside it (`unplaced_energy`).

- The part of a delta that measured power does not explain is one span. It reaches from the
  start of the first to the end of the last unmeasured stretch.
- The whole delta is a span when the measured power shows no flow, or the block has no power.
  Exception: a delta of at most 10 Wh goes into the slot of its poll. The last successful poll
  must be within the outage limit.
- A span that covers at most the outage limit is not needed: the delta is booked in proportion
  to power, or to time without power.
- A span that starts at most one interval before a slot boundary starts at the boundary.
- A span within one slot goes into that bucket. A span over more slots is in no bucket. Its
  slots have rows with the flag `unplaced`.

The outage limit is the only time tolerance. No slot is off by more than 10 Wh because of the
small-delta rule.

**Estimates.**

- For counters, the slots from the start of an outage to the poll that books its delta are
  `estimated`. A delta in one slot is exact and not flagged.
- Without a counter, a time up to the outage limit is bridged with the power of the readings
  around it. The same applies to the first reading after a clean stop, with its own power. A
  stop is clean when the device answered and gave a power value until then.
- A longer time flags the slots `gap`. The first reading after a start also flags its slot
  when the last reading is unknown.
- A backward clock step within the bridged time flags nothing when no poll failed and power
  was read since the start.

### 5.4 Completeness and estimates

- A day of a series is complete when all its slots have energy without `gap`. A day of a site
  quantity is complete when the day of every contributing meter is complete.
- A period holds a span when all slots of the span are in it. The energy counts there. A day
  with a part of a span is incomplete and does not count it. A day that a span covers entirely
  has no value. The month, year or lifetime with the whole span counts it and stays
  incomplete. This also applies to a span dated in the future.
- Consumption, house, grid net and ratios need the same days of all their meters. A day or
  month has no such value when one day has data of one meter but none of another. Years and
  lifetime keep the value and are incomplete. The running day, and the first and last day of a
  replaced meter, do not count for this.
- A slot of a span has no value at bucket level.
- Incomplete periods show `n/m days`, never 0.
- A value with any estimated input (`estimated` flag, integration, shared-counter split) is ≈.

**Changed meters.** A series keeps the role, category and nesting its meter had when pvmon
wrote it. Site totals of the past count it like that, also after the meter was removed,
renamed or changed. A change counts from then on.

- Only site totals keep a removed meter. It is not listed and its series cannot be requested.
  `/api/v1/site` lists removed PV, battery and loadpoints with energy in `past_series`.
- When a configuration is applied, pvmon ends the series of each meter that is not in it and
  forgets its counters. A meter that comes back, or a reused name, starts a new series.
- The grid has one history, also when another meter or device takes over. The time between is
  missing.
- The day of a change can be incomplete.
- The series of a meter includes its former series with the same name and role. This applies
  after a change of category or parent, and when a removed meter comes back.
- A removed meter misses the time from its last reading to its removal.
- A string without the required `parent` in the stored configuration gets it, with a warning.
- `site/pv` includes removed PV meters. `site/soc` uses only configured batteries.
- A removed meter whose series has no stored role does not count.
- `pvmon data reclass` applies the current settings of a meter to its whole history.

### 5.5 Live site quantities

Live quantities use the definitions of section 2 with the newest values. A missing required
meter makes the dependent quantity `missing`. Live values are never stored.

## 6. Grid netting across phases

Many private meters count each phase separately; the utility meter nets all phases first. With
`app` netting, pvmon computes per poll net = Δimport − Δexport and books a positive net as
import and a negative net as export. When the sum of the phases changes direction between two
polls, both are undercounted; the net stays exact.

| `netting` | Meaning |
| --- | --- |
| `meter` (default) | use the counters as they are, for a meter that nets itself |
| `app` | pvmon nets per poll, for a meter that counts each phase separately |

The configuration wins over the profile default. A grid block with only one counter is booked
as with `meter`.

**Input with `app`** (automatic, first that works):

1. **Fine counters** (total counters, or phase counters with `sum`), while their effective
   resolution is ≤ 1 Wh. A net below 2 Wh is held and added to the next polls until it reaches
   2 Wh. A gap poll books everything. A restart loses the held net.
2. **Signed total power:** the signed sum, or the sum of phase powers. Net = power × time,
   integrated as without a counter.

When the counters are too coarse, the device changes to method 2 and logs it once.

**State.**

- With `app`, the device counters are stored as the hidden series `grid_import_raw` and
  `grid_export_raw`, with their own `counter_state` and the rules of 5.3. No site quantity
  uses them and data correction does not change them. They are written in the same transaction
  as the netted buckets.
- When the last successful poll is more than the outage limit back, only the net across that
  time is known. It is booked as a span in its direction, and a span of 0 Wh in the other.
- With method 1, energy of a counter that returns from a replacement is a span from its
  reading before. Raw counter values are never booked.
- A change of `netting` moves the counter to the other series.
- While a netted `lifetime` counter is held, the other counter keeps its base.
- When a held `daily_reset` counter covers an outage, netting waits for it. At a reset without
  an outage, netting continues. Method 1 nets nothing, and the releasing poll books the net of
  the whole time. Method 2 integrates on every poll. It books with the next netted poll, import
  and export apart. Energy that a returning counter books for polls netted from power does not
  count again.
- A failed poll within the outage limit is integrated. An outage or restart drops the integral
  and the counters book that time.
- At start, pvmon continues from the state of the two series that was read last.
- An invalid value of one counter makes pvmon skip both in that poll.

**Netting check.** The data shows which setting a meter needs. pvmon never changes it.

| Observation | Setting |
| --- | --- |
| Σ phase import = total import, and the same for export | `app` |
| both totals are lower than the phase sums by the same amount | `meter` |
| only totals: import and export rise in the same seconds while total power never changed sign | `app` |

## 7. Storage

SQLite (WAL, `synchronous=FULL`, one connection) stores raw data in 15-minute buckets and
master data. All other values are derived.

### 7.1 Schema

The schema is in [internal/database/migrations](internal/database/migrations).

| Table | Holds | Key | Lost if deleted |
| --- | --- | --- | --- |
| `series` | what is recorded: meter, channel, kind, origin, unit, active time, role, category, nesting, hidden | ID; unique meter, channel, start slot | yes |
| `series_source` | what a series is read from (device, profile, version, netting, channel) | series, slot of change | yes |
| `b15_energy` | energy (mWh, ≥ 0), raw counter at bucket end, flags | series, slot | yes |
| `b15_gauge` | average, minimum, maximum, covered seconds | series, slot | yes |
| `unplaced_energy` | spans | series, first and last slot | yes |
| `counter_state` | last counter reading (5.3) | series | yes |
| `pending_poll` | raw readings that wait for a confirmed clock (5.2) | ID | yes |
| `status_event` | status changes as raw codes | device, register, time | yes |
| `carry` | energy of purged time | series | yes |
| `derived_cache` | computed periods | time zone, series, level, period | no |
| `config_object`, `config_setting`, `config_history` | stored configuration and its revisions | per object, key, revision | yes |
| `user`, `session`, `api_token`, `audit_log` | accounts and audit | ID or token hash | yes |
| `meta` | schema version, creation time, purge boundary, import source | key | yes |

- Energy flags: 1 estimated, 2 gap, 4 reset seen, 8 imported, 16 unplaced. An integrated
  bucket has no counter.
- Status register `@connection`: 0 online, 1 offline, 2 stopped, 3 stale, 4 stopped without an
  answer.
- Times in `counter_state` are Unix milliseconds. `reset`, `seen` and `gap` are 0 when none.
- `counter_state.resolution` holds the read direction: -2 reversed, -1 not reversed, else
  unknown. `remainder` is unused.
- `config_history` keeps no copy of the configuration, so that no old secret stays.

### 7.2 Stored values

- Buckets and spans are fixed-point integers in 1/1000 of their unit (mWh, mW, 0.001 %).
  Each write rounds once. Only storage converts. All other values keep full precision.
- Site quantities have no rows.
- Diagnostic channels are live only, unless `devices.<id>.history` lists them.

### 7.3 Derived cache

- Only closed days, months and years are cached. Months build from days, years from months,
  plus the spans that only the month or year holds. Today, the current month and the current
  year are computed on each request.
- A period before the first stored slot has no data, nothing missing, and is not cached.
- A bucket before 2020 that was not imported does not count as the first stored slot. Its
  energy stays in the lifetime total.
- A site quantity counts a meter as 0 before the first data of its series. The grid meter is
  always required. A meter added within a period and without data counts 0 when another meter
  has data; the days stay incomplete. A quantity whose meters did not exist in a period has no
  value and no missing days. Reports count it as 0 for PV and battery.
- A write to a past slot deletes the cache keys of the day, month, year and lifetime in the
  same transaction. A cache write that started before an invalidation is dropped.
- A row is the sum of one series, so a configuration change keeps the cache valid. The key has
  the time zone.
- An hourly job deletes rows of periods that are not over and warms the cache for the day, month and
  year of yesterday.

### 7.4 Retention

- An hourly job deletes whole local days older than `storage.retention` from buckets, spans,
  status events, audit log and cache, one month per transaction.
- Before it deletes, it adds the purged energy of each series to `carry` in the same
  transaction. A span that reaches past the cutoff stays. The newest status change of each
  register before the cutoff stays. `meta.purged_before` records the boundary.
- It deletes only when data of yesterday and of 23–37 days ago exists, so a clock that jumped
  ahead deletes nothing.
- When more than two days are due and no backup is younger than 24 h, it makes a verified
  backup first.
- A month or year that the cutoff splits shows the kept days and is not marked incomplete.
- After a purge, `import-solis` refuses to run.
- It never runs `VACUUM`. Sessions expire by their own lifetime.

### 7.5 Write domains

Only `storage` accesses SQLite. A write outside the domain of the caller gets a typed error.

| Writer | May write | Through |
| --- | --- | --- |
| collector | `b15_gauge`, `b15_energy`, `unplaced_energy`, `counter_state`, `status_event`, `series` (create, close, set the class), `series_source`, `pending_poll` | collector store interface, `livecache` |
| derive service | `derived_cache` | derive store interface |
| retention job | purges of `b15_*`, `unplaced_energy`, `status_event`, `audit_log`, `derived_cache`; `carry`; `meta` | retention store interface |
| config service | `config_*`, `audit_log` | config store interface |
| auth service | `user`, `session`, `api_token`, `audit_log` | auth store interface |
| CLI jobs (app stopped, flock) | everything, only after a verified backup | `storage` and `maintenance` |
| all other components | nothing | read-only interfaces |

- Sums run in SQL with explicit slot bounds. pvmon writes only the rows that changed.

### 7.6 Backups and migrations

- The running server makes a backup (`VACUUM INTO`) every `backup_interval`, counted from the
  newest backup. A backup dated in the future does not count and never causes deletion of the
  new one.
- The name is `pvmon-<UTC YYYYMMDD-hhmmss.mmm>.db`. A backup is written under a temporary name,
  checked with `PRAGMA integrity_check` and deleted when the check fails. Leftover temporary
  files are deleted before the next backup.
- The server keeps the newest `max_backups` and the first backup of each of the last 3 months
  that have backups. It counts and deletes only files with a backup name. Backups of
  migrations and CLI jobs stay until then.
- A backup has the database only, never `secret.key`.
- The database download makes a verified copy in `.pvmon-download/` beside the database and
  removes its name at once. Leftovers are removed at start. Making and sending together can take
  30 min; `app.request_timeout` does not apply. It ends when the client leaves or pvmon stops.
- Migrations are versioned and run after a verified backup. Before a migration, pvmon validates
  the stored configuration; an invalid one leaves the database unchanged. pvmon refuses a
  database that is newer than the binary.

### 7.7 Size and speed

A gauge series needs about 0.85 MB per year and an energy series about 0.8 MB. An uncached
year of a site quantity takes one grouped query; the target is less than 100 ms on a
Raspberry Pi 4.

### 7.8 Import from solis

`pvmon import-solis --db solis.db --map map.yaml` runs while the server is stopped. It opens
the solis database read-only. A database holds at most one import.

- **Energy:** each daily value of a mapped series becomes one bucket in the last slot of its
  local day (`estimated|imported`). That day counts as complete. pvmon skips days from today
  on, days from the first day with own data, and negative values (reported).
- **Lifetime:** the solis total minus the sum of the non-negative daily values becomes `carry`
  before the first imported slot. It is never negative; a total below the sum is reported. The
  energy of the first own day before its start is not in the lifetime total.
- **Months and years:** only daily values are used. A stored solis month or year that differs
  from its daily sum by more than 0.05 kWh is listed. A zero row without daily values is not a
  mismatch.
- The import writes nothing when another meter of the same role and channel was removed or
  renamed and has data.
- **Status:** the status log of mapped keys before the cutoff becomes `status_event`.
- **Map** (template `example/import-solis.map.yaml`): `energy` maps a solis key without level
  suffix (`pv_energy`) to `<meter>/<channel>`. `status` names the device and maps solis status
  keys to status names of its profile. Consumption keys and `grid_energy` are not imported.
- **Order:** check the map, take the lock, migrate, refuse a second import and make a verified
  backup. Then one transaction writes buckets, carry, status and `import_source`, and drops the
  cache.
- **Output:** backup path; per series days, kWh, skipped days and carry; unmapped keys; number
  of status changes; mismatches.

### 7.9 The most valuable core

The core records: buckets, spans, counter states, waiting readings, status events, series and
`carry`. A fault in a view can be corrected later; a fault in a record cannot. The core keeps
these promises while the machine, its disk and its power supply work:

1. Recorded counter energy is the change of the counter. No energy is counted twice. Where it
   cannot be known, section 5.3 names the gap or estimate.
2. Missing data is recorded as missing, never as 0.
3. A recorded past value changes only through a late booking, an import, a data command or
   retention. A configuration change never changes it.
4. Retention keeps the lifetime total of each series.
5. A write is complete or changes nothing. After a failed write, pvmon keeps the data and
   writes it again.
6. A new version keeps every recorded value of a database of a released version.

A power loss loses data that was not written yet. Backups protect against a disk failure.

## 8. Backend architecture and lifecycle

One Go binary is the whole application. It needs only the binary, an optional `config.yaml`
and the data directory. Frontend, API documentation, profiles, PDF fonts, common-password list
and migrations are embedded.

### 8.1 Packages

There is one collector per connection.

### 8.2 Supervision and health

- A supervisor restarts failed components: each collector, the daily job, the backup job, the
  site calculator and the WebSocket hub. Each implements:

  ```go
  Start(ctx context.Context) error // error only for unrecoverable conditions
  Stop() error                      // idempotent, graceful, bounded
  State() health.State              // Healthy | Recovering | Failed
  LastBeat() time.Time              // updated by the component's own loop
  ```

- A restart is Stop, then factory, then Start. A configuration change rebuilds the affected
  collectors in the same way.
- The healthy grace is 5 × the longest device interval of the component; for a collector at
  least 30 s. Restarts are at least one sweep apart. The restart count resets after a restarted
  instance kept beating for the healthy grace.
- A fatal condition raises `ErrHealthFatal` and cancels the root context.
- A collector handles device timeouts, read errors and lost connections itself as
  `Recovering`. A device error is not a component failure and never counts as a restart.
- A failed bucket write is not fatal: the collector
  keeps the data, writes it again and is `recovering` until then.
- A component can restart 3 times. A used-up budget, a stop that takes too long and a failed
  HTTP server or event bus are fatal.
- A component whose start failed is `recovering` until a restart succeeds.
- Device health is one of:
  - `online`
  - `offline`: no successful poll for 3 intervals. Before the first poll after a start, a
    stored poll that far in the future also counts
  - `stale`: the device answers, but a PV counter is unchanged for 2 h. In that time the PV power
    gave at least 2 counter resolutions and at least 20 Wh. An outage or restart starts the 2 h again
  - `unconfigured`
- `GET /health` answers 200 with `ok` or `degraded` (a device offline or a component
  recovering). It answers 503 in these cases:
  - a required part failed
  - the restart budget is exhausted
  - a `critical` meter is offline longer than `status.offline_after`
  - the snapshot is older than 3 sweeps

  It never blocks on a component.

### 8.3 Shutdown and exit codes

SIGINT and SIGTERM stop HTTP, then all components at the same time (collectors flush their
open buckets), then storage. The hard deadline is 30 s.

The exit code is 0 on a signal; 1 on fatal health, startup error, panic or shutdown timeout;
2 on a CLI usage error. The process does not restart itself.

## 9. HTTP API and WebSocket protocol

REST serves models, history, reports and administration. WebSocket serves live values. The API
is under `/api/v1` and documented in `docs/openapi.yaml`. The binary serves Swagger UI at
`/docs/` without login. "Read" endpoints are open when `auth.public_read` is true, else they
need a session or token. The server sends `sw.js` and `manifest.webmanifest` with `no-cache`.

### 9.1 Endpoints

| Method + path | Access | Purpose |
| --- | --- | --- |
| `GET /health` | open | health (8.2) |
| `GET /api/v1/version` | open | `{version, commit, build_date, go}` |
| `GET /api/v1/site` | read | site model |
| `GET /api/v1/energy?series=&level=bucket\|day\|month\|year\|total&from=&to=` | read | energy per period; one grouped query per period. `total` is the lifetime: `from` and `to` are optional and do not limit it; `from` must not be after `to` |
| `GET /api/v1/gauge?series=&from=&to=` | read | 15-minute avg, min, max, cover |
| `GET /api/v1/quality?from=&to=` | read | expected `slots`, and `measured`, `estimated`, `missing` per energy series. Default today. Only closed slots since the first stored slot are expected. A slot with a gap or with energy partly in a span is missing |
| `GET /api/v1/report?from=&to=&compare=&granularity=&format=&lang=` | read | report (section 12). `compare` is `last_year` (default), `previous` or `none` |
| `GET /api/v1/devices`, `GET /api/v1/devices/{id}` | read | devices, state, live channels, profile |
| `GET /api/v1/devices/{id}/status?start=&end=` | read | status changes |
| `GET /api/v1/devices/{id}/status/days?start=&end=` | read | status of each register per local day |
| `GET /api/v1/status?start=&end=` | read | level of every device per local day |
| `GET /api/v1/profiles` | admin | available profiles |
| `GET /api/v1/config`, `GET\|PUT\|DELETE /api/v1/config/{kind}/{id}`, `GET\|PUT /api/v1/config/settings` | admin | stored configuration |
| `PUT /api/v1/config` | admin | several object changes as one revision |
| `POST /api/v1/config/probe` | admin | read a device with draft changes |
| `GET /api/v1/config/export` | admin | configuration as YAML |
| `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me` | open / session | sessions |
| `POST /api/v1/setup` | only while no user exists | create the first admin |
| `GET\|POST /api/v1/users`, `DELETE /api/v1/users/{id}`, `PUT /api/v1/users/{id}/password` | admin | users |
| `GET\|POST /api/v1/tokens`, `DELETE /api/v1/tokens/{id}` | admin | API tokens |
| `GET /api/v1/audit?from=&to=` | admin | audit log |
| `GET /api/v1/logs?after=` | admin | system log |
| `POST /api/v1/backup` | admin, login session | database download (7.6) |

Times are RFC 3339. Day parameters also accept `YYYY-MM-DD` in `TZ`. The limit is 3 660 days at
day level and 10 000 buckets at bucket level.

**Limits.** An `energy` answer has at most 100 000 values (series × periods), else
`range_too_long`. At most 6 `energy`, `gauge` and `report` requests run at once, 3 per client
address. A waiting request gets 429 `rate_limited` after half of `app.request_timeout`. A
`report` request can take 4 × `app.request_timeout`.

**Site:**

```json
{
  "name": "Home", "tz": "Europe/Berlin", "config_rev": 42, "data_since": "2025-03-01",
  "capabilities": { "pv": 2, "battery": 1, "grid": true, "backup": true,
                    "loadpoints": { "wallbox": 2, "heatpump": 0, "heater": 0, "other": 0 } },
  "meters": [ { "id": "battery", "role": "battery", "label": "Battery", "device": "wr1",
                "parent": "site", "capacity_wh": 10000, "series": ["battery/power"] } ],
  "devices": [ { "id": "wr1", "profile": "solis/s6-hybrid", "verified": true, "state": "online" } ],
  "site_series": ["site/pv", "site/consumption", "site/grid_in", "site/grid_out", "site/soc"],
  "past_series": []
}
```

**Energy value:** `{ "period", "wh", "complete", "estimated", "missing_days", "missing" }`.
`missing` lists the incomplete local days (bucket level: the slot). A ratio series has `pct`
instead of `wh`. The series has `unit` (`Wh` or `%`). Numbers have 2 decimals. A period without
data, and a slot of a span, is `null`.

**Gauge:** `{ "series": [ { "name", "unit", "points": [ { "at", "avg", "min", "max", "cover" } ] } ] }`.

- Names are the visible gauge series of the meters, `site/pv` and `site/soc`.
- `site/pv` sums the top-level PV power; min and max are the sums of the extremes.
- `site/soc` is weighted like the live SoC. Both leave out a later added meter before its first
  data.
- A slot is listed only when every part has data. `at` is the slot start.
- Site powers over a day come from `energy?level=bucket` (power = Wh × 4).

**Devices.** The list has `{ id, profile, vendor, models, transport, verified, state,
interval_s, meters, last_poll }`. `last_poll` is `{ at, took_ms, ok }` or `null`. The detail
adds `netting`, `read`, `status` (`name`, `label`) and `blocks` (per meter: `meter`, `label`,
`role`, `block`, `channels[{name, key, unit}]`). The keys are for `/ws`. Addresses and
credentials are never returned.

**Status.**

- `devices/{id}/status` answers `{ events: [ { register, at, code, level, texts } ] }`, newest
  first, at most 5000, then the change of each register active at `start`. With more changes,
  `truncated` is `true` and those entries are absent. The default range is 90 days. Levels and
  texts come from the current profile.
- The register `@connection` has the levels `ok`, `fault` (stale), `offline` and `none` (pvmon
  stopped), and no texts.
- `status` answers `{ devices: [ { id, last: { at, level }, days } ] }`.
- `status/days` answers `{ registers: [ { register, last, days } ] }` for `@connection` and each
  profile status.
- A day is `{ date, level, spans: [ { level, texts, ms } ] }`. `level` is the worst of the day,
  absent before the first known state and for future days. Spans are longest first. A range has
  at most 366 days.
- The generic level is `offline` or `none` from the connection, else the worst status level.

**Auth.**

- `login` `{name, password}` and `setup` `{code, name, password, lang}` answer
  `{ user: { id, name, lang, created_at, last_login } }` (200 / 201) and set the cookie.
- Errors:
  - wrong name or password: 401 `unauthorized`
  - wrong setup code: 403 `forbidden`
  - setup after the first user: 409 `conflict`
  - too many failures: 429 `rate_limited` with `Retry-After`
  - password policy: 422 `validation_failed` (`too_short`, `too_long`, `too_common`)
- `logout` answers 204. `me` is open: `{ user: {id, name, via} | null, setup_required,
  public_read }`, `via` is `session` or `token`.
- `users` answers `{ users }`; `POST {name, password, lang}` answers 201. A password change
  answers 204 and ends that user's sessions. Deleting the last user gives 409.
- `tokens` answers `{ tokens: [ { id, name, scope, created_at, expires_at, last_used } ] }`.
  `POST {name, expires_days}` answers 201 with `token`, shown only once. No `expires_days`, or
  0, means no expiry.
- `backup` `{password}` refuses API tokens. A wrong password gives 403 `wrong_password` and
  counts for the login limit. One download at a time, else 409 `backup_busy`. Audit entry
  `backup_download` or `backup_refused`.

**Logs and audit.**

- `logs` answers `{ entries: [ { time, level, message, … } ], cursor, reset }`, oldest first,
  the newest 5 000 lines since start, at `app.log_level`, kept in memory. With `after=<cursor>`
  it gives later lines. `reset` is true when the answer is all that is kept.
- `audit` takes dates (`to` inclusive, default now; default range 30 days) and answers
  `{ entries: [ { id, at, actor, action, detail } ] }`, newest first, at most 1000. `actor` is
  `user:<name>`, `token:<id>` or `cli`. `detail` has no secrets.

**Configuration.** `kind` is `connection`, `device` or `meter`. A body is the object in file
form (section 3).

- `GET config` answers `{ config_rev, objects: [ { kind, id, locked, body, updated_at,
  updated_by, unreadable } ], settings: { <key>: { value, locked, stored } } }` with all
  objects of the effective configuration. `value` is the effective setting; `stored` shows that
  the database layer sets it.
- `GET` and `PUT config/{kind}/{id}` answer `{ config_rev, object }`. `DELETE` answers 204.
- `GET` and `PUT config/settings` answer `{ config_rev, settings }`. `null` removes a stored
  value.
- `PUT config` takes `{ config_rev, objects: [ { kind, id, body } ] }`. A `null` body deletes.
  An old `config_rev` is a conflict. Unknown fields are refused. The whole is validated.
- `probe` takes `{ objects, device }`, stores nothing and returns normalised values of every
  block. Modbus reads use the connection of the running collector; only an address without a
  collector gets its own. An unreachable device is 200 with `error`.
- Secrets come back as `***`; sending `***` keeps them. A save or probe that changes the
  address of a device needs the secret again. If the secret comes from file or environment, set
  the address there. References are refused. `unreadable` lists secrets to enter again.
- Errors: 404 `not_found`; 409 `locked_by_file`; 409 `conflict`; 422 `validation_failed`.
- `export` gives the configured layers without defaults, secrets masked, references kept.
- `profiles` answers `{ profiles: [ { id, vendor, models, transport, verified, netting,
  blocks: [ { name, role, roles_allowed, category, channels } ] } ] }`.
- A saved change writes the audit action `config_change` with
  `detail.changes[{kind, id, op: put|delete|settings, changed: {path: [old, new]}}]`.

**Report.** The JSON has these fields:

- `from`, `to` (yesterday when `today_excluded`), `granularity`
- `summary`:
  - `days`, `complete_days`
  - `total`, `per_day` in kWh
  - `self_sufficiency_pct`, `self_consumption_pct`, `grid_charge_est_kwh`
  - `sources`, `pv_split`: `solar|battery|grid_est_kwh` and `_pct`
  - `battery_ratio`, `balance_diff_kwh|pct`, `fallback_days`
- `figures`: `id`, `kind`, `better`, `value`, `compared`, `base`, `change`, `change_pct`
- `comparison` or null, `buckets`, `pv_sources`, `batteries`, `loadpoints` or null
- `profile`: `mean_w` per slot of day, `peak_w`, `peak_at`
- `patterns`, `missing_days` (at most 100), `quality` per meter

Quantities that the site does not have are null.
`format=csv` downloads the buckets as `pvmon-report-<from>_<to>.csv`. `format=pdf` downloads an
A4 report in `lang` (`de` or `en`, default `en`).
`docs/openapi.yaml` gives the fields of each part.

### 9.2 Errors

All errors are `{ "error", "code", "message", "details" }`. The codes are stable:
`invalid_param`, `invalid_range`, `range_too_long`, `unknown_series`, `not_found`,
`unauthorized`, `forbidden`, `csrf`, `rate_limited`, `locked_by_file`, `validation_failed`
(with `details[{path, message}]`), `conflict`, `wrong_password`, `backup_busy`, `internal`.

### 9.3 WebSocket `/ws`

A change of this protocol is a breaking change.

```
→ { "type": "subscribe", "keys": ["site/pv.power", "battery/soc"] }
← { "type": "snapshot", "values": { "site/pv.power": { "value": 2410, "unit": "W", "ts": "…" } } }
← { "type": "update", "ts": "…", "values": { "site/pv.power": { "value": 2398 } }, "removed": [] }
← { "type": "device_state", "device": "meter", "state": "offline" }
← { "type": "site_changed", "config_rev": 43 }
← { "type": "status", "device": "wr1", "register": "operating", "code": 4117, "level": "fault" }
→ { "type": "unsubscribe", "keys": ["battery/soc"] }
← { "type": "error", "code": "unknown_keys", "keys": ["foo"] }
→ { "type": "ping" }  ← { "type": "pong" }
```

- Keys are `<meter>/<channel>` and `site/<quantity>.power`, and `site/soc`.
- `value` is a number (2 decimals) or text. `approx: true` marks an estimate. Update entries
  have `value` and `unit`, with the `ts` of the frame.
- The server pushes only changed, subscribed keys, per client, coalesced (about 75 ms).
  `removed` lists keys that became missing.
- Errors keep the connection: `unknown_keys` (at most 128 bytes of a key), `invalid_message`,
  `too_many_keys` (more than 256 per frame).
- The server closes a connection after 1 h, and one that cannot keep up.
- With `public_read: false` the upgrade needs a session cookie or `?token=`. Switching
  `public_read` off closes all connections.
- The Origin host MUST equal the Host header.
- Limits: 256 clients, 64 per address (then close 1013), 1 MiB per message.

## 10. Authentication and security

The only role is `admin`. Everything that changes state needs an admin session or token.

| Topic | Requirement |
| --- | --- |
| Accounts | Several admins. The last one cannot be deleted |
| First admin | While no user exists, setup needs a one-time code (8 characters, Crockford base32) from the startup log, valid until used or restart. Alternative: `pvmon user add` |
| Passwords | Argon2id (19 MiB, 2 iterations, parallelism 1, 16-byte salt, 32-byte key), parameters stored with the hash and upgraded on login. Logins and setup run one at a time. At least 12 characters, not in the common-password list. No composition or rotation rules |
| Sessions | 256-bit random token, stored as SHA-256. Cookie `pvmon_session`, `HttpOnly`, `SameSite=Strict`, `Path=/`, `Secure` over HTTPS (direct or `X-Forwarded-Proto` from a trusted proxy). Logout and password change delete sessions |
| CSRF | `SameSite=Strict` and an Origin or Referer check on every non-GET request, else 403 `csrf`. A request with neither header needs `Authorization: Bearer` |
| Brute force | Per IP (IPv6 per /64; the download also per account): after 5 failures, delay 1 s doubling to 15 min. Same answer for unknown user and wrong password. Failures are logged and audited |
| API tokens | `pvm_<id>_<secret>` (8 and 32 base62 characters), shown once, secret stored as SHA-256, scope `admin`, optional expiry, `last_used`, revocable, sent as Bearer |
| Device secrets | Encrypted with XChaCha20-Poly1305 as `enc:v1:<base64 nonce+ciphertext>`. Key in `data/secret.key` (0600, created at first start), one base64 line or 32 raw bytes. Without the key the secrets must be entered again |
| Audit | logins, logout, setup, configuration, user and token changes, imports, downloads. Kept for `storage.retention` |
| HTTP | The app serves HTTP. External access only behind a TLS reverse proxy. HSTS when served via HTTPS |
| Headers | `Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `X-Frame-Options: DENY` |
| Privacy | No telemetry. No outgoing connections except to configured devices |

With `public_read: true`, anyone on the LAN can read energy data. The origin check does not
prevent DNS rebinding. Internet exposure needs an authenticating reverse proxy or
`public_read: false`.

## 11. Web UI

[UI.md](UI.md) specifies the web UI. The UI builds its structure from
`GET /api/v1/site`; it has no device, register or role list of its own.

## 12. Reports and status

A report computes site quantities from 15-minute buckets. A section appears only when the site
has the capability.

- Days are local dates. `to` is not later than today. A range has at most 3 660 days. A range
  that ends today is reported up to yesterday. Today alone is a 400 error.

| Section | Shown when | Content |
| --- | --- | --- |
| Summary, energy flows | always | PV, consumption, import, export, self-sufficiency, self-consumption |
| Battery | ≥ 1 battery | charge, discharge, grid charging (≈), discharge ÷ charge (never called efficiency); per battery from 2 |
| PV sources | ≥ 2 `pv` meters | share and specific yield (kWh/kWp with `kwp`) |
| Loadpoints | ≥ 1 consumer under the site | energy and PV share per category and loadpoint; House with PV share |
| Load profile | always | mean consumption per 15-minute slot of day; peak = highest mean |
| Comparison | `compare` = `previous` or `last_year` | energy in kWh and %, ratios in points; only matched days |
| Data quality | always | missing days and gaps per meter, estimated shares |
| Method | PDF | data, standard figures, estimates and rules, in step with the code |

**Definitions:**

- Self-sufficiency and self-consumption are as in section 2.
- Grid charging = min(charge, import) per bucket.
- Per bucket: direct grid share = clamp((import − grid charge) / consumption, 0, 1); battery
  share = min(1 − direct grid share, discharge / consumption).
- Grid part of the battery = min(1, Σ grid charge / Σ discharge) over the days of the loadpoint
  section that have 15-minute values.
- Loadpoint PV energy = Σ energy × (1 − direct grid share − grid part × battery share).
- House PV energy = the same sum for the consumption − loadpoint PV energy, kept within 0 and
  House. It has no value when House is not positive.
- A day with gaps uses solar share = clamp(1 − import / consumption, 0, 1) of its daily
  balance. A bucket with gaps or of a span falls back to the daily balance. The report states
  this. These estimates are marked ≈ (CSV columns `_est_kwh`).
- Consumption sources (grid, battery, solar) are capped to the consumption. The rest is the
  "balance difference", never "losses".
- A day counts only with data for every series of the section. Missing days are listed, never 0.
  Battery quotient and balance difference need 28 complete days.

**Formats:** JSON, CSV, PDF. The PDF has summary, flows, patterns and comparison, table and
method page. A one-period report has no charts and table; fewer than 2 complete days have no
patterns; a comparison without a common day is one sentence. The API gives kWh with 3 decimals
and percent with 2; the PDF shows 1. The PDF palette is readable in greyscale.

**Status:**

- Profiles map device codes to `ok`, `notice`, `fault` with texts. The device states `offline`
  and `stale` (a fault) come from pvmon.
- The collector stores a `status_event` only on change, with the raw code. Level and texts come
  from the profile on read. After a restart, an unchanged code stores nothing.
- The connection state is stored in the same way under `@connection`, also `stopped` when pvmon
  stops polling.

## 13. CLI commands

All commands use the same configuration and database. The server holds an exclusive lock.
Commands marked "stopped" refuse to run while it does. Those that write make and verify a
backup first; if it fails, they write nothing and exit with 1.

| Command | Purpose | Server |
| --- | --- | --- |
| `pvmon` / `pvmon serve [-config path]` | run the server | – |
| `pvmon version` | build info | any |
| `pvmon user add <name> [--lang de\|en]` / `user reset-password <name>` / `user list` | admins | stopped |
| `pvmon token create --name n [--expires 90d]` / `token list` / `token revoke <id>` | API tokens | stopped |
| `pvmon config validate` / `config export` | check or print the configuration (database read-only) | any |
| `pvmon profile validate <file>` | check a profile | any |
| `pvmon dump --device id [--count N --interval D] [-o file]` | record a fixture | stopped |
| `pvmon simulate [--setup R1..R7]` | run with fake transports | – |
| `pvmon import-solis --db path --map file` | import history (7.8) | stopped |
| `pvmon data exclude --series meter/channel --from t --to t` | delete data of one series | stopped |
| `pvmon data swap --meter m --from t --to t` | swap `energy_in`/`energy_out`, invert power | stopped |
| `pvmon data reclass --meter m` | apply current role, category and parent to all history; not for the grid | stopped |

- `user add` and `user reset-password` read the password from the first line of stdin and check
  the policy before the backup. `token create` prints the token once.
- Data commands need `--yes` and write an audit entry. `exclude` and `swap` print a
  before/after summary and drop the cache. `reclass` prints the class changes.
- `--from` is included, `--to` is not: a local date or a local time on a quarter hour.
- For a span that crosses the edge of the range, `exclude` deletes it and `swap` refuses.
- Both refuse a `--from` before the end of carried energy, and an edge inside an imported day.

## 14. Operations

| Area | Requirement |
| --- | --- |
| Platforms | linux (amd64, arm64, armv7), darwin (amd64, arm64); multi-arch `scratch` image on ghcr.io (`latest` only for stable tags) |
| Deployment | single binary; Docker Compose templates for TCP and RTU, `restart: unless-stopped`, `TZ` set, `data/` as volume |
| Resources | on a Raspberry Pi 3B+/4: < 60 MB RSS, < 2 % CPU with 5 devices at 5 s, start < 3 s |
| Bus | the scheduler measures the round trip per connection; polls are never skipped silently |
| Response | a closed period < 200 ms cached, < 1 s uncached for a year |
| Durability | a crash loses at most 60 s of the open bucket; counters recover the energy |
| Version | binary, UI and docs share `<tag without v>-<short commit>`, set by ldflags, `dev` without git or tag. `pvmon version`, the startup log and `/api/v1/version` show it. Frontend and Swagger UI get it as `VITE_APP_VERSION` |
| Licence | MIT for code and profiles. Archives and image contain third-party notices. Releases have SBOMs |

## 15. Known limits

These limits are accepted.

- **Reset in the middle of a slot.** Sometimes pvmon did not see the poll before the drop. The
  reset is then in an outage or an earlier run, or pvmon restarted before the confirmation. The
  first slot of the reset booking is then split by time only (`shortcut:` in
  `collector.Shape.after`). When the power changes around the reset, energy can move to the next slot. The total is exact.
- **Outage before a counter returns.** A meter netted from power read 0 for hours. The device is then offline and comes back with its old counters. The energy of that outage is not in the netted series. The raw series hold it.
- **Restart while netted counters read 0.** With power netting, the loss needs two things. A
  restart is in the first 25 h of the zeros, and the zeros last more than 25 h after it. The netted series then miss the time from the first zero until 25 h after the restart, so at most 50 h. Those slots show 0 Wh without a gap flag. The raw series hold the energy when the old counters come back without another restart. At a restart after pvmon accepted the 0, the netted series lose nothing.
- **One lost power channel.** A stop counts as not clean for all power-only meters of a device when one of them lost its power value. The restart then marks a gap for each of them.
- **Restarts in short windows.** A pending daily reset and the held net of netting method 1 are not persisted. A restart before the reset is confirmed, after the new day passed the old value, loses the old value. A restart loses less than 2 Wh of held net.
- **Bridged time across a slot boundary.** pvmon bridges up to the limit of section 5.3. Up to the energy of that time can then be in the adjacent slot. After a restart, pvmon has no earlier power reading. All the energy of the restart then goes into the slots measured after it. At 5 min, this is about 250 Wh at 3 kW. The totals are exact.
- **Restart during a late reset.** After more than 25 h without a reading, pvmon does not persist which members are still unbooked. A restart in the 15 min confirmation books only the difference for a member that shows no drop.
- **Fast climb after a reset.** A new day that reaches the old value in one reading counts as a glitch.
- **Span queries.** `Spans` reads every span of a series before the end of the range. A counter
  without power adds many spans, so this query grows with its history.
- **Built-in fixtures.** The fixtures are based on documentation, not on real dumps. The power
  units of go-e `nrg[11]` and of WARP value ID 74 are not verified.
