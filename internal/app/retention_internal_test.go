package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
	"github.com/dombyte/pvmon/profiles"
)

const retentionYAML = `
storage: { retention: 30d }
devices:
  wr1: { profile: solis/s6-hybrid, address: "tcp://127.0.0.1:502", unit: 1 }
meters:
  pv: { device: wr1, source: pv }
  grid: { device: wr1, source: grid, role: grid }
`

type retentionEnv struct {
	job     *dailyJob
	st      *storage.Storage
	dv      *derive.Service
	ids     map[storage.SeriesKey]int64
	now     time.Time
	backups int
	rows    func(query string) int
	drop    func(t *testing.T, table string)
}

func slotAt(t time.Time) int64 { return t.Unix() / storage.SlotSeconds }

func newRetentionEnv(t *testing.T) *retentionEnv {
	t.Helper()
	ctx := context.Background()
	loc, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	l, err := LoadConfig(config.Source{Data: []byte(retentionYAML)}, profiles.FS())
	require.NoError(t, err)
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "pvmon.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	st, err := storage.New(db, loc)
	require.NoError(t, err)
	e := &retentionEnv{st: st, now: time.Date(2026, 11, 19, 12, 0, 0, 0, loc)}
	clock := clocktest.New(e.now)
	e.dv, err = derive.New(l.Site, st.Read(), st.Derive(), clock, loc)
	require.NoError(t, err)
	e.job = &dailyJob{
		hourly: hourly{clock: clock}, current: func() *Loaded { return l }, st: st, loc: loc,
		backup: func(context.Context) error { e.backups++; return nil }, log: zerolog.Nop(),
	}
	e.rows = func(query string) (n int) {
		require.NoError(t, db.QueryRowContext(ctx, query).Scan(&n))
		return n
	}
	e.drop = func(t *testing.T, table string) {
		t.Helper()
		_, err := db.ExecContext(ctx, `DROP TABLE `+table)
		require.NoError(t, err)
	}
	var defs []storage.SeriesDef
	for _, k := range []storage.SeriesKey{
		{Meter: "pv", Channel: "energy_out"},
		{Meter: "grid", Channel: "energy_in"},
		{Meter: "grid", Channel: "energy_out"},
		{Meter: "pv", Channel: "power"},
	} {
		defs = append(defs, storage.SeriesDef{SeriesKey: k, Kind: 2, Origin: 1, Unit: "Wh"})
	}
	e.ids, err = st.Collector().EnsureSeries(ctx, 0, defs)
	require.NoError(t, err)
	return e
}

func (e *retentionEnv) id(meter, channel string) int64 {
	return e.ids[storage.SeriesKey{Meter: meter, Channel: channel}]
}

// lifetime returns the total of every name the catalogue has.
func (e *retentionEnv) lifetime(t *testing.T) map[string]*float64 {
	t.Helper()
	res, err := e.dv.Energy(context.Background(), e.dv.Names(), derive.LevelTotal, e.now, e.now)
	require.NoError(t, err)
	out := map[string]*float64{}
	for _, r := range res {
		out[r.Name] = r.Values[0].Value.Value
	}
	return out
}

func (e *retentionEnv) flush(t *testing.T, b storage.Batch) {
	t.Helper()
	b.TodayStart = slotAt(e.now.Add(-12 * time.Hour))
	require.NoError(t, e.st.Collector().Flush(context.Background(), b))
}

func (e *retentionEnv) fill(t *testing.T) {
	t.Helper()
	old := slotAt(e.now.AddDate(0, -3, 0))
	cut := slotAt(time.Date(2026, 10, 20, 0, 0, 0, 0, e.now.Location()))
	last := slotAt(e.now.AddDate(0, 0, -1))
	pv, in, out := e.id("pv", "energy_out"), e.id("grid", "energy_in"), e.id("grid", "energy_out")
	e.flush(t, storage.Batch{
		Energy: []storage.EnergyBucket{
			{SeriesID: pv, Slot: old, Wh: 5000},
			{SeriesID: pv, Slot: cut - 1, Wh: 700},
			{SeriesID: pv, Slot: cut, Wh: 11},
			{SeriesID: pv, Slot: last, Wh: 900},
			{SeriesID: in, Slot: old, Wh: 300},
			{SeriesID: in, Slot: last, Wh: 100},
			// A meter that only has old rows of 0 Wh still has a lifetime value.
			{SeriesID: out, Slot: old, Wh: 0},
		},
		Gauges: []storage.GaugeBucket{{SeriesID: e.id("pv", "power"), Slot: old, Cover: 900}},
		Spans: []storage.Span{
			{SeriesID: pv, First: old + 1, Last: old + 9, Wh: 40},
			{SeriesID: pv, First: cut - 4, Last: cut + 4, Wh: 60},
		},
	})
	day := 24 * time.Hour
	at := func(age time.Duration) int64 { return e.now.Add(-age).UnixMilli() }
	require.NoError(t, e.st.Collector().AddStatus(context.Background(), []storage.StatusEvent{
		{Device: "wr1", Register: "a", At: at(90 * day), Code: 1},
		{Device: "wr1", Register: "a", At: at(60 * day), Code: 2},
		{Device: "wr1", Register: "a", At: at(day), Code: 3},
		{Device: "wr1", Register: "b", At: at(90 * day), Code: 1},
	}))
	require.NoError(t, e.st.Auth().AddAudit(context.Background(),
		storage.AuditEntry{At: at(90 * day), Action: "login"}))
}

