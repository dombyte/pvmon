# Agent instructions

The rules for work on the pvmon code. Read the other documents when the task needs them:

| File | Content |
| --- | --- |
| [SPEC.md](SPEC.md) | behaviour and design of the backend |
| [UI.md](UI.md) | behaviour and design of the web UI |

- **MUST** means required. A MUST deviation is valid only when section 12 lists it.
- **SHOULD** means required unless a written reason exists. **MAY** means optional.
- When the code and a document disagree, fix one of them in the same change. For behaviour,
  SPEC.md and UI.md win. For code rules, this file wins.
- Write documentation and comments in ASD-STE100 Simplified Technical English. A procedural
  sentence has at most 20 words, a descriptive one at most 25. No filler. Check each technical
  statement against the code. Only the German translation file of the UI is German.

## 1. Overview

One Go binary is the whole application. `go:embed` puts the frontend, Swagger UI, profiles,
PDF fonts, password list and migrations into it. The code never reads embedded files from disk.

## 2. Commands

```bash
make check                                  # all checks (./scripts/pre-commit.sh)
golangci-lint fmt --config .golangci.yml
golangci-lint run --config .golangci.yml
go test -race ./...
go test -race -tags integration ./...       # real devices, never in CI
make sim | sim-rand                         # full simulation, fixed | random seed
make fuzz | bench                           # core only
go test -tags simulation -run ProfileSimulation ./internal/collector -profile=<id or file>
go tool mockery                             # regenerate mocks
make all                                    # assets and binary; `make build` needs the assets
make docs | e2e | e2e-update | license-update
go run ./cmd [-config <path>]               # server
go run ./cmd simulate --setup R3            # fake devices for UI work
cd frontend && npm run typecheck && npm run lint && npm run knip && npm test
```

SPEC.md section 13 gives the subcommands.

- Run `make check` before every merge. CI does not run the collector simulation.
- `.golangci.yml` gives the lint and size rules. Do not relax it without a deviation.
- Pin tool versions, the same locally and in CI. `go.mod` gives the Go version. Go tools are
  `tool` directives. golangci-lint and goreleaser are prebuilt binaries, never Go modules.
- `renovate.json` MUST track every pinned version. A change that adds a pin extends it.
- Licenses: run `make license-update` after a dependency or license change, and commit
  `LICENSES/THIRD_PARTY_NOTICES.md`. Add the text of copied third-party code to `LICENSES/` and
  to `scripts/licenses.mjs`.
- Docs site grammars: check the license before you add one to `grammars.mjs` (some are GPL).
- Release: push a tag `vX.Y.Z` on `main`. `release.yml` checks and publishes.

## 3. Structure

```
cmd/                 main.go and one file per subcommand
internal/
  app/               composition root
  buildinfo/         version information
  config/            configuration layers and validation
  configstore/       stored configuration and secrets
  site/              site model, series, capabilities
  profile/           device profiles: schema, loader, decoder
  transport/         modbus/ and http/ clients
  collector/         polling, counters, netting, buckets
  livecache/         newest value per channel
  sitecalc/          live site quantities
  derive/            periods, site quantities, ratios, cache
  eventbus/          typed events, non-blocking publish
  health/            supervisor
  storage/           only SQLite owner
  database/          migrations, backups
  auth/              users, sessions, tokens
  report/            report model, CSV, PDF
  service/           read services for HTTP
  ws/                WebSocket protocol
  http/              handler/ middleware/ router/ server/
  maintenance/       CLI jobs
  simulate/          fake household
  logging/  util/    logger; math, Clock
  <pkg>/mocks/       generated, never edit
profiles/<vendor>/   built-in profiles, fixtures, golden values
frontend/            Vue UI
docs/                OpenAPI, Swagger UI, documentation site
example/             compose and config templates
```

- Go code is in `internal/`, at most 3 levels deep, except `cmd/` and the embed files. A `pkg/` directory needs the
  maintainer's confirmation.