func TestRetentionKeepsLifetime(t *testing.T) {
	t.Parallel()
	e := newRetentionEnv(t)
	e.fill(t)
	before := e.lifetime(t)
	require.InDelta(t, 6711, *before["pv/energy_out"], 1e-9)
	require.NotNil(t, before["site/consumption"])

	e.job.tick(context.Background())
	require.Equal(t, health.Healthy, e.job.State())
	assert.Equal(t, before, e.lifetime(t))
	assert.Equal(t, 1, e.backups)
	assert.Equal(t, 3, e.rows(`SELECT count(*) FROM b15_energy`))
	assert.Zero(t, e.rows(`SELECT count(*) FROM b15_gauge`))
	assert.Equal(t, 1, e.rows(`SELECT count(*) FROM unplaced_energy`), "the straddling span")
	assert.Equal(t, 3, e.rows(`SELECT count(*) FROM status_event`), "state at the cutoff stays")
	assert.Zero(t, e.rows(`SELECT count(*) FROM audit_log`))
	assert.Equal(t, 1, e.rows(`SELECT count(*) FROM meta WHERE key = 'purged_before'`))

	// A second run changes nothing; a late write to a purged slot is carried by the next.
	e.job.tick(context.Background())
	assert.Equal(t, before, e.lifetime(t))
	assert.Equal(t, 1, e.backups)
	e.flush(t, storage.Batch{Energy: []storage.EnergyBucket{
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(0, -2, 0)), Wh: 1},
	}})
	e.job.tick(context.Background())
	assert.InDelta(t, 6712, *e.lifetime(t)["pv/energy_out"], 1e-9)

	require.ErrorIs(t, e.st.Import().Import(context.Background(), storage.ImportBatch{}),
		storage.ErrPurged)
}

// Without data from yesterday the clock may be wrong: nothing is deleted.
func TestRetentionNeedsRecentData(t *testing.T) {
	t.Parallel()
	e := newRetentionEnv(t)
	e.flush(t, storage.Batch{Energy: []storage.EnergyBucket{
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(0, -3, 0)), Wh: 1},
	}})
	e.job.tick(context.Background())
	assert.Equal(t, 1, e.rows(`SELECT count(*) FROM b15_energy`))
	assert.Zero(t, e.backups)
}

// A clock far ahead writes "yesterday" after one day, but nothing a month before it.
func TestRetentionNeedsAMonthOfHistory(t *testing.T) {
	t.Parallel()
	e := newRetentionEnv(t)
	e.flush(t, storage.Batch{Energy: []storage.EnergyBucket{
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(-2, 0, 0)), Wh: 1},
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(0, 0, -1)), Wh: 1},
	}})
	e.job.tick(context.Background())
	assert.Equal(t, 2, e.rows(`SELECT count(*) FROM b15_energy`))
}

// The purge deletes the buckets of an unset clock too, so they ask for the backup before.
func TestRetentionBacksUpUnsetClockRows(t *testing.T) {
	t.Parallel()
	e := newRetentionEnv(t)
	e.flush(t, storage.Batch{Energy: []storage.EnergyBucket{
		{SeriesID: e.id("pv", "energy_out"), Slot: 1, Wh: 5},
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(0, 0, -30)), Wh: 0},
		{SeriesID: e.id("pv", "energy_out"), Slot: slotAt(e.now.AddDate(0, 0, -1)), Wh: 1},
	}})
	e.job.tick(context.Background())
	assert.Equal(t, 1, e.backups)
	assert.Equal(t, 2, e.rows(`SELECT count(*) FROM b15_energy`))
	assert.InDelta(t, 6, *e.lifetime(t)["pv/energy_out"], 1e-9)
}

// Asuncion skipped midnight on 2023-10-01: the month steps must still advance.
func TestNextMonthAcrossSkippedMidnight(t *testing.T) {
	t.Parallel()
	loc, err := time.LoadLocation("America/Asuncion")
	require.NoError(t, err)
	step := time.Date(2023, 9, 15, 0, 0, 0, 0, loc)
	for _, want := range []time.Month{time.October, time.November, time.December} {
		step = nextMonth(step)
		require.Equal(t, want, step.Month())
	}
}

// A purge that keeps failing asks for a backup every hour; only one a day is written.
func TestBackupBeforePurgeOncePerDay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pvmon.db")
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	l, err := LoadConfig(config.Source{Data: []byte("storage: { path: " + path + " }\n")},
		profiles.FS())
	require.NoError(t, err)
	clock := clocktest.New(time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC))
	r := &runtime{o: ServeOptions{Clock: clock}, backups: make(chan struct{}, 1)}
	r.cur.Store(l)
	for range 3 {
		require.NoError(t, r.backupNow(ctx))
		clock.Advance(time.Hour)
	}
	list, err := database.List(jobBackupSettings(l).Dir)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

// A stored or file value below the minimum does not delete more than the minimum.
func TestRetentionKeepsAtLeastTheMinimum(t *testing.T) {
	t.Parallel()
	e := newRetentionEnv(t)
	e.job.minKeep = config.MinRetention
	old := slotAt(e.now.AddDate(0, 0, -100))
	grid := e.id("grid", "energy_in")
	e.flush(t, storage.Batch{Energy: []storage.EnergyBucket{
		{SeriesID: grid, Slot: old, Wh: 1},
		{SeriesID: grid, Slot: slotAt(e.now.AddDate(0, 0, -1)), Wh: 1},
	}})
	e.job.tick(context.Background())
	assert.Equal(t, 1, e.rows(fmt.Sprintf(
		"SELECT count(*) FROM b15_energy WHERE slot=%d", old)))

	for value, ok := range map[string]bool{"10d": false, "1y": true, "x": true} {
		err := checkRetention(map[string]any{"storage.retention": value})
		assert.Equal(t, ok, err == nil, value)
	}
}