- `config` imports no domain package. Domain rules are `config.Rule`s from
  `app.ConfigRules()`. `app` maps config sections onto the `Settings` of each package.
- HTTP handlers have no business logic and call `service`. Middleware is not mixed with
  handlers. All routes are in `router/router.go`.
- Only `derive` turns buckets into periods and site quantities. Its pure period math has its
  own files, without I/O, clock or logging.
- Everything vendor-specific is profile YAML, never Go (SPEC.md section 4).

## 4. Architecture

**Dependency injection (MUST).** Every dependency comes in through the constructor. It is a small interface that the consumer declares. Shared interfaces are the exception. Methods do not create dependencies. `internal/app` is the only composition root (`Create*` factories). Only `app` and `cmd` import `config`.

**Required dependencies.**

- Constructors check them with `util.RequireAll`. A nil dependency returns `util.DependencyError` and fails startup.
- There are no optional components behind `if x != nil`. A switchable feature is a separate component or subcommand.
- Missing *data* gives an explicit typed answer (`missing`, `complete: false`).
- Functional options MAY carry 3 or more optional settings. They never carry dependencies.

**No global state.** There are no package-level loggers, singletons, caches or lookup maps. These items are allowed:

- `Err…` sentinels
- compiled `regexp`s
- read-only `//go:embed` file systems
- the linker-set build info in `cmd/main.go`

**Dependency direction.** Dependencies flow down only: `router → handler → service → storage
(read interface) / livecache`. Background components (collectors, sitecalc, ws hub) never
reference each other. They meet only through the live cache, the event bus and the health
supervisor. `derive` runs on request.

| Package | May import from `internal/` (and notable modules) |
|---|---|
| collector | transport (interfaces, transport/modbus), profile, site, livecache, eventbus, health (Reporter), storage types, util |
| transport/* | util; grid-x/modbus (modbus only); no config or health |
| profile | yaml |
| site | profile |
| livecache | eventbus, util |
| sitecalc | livecache, site, profile, eventbus, health (Reporter), util |
| derive | site, profile, storage types, util |
| storage | util |
| database | modernc sqlite |
| configstore | storage types, util, x/crypto |
| auth | storage types, util, x/crypto |
| health | util |
| ws | eventbus, livecache, site, health (Reporter), util |
| service | storage (read interfaces), derive (read interface), health, site, profile, report, util |
| handler | service, auth (interfaces), configstore (types), buildinfo, util, report (+ renderers) |
| http/middleware | auth |
| report | none (renderers: report, util) |
| maintenance | storage, site, profile, util |
| config | koanf, yaml (only imported by cmd and app) |
| buildinfo | stdlib |
| simulate | profile, site, collector (Source, Transport), util |
| app | everything, incl. frontend/docs/profiles embed packages |

"Storage types" means the interfaces, DTOs and sentinels in `storage/interfaces.go`. No package imports `*storage.Storage`.

These imports are forbidden:

- collector ↔ collector
- collector ↔ derive
- handler → storage or transport
- livecache → ws
- any package → `cmd` or `app`

Every interface has a mockery mock.

## 5. Write domains

Only `storage` accesses SQLite and it enforces the write domains (SPEC.md section 7.5). A
writer MUST NOT write outside its domain.

### 5.1 Most valuable core

The core is the code that records (SPEC.md section 7.9). It runs between a device register and a commit to a record table, changes or deletes recorded rows, or decides which series exist:

- `internal/`: `transport`, `profile`, `collector`, `site`, `storage`, `database`, `maintenance`, `util`, `config`, `health`
- `profiles/`
- `internal/app/`: `config.go`, `runtime.go`, `serve.go`, `sources.go`, `transport.go`, `retention.go`, `backup.go`, `job.go`, `location.go`
- `cmd/`: `data.go`, `reclass.go`, `importsolis.go`

`derive`, `report`, `service`, `http`, `ws`, `sitecalc`, `livecache`, `eventbus`, `auth`, `configstore` and the frontend are not core: they only show or configure.

These rules apply to a change of the core, in addition to all other rules:

- It MUST have its own commit, without changes outside the core that it does not need.
- A change of behaviour MUST change SPEC.md first.
- A bug fix MUST have a test that fails without it.
- It MUST NOT edit a migration that exists. A new migration adds its hash to `released_internal_test.go` and, when it adds a table, a record to that test.
- Every statement MUST have a test (`scripts/core-coverage.sh`). Never discard an error or add `//nolint` to reach that.
- Do not delete or weaken a test of the core. Change an expected value only together with the SPEC.md change that explains it.
- Before the merge, MUST run: `make check`, `PVMON_SIM=full make sim`, `make sim-rand`, `make fuzz`. Compare `make bench` with the result of `main`.
- It goes through a pull request with a second review. The maintainer does not commit it to `main` directly.

A new core file or package goes into this list and into `scripts/core-coverage.sh` in the same change.

## 6. Lifecycle and concurrency

SPEC.md section 8.2 gives the supervisor and the component contract.

- Every goroutine has an owner that starts, stops and waits for it.
- Waiting loops use the injected `util.Clock`.
- Every channel documents its owner (the sender closes it) and its behaviour when full.
- A component beats from its loop, not only after work, also while in backoff.
- Only a `health.Factory` builds a component. It gets its `health.Reporter` in the constructor.
- A component has no `Restart()` method and never restarts another one.
- `log.Fatal` and `os.Exit` are allowed only in `main`.

## 7. Code rules

**Errors**

- Wrap errors with `%w` and a package prefix (`storage: upsert bucket %d: %w`).
- Use sentinels for branching. Use `…Error` types when callers need data.
- Never swallow an error. `_ = f()` needs a `//nolint` with a reason. For `_ = x.Close()` a comment with the reason is sufficient, because `errcheck` does not flag `Close`.
- Log an error once, where the code handles it.
- No panic.

**Logging**

- Use the injected zerolog logger.
- Scope the logger with `component`, and with `device` where it applies. Use context fields, not formatted strings.
- Use `debug` per cycle, `info` for lifecycle, `warn` for recovered failures and `error` when someone must act.
- Never log secrets, serials or tokens.

**Style**

- Use gofumpt and goimports (prefix `github.com/dombyte/pvmon`).
- Lines have at most 100 characters. Functions have at most 40 lines and 40 statements. Cyclomatic complexity is below 8. A function has at most 5 parameters. Magic numbers are not allowed. golangci-lint enforces all of this. Do not relax `.golangci.yml` without a deviation in section 12.
- Use stdlib naming: `ID`, `URL`, one-letter receivers, verb + noun for function names.
- Doc comments on packages and exported types are MUST. Doc comments on exported functions are SHOULD. Inline comments explain *why*.

**Project rules**

- I/O functions take the caller's `ctx`. Below `cmd` and `app` there is no `context.Background()`. SQL uses the `…Context` variants. Every outgoing call has a timeout.
- Dangerous behaviour belongs in CLI jobs, never in config toggles.
- The code MUST NOT access devices from the HTTP path. Only collectors talk to devices. The setup probe (`POST /api/v1/config/probe`) goes through the collector of that connection, never through a second client on the same bus.
- The code MUST NOT call `time.Now()` in the pipeline. Capture the poll instant once from the injected `util.Clock`. Derive everything else from it. All timestamps are server time, never device time (SPEC.md section 5.2).
- The code MUST NOT write to devices. pvmon is read-only.
- The code MUST NOT add locks on top of the Modbus library. The per-address FIFO queue serialises requests. Lock only state that you own.
- The code MUST NOT contain EMS logic, costs, savings, metrics export or telemetry (SPEC.md section 1).

## 8. Frontend rules

- Never flip signs. Show what the API delivers.
- No hard-coded device, register or role list. Derive it from `GET /api/v1/site`.
- Format numbers and dates only through the formatter module.
- Use colours only from Graphite tokens. A rounded container never gets a coloured border.
- Icons come only from `@lucide/vue`. Live data comes only from `useSubscription(keys)`.
- No external fonts or CDNs.

## 9. Testing

Unit tests use no network, no real clock and no sleeps. Tests are table-driven with testify.

The OpenAPI contract test compares only routes and paths. Change `docs/openapi.yaml` and
`docs/site` together with the behaviour.

Rules for tests:

- Use `t.Parallel()` where possible. Always run tests with `-race`. Use testify `require` and
  `assert`.
- Use `util/clocktest` to drive polling, debounce, backoff, graces, rollover and retention.
- Put real-device tests behind the build tag `integration`. CI never runs them.
- New code MUST come with tests. A bug fix MUST come with a regression test.
- Every built-in profile ships a fixture (`pvmon dump` or documentation-based) and golden values. CI decodes the fixture and compares the result. A profile without a real dump keeps `verified: false`.
- Counter, netting and replay tests cover midnight, DST (`Europe/Berlin`), outages, `u32` overflow, glitches, meter replacement and daily resets incl. reset groups.
- Reference setups R1–R7 run as replay tests (site quantities, `/api/v1/site`, reports).
- Storage tests cover write-domain guards, cache invalidation on past writes, retention with carry and migrations.
- HTTP tests use `httptest` and the mockery service mocks.
- Frontend: Vitest covers `layout()` (all capability combinations, desktop and phone width), balance bars and formatters. Playwright covers screenshots and axe per page.

Manual checks need private data. CI does not run them:

- **Replay of a real recording against the solis database** (`Gate1` test):
  1. Record a dump that starts before one midnight and ends after the next: `pvmon dump --device wr1 --count <n> --interval 10s -o solis.fixture.json`.
  2. Create the expected values from the solis database: `scripts/gate1-expected.sh <solis.db> <day> > expected.json`.
  3. Put both files in one directory.
  4. Run `PVMON_GATE1_DIR=<dir> go test -run Gate1 ./internal/collector`.
  5. The tolerance is ±0.01 kWh, unless `expected.json` gives a coarser one.
- **Import:** run `import-solis` on a real solis database. Compare each month, year and lifetime total.

**Required to pass:**

- Coverage > 90 % per Go package (`app` through a startup test; `cmd` only its core files), 100 % for the core (5.1).
- golangci-lint with the rule set in `.golangci.yml` (taken over from solis; limits in section 7).
- `deadcode`, `govulncheck`, `vue-tsc`, ESLint and knip.
- i18n key check and bundle budget.
- Mock drift check: the mockery output MUST match the committed mocks.

## 10. Dependencies

- Use the standard library first. Ask before you add a dependency.
- A dependency MUST be actively maintained.
- The commit of a new one gives the reason and the stdlib alternative.

## 11. Git

- Work on a branch named `type/description` and open a pull request. CI MUST be green before the merge. The maintainer MAY commit to `main` directly after `make check`, but not a change of the core (5.1).
- Use regular merges. Use squash or rebase only on request.
- Several small changes MAY share one batch pull request.
- Commit subjects (MUST) use the format `<type>(<scope>)!: <imperative lowercase subject>`. The changelog is built from the subjects.
- Allowed types: `feat`, `fix`, `perf`, `refactor`, `docs`, `chore`, `build`, `ci`, `test`, `style`. Use `<type>(deps)` for dependency bumps.
- Allowed scopes: `ui`, `api`, `ws`, `auth`, `health`, `collector`, `transport`, `profile`,
  `site`, `derive`, `storage`, `config`, `report`, `cli`, `docker`, `release`, `ci`, `deps`,
  `docs`. For a profile change, name the profile ID.
- Add `!` when the change breaks upgrading users (API or WS protocol, config keys, migration
  paths, channel names, runtime requirements).

## 12. Deviations

- Section 9, no network, real clock or sleeps: `TestReportsGetMoreTime` in `internal/http/server` uses all three. The time limits of `net/http` take no injected clock.
- Section 9, no real clock: `TestRealClockMachine` in `internal/util` reads the machine clock. Only the real clock has this code.
