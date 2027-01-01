package storage

import (
	"context"
	"database/sql"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seeded has the series 1..3 of meter "m" and one row in every table the faults touch.
func seeded(t *testing.T) (*Storage, *sql.DB) {
	t.Helper()
	s, db := newStorage(t)
	_, err := db.ExecContext(context.Background(), `
		INSERT INTO series(id, meter_id, channel, kind, origin, hidden, unit, active_from)
		VALUES (1,'m','energy_in',2,1,0,'Wh',0), (2,'m','energy_out',2,1,0,'Wh',0),
			(3,'m','power',1,1,0,'W',0);
		INSERT INTO b15_energy(series_id, slot, wh, counter, flags) VALUES (1,100,1,NULL,0);
		INSERT INTO b15_gauge(series_id, slot, avg, min, max, cover) VALUES (3,100,1,1,1,900);
		INSERT INTO unplaced_energy(series_id, first, last, wh) VALUES (1,90,100,1);
		INSERT INTO counter_state(series_id, raw, at) VALUES (1,1,1);
		INSERT INTO status_event(device_id, register, at, code) VALUES ('d','r',5,1);
		INSERT INTO carry(key, wh, before_slot) VALUES ('2', 0, 0);
		INSERT INTO derived_cache(key, config_rev, value) VALUES ('UTC|m/energy_in|day|1970-01-02',0,'{}');
		INSERT INTO audit_log(at, action) VALUES (1,'x');
		INSERT INTO config_object(kind, id, body, updated_at) VALUES ('meter','m','{}',1);
		INSERT INTO config_setting(key, value) VALUES ('k','1');
		INSERT INTO user(id, name, pw_hash, created_at) VALUES (1,'a','h',1), (2,'b','h',1);
		INSERT INTO session(token_hash, user_id, created_at, last_seen) VALUES (x'01',1,1,1);
		INSERT INTO api_token(id, secret_hash, name, scope, created_at) VALUES ('t',x'01','n','s',1)`)
	require.NoError(t, err)
	return s, db
}

func drop(table string) string { return `DROP TABLE ` + table }

// fail makes every insert, update or delete on table fail.
func fail(verb, table string) string {
	return `CREATE TRIGGER boom_` + verb + table + ` BEFORE ` + verb + ` ON ` + table +
		` BEGIN SELECT RAISE(ABORT, 'boom'); END`
}

// view replaces a table by a fixed result, for values that no column would take.
func view(table, columns, query string) string {
	return `DROP TABLE ` + table + `; CREATE VIEW ` + table + `(` + columns + `) AS ` + query
}

// broken replaces b15_energy: reading the flags of series 2 fails, after series 1 is read.
const broken = `DROP TABLE b15_energy; CREATE TABLE b15_energy (series_id INTEGER, slot INTEGER,
	wh INTEGER, PRIMARY KEY (series_id, slot)) WITHOUT ROWID;
	INSERT INTO b15_energy(series_id, slot, wh) VALUES (1,100,1), (2,100,1);
	ALTER TABLE b15_energy ADD COLUMN flags INTEGER GENERATED ALWAYS AS (CASE series_id
	WHEN 2 THEN abs(-9223372036854775807 - 1) ELSE 0 END) VIRTUAL`

type fault struct {
	name  string
	setup string
	call  func(ctx context.Context, s *Storage) error
	want  string
}

func run(t *testing.T, faults []fault) {
	t.Helper()
	for _, f := range faults {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			s, db := seeded(t)
			if f.setup != "" {
				_, err := db.ExecContext(ctx, f.setup)
				require.NoError(t, err)
			}
			require.ErrorContains(t, f.call(ctx, s), f.want)
		})
	}
}

func second[T any](_ T, err error) error { return err }

func third[A, B any](_ A, _ B, err error) error { return err }

func TestAuthFaults(t *testing.T) {
	t.Parallel()
	entry := AuditEntry{At: 1, Action: "a"}
	login := LoginRecord{
		UserID: 1, At: 2, Verified: "h", Session: Session{TokenHash: []byte{2}, UserID: 1},
	}
	count := func(ctx context.Context, s *Storage) error { return second(s.Auth().CountUsers(ctx)) }
	create := func(ctx context.Context, s *Storage) error {
		return second(s.Auth().CreateUser(ctx, User{Name: "c"}, false, entry))
	}
	users := func(ctx context.Context, s *Storage) error { return second(s.Auth().Users(ctx)) }
	del := func(ctx context.Context, s *Storage) error { return s.Auth().DeleteUser(ctx, 1, entry) }
	pw := func(ctx context.Context, s *Storage) error {
		return s.Auth().SetPassword(ctx, 1, "n", entry)
	}
	record := func(ctx context.Context, s *Storage) error { return s.Auth().RecordLogin(ctx, login) }
	token := func(ctx context.Context, s *Storage) error {
		return s.Auth().CreateToken(ctx, APIToken{ID: "u", SecretHash: []byte{1}}, entry)
	}
	tokens := func(ctx context.Context, s *Storage) error { return second(s.Auth().Tokens(ctx)) }
	delToken := func(ctx context.Context, s *Storage) error {
		return s.Auth().DeleteToken(ctx, "t", entry)
	}
	audit := func(ctx context.Context, s *Storage) error {
		return second(s.Auth().AuditLog(ctx, 0, 10, 10))
	}
	badUser := view("user", "id, name, pw_hash, lang, created_at, last_login",
		`SELECT 1, 'a', 'h', 'de', 'x', 0`)
	badToken := view("api_token",
		"id, secret_hash, name, scope, user_id, created_at, expires_at, last_used",
		`SELECT 't', x'01', 'n', 's', 1, 'x', 0, 0`)
	run(t, []fault{
		{"count", drop("user"), count, "count users"},
		{"check user", drop("user"), create, "check user"},
		{"create user", fail("INSERT", "user"), create, "create user"},
		{"users", drop("user"), users, "users"},
		{"scan users", badUser, users, "scan user"},
		{"user by id", badUser, func(ctx context.Context, s *Storage) error {
			return second(s.Auth().UserByID(ctx, 1))
		}, "scan user"},
		{"delete user count", drop("user"), del, "count users"},
		{"delete user", fail("DELETE", "user"), del, "delete user"},
		{"set password", fail("UPDATE", "user"), pw, "set password"},
		{"end sessions", fail("DELETE", "session"), pw, "delete sessions"},
		{"last login", fail("UPDATE", "user"), record, "record login"},
		{"new session", fail("INSERT", "session"), record, "create session"},
		{"session", drop("session"), func(ctx context.Context, s *Storage) error {
			return second(s.Auth().Session(ctx, []byte{1}))
		}, "storage: session"},
		{"touch session", fail("UPDATE", "session"), func(ctx context.Context, s *Storage) error {
			return s.Auth().TouchSession(ctx, []byte{1}, 2)
		}, "touch session"},
		{"logout", fail("DELETE", "session"), func(ctx context.Context, s *Storage) error {
			return s.Auth().DeleteSession(ctx, []byte{1}, entry)
		}, "delete session"},
		{"purge sessions", drop("session"), func(ctx context.Context, s *Storage) error {
			return s.Auth().PurgeSessions(ctx, 5, 5)
		}, "purge sessions"},
		{"check token", drop("api_token"), token, "check token"},
		{"create token", fail("INSERT", "api_token"), token, "create token"},
		{"tokens", drop("api_token"), tokens, "tokens"},
		{"scan token", badToken, tokens, "scan token"},
		{"delete token", fail("DELETE", "api_token"), delToken, "delete token"},
		{"touch token", fail("UPDATE", "api_token"), func(ctx context.Context, s *Storage) error {
			return s.Auth().TouchToken(ctx, "t", 2)
		}, "touch token"},
		{"audit log", drop("audit_log"), audit, "audit log"},
		{"scan audit", view("audit_log", "id, at, actor, action, detail",
			`SELECT 'x', 1, '', 'a', ''`), audit, "scan audit"},
	})
}

func TestCollectorFaults(t *testing.T) {
	t.Parallel()
	ensure := func(ctx context.Context, s *Storage) error {
		return second(s.Collector().EnsureSeries(ctx, 1, []SeriesDef{
			{SeriesKey: SeriesKey{"m", "new"}},
		}))
	}
	states := func(ctx context.Context, s *Storage) error {
		return second(s.Collector().CounterStates(ctx, []int64{1}))
	}
	flush := func(b Batch) func(context.Context, *Storage) error {
		return func(ctx context.Context, s *Storage) error { return s.Collector().Flush(ctx, b) }
	}
	energy := Batch{Energy: []EnergyBucket{{SeriesID: 1, Slot: 101, Wh: 1}}}
	gauge := Batch{Gauges: []GaugeBucket{{SeriesID: 3, Slot: 101}}}
	span := Batch{Spans: []Span{{SeriesID: 1, First: 1, Last: 2, Wh: 1}}}
	counter := Batch{Counters: []CounterState{{SeriesID: 1, At: 2}}}
	past := Batch{Energy: energy.Energy, TodayStart: 1000}
	last := func(ctx context.Context, s *Storage) error {
		return second(s.Collector().LastStatus(ctx, "d"))
	}
	run(t, []fault{
		{"find series", drop("series"), ensure, "find series"},
		{"create series", fail("INSERT", "series"), ensure, "create series"},
		{"counter states", drop("counter_state"), states, "counter states"},
		{"scan counter", `UPDATE counter_state SET at='x'`, states, "scan counter state"},
		{"prepare", drop("b15_gauge"), flush(gauge), "prepare"},
		{"upsert gauge", fail("INSERT", "b15_gauge"), flush(gauge), "upsert gauge"},
		{"upsert energy", fail("INSERT", "b15_energy"), flush(energy), "upsert energy"},
		{"unstorable counter", "", flush(Batch{Energy: []EnergyBucket{
			{SeriesID: 1, Counter: ptr(math.NaN())},
		}}), "storage: counter 1/0"},
		{
			"unstorable span", "", flush(Batch{Spans: []Span{{SeriesID: 1, Wh: math.Inf(1)}}}),
			"storage: span 1/0",
		},
		{"add span", fail("INSERT", "unplaced_energy"), flush(span), "add span"},
		{"save counter", fail("INSERT", "counter_state"), flush(counter), "save counter"},
		{"invalidate", drop("derived_cache"), flush(past), "invalidate"},
		{"add status", drop("status_event"), func(ctx context.Context, s *Storage) error {
			return s.Collector().AddStatus(ctx, []StatusEvent{{Device: "d", Register: "r"}})
		}, "add status"},
		{"last status", drop("status_event"), last, "last status"},
		{"scan status", `UPDATE status_event SET code='x'`, last, "scan status"},
	})
}

func TestReadFaults(t *testing.T) {
	t.Parallel()
	ids := []int64{1, 2}
	energy := func(ctx context.Context, s *Storage) error {
		return second(s.Read().EnergyBuckets(ctx, 1, 0, 1000))
	}
	gauges := func(ctx context.Context, s *Storage) error {
		return second(s.Read().GaugeBuckets(ctx, 3, 0, 1000))
	}
	sum := func(ctx context.Context, s *Storage) error {
		return second(s.Read().SumEnergyMany(ctx, ids, 0, 1000, 1000))
	}
	slots := func(ctx context.Context, s *Storage) error {
		return second(s.Read().CountSlots(ctx, ids, 0, 1000))
	}
	spans := func(ctx context.Context, s *Storage) error {
		return second(s.Read().Spans(ctx, ids, 0, 1000))
	}
	carry := func(ctx context.Context, s *Storage) error { return second(s.Read().Carry(ctx, ids)) }
	events := func(ctx context.Context, s *Storage) error {
		return second(s.Read().StatusEvents(ctx, "d", 0, 10, 10))
	}
	before := func(ctx context.Context, s *Storage) error {
		return second(s.Read().StatusEvents(ctx, "d", 10, 20, 10))
	}
	each := func(ctx context.Context, s *Storage) error {
		return s.Read().EachStatus(ctx, "d", 0, 10, func(StatusEvent) {})
	}
	run(t, []fault{
		{"energy", drop("b15_energy"), energy, "energy buckets"},
		{"scan energy", `UPDATE b15_energy SET wh='x'`, energy, "scan energy"},
		{"gauges", drop("b15_gauge"), gauges, "gauge buckets"},
		{"scan gauge", `UPDATE b15_gauge SET avg='x'`, gauges, "scan gauge"},
		{"series id", drop("series"), func(ctx context.Context, s *Storage) error {
			return second(s.Collector().SeriesID(ctx, SeriesKey{"m", "power"}))
		}, "series id"},
		{"active from", "", func(ctx context.Context, s *Storage) error {
			return second(s.Read().ActiveFrom(ctx, []int64{99}))
		}, "active_from"},
		{"first slot", drop("series"), func(ctx context.Context, s *Storage) error {
			return third(s.Read().FirstSlot(ctx))
		}, "first slot"},
		{"sum", drop("b15_energy"), sum, "sum energy many"},
		{"scan sum", `UPDATE b15_energy SET wh=1.5`, sum, "scan energy sum"},
		{"sum fails midway", broken, sum, "storage: rows"},
		{"slots", drop("b15_energy"), slots, "count slots"},
		{"slots fail midway", broken, slots, "storage: rows"},
		{"spans", drop("unplaced_energy"), spans, "spans"},
		{"scan spans", `UPDATE unplaced_energy SET wh='x'`, spans, "scan span"},
		{"carry", drop("carry"), carry, "carry"},
		{"scan carry", `UPDATE carry SET wh='x'`, carry, "scan carry"},
		{"status", drop("status_event"), events, "status events"},
		{"scan status", `UPDATE status_event SET code='x'`, events, "scan status"},
		{"status before", `UPDATE status_event SET code='x'`, before, "scan status"},
		{"each status", drop("status_event"), each, "status events"},
	})
}

func TestScanSlotCounts(t *testing.T) {
	t.Parallel()
	_, db := newStorage(t)
	rows, err := db.QueryContext(context.Background(), `SELECT 'x', 1, 2`)
	require.NoError(t, err)
	require.ErrorContains(t, scanSlotCounts(rows, map[int64]SlotCount{}), "scan slot count")
}

func TestConfigAndDeriveFaults(t *testing.T) {
	t.Parallel()
	state := func(ctx context.Context, s *Storage) error {
		return second(s.Config().ConfigState(ctx))
	}
	apply := func(ch ConfigChange) func(context.Context, *Storage) error {
		return func(ctx context.Context, s *Storage) error {
			return second(s.Config().ApplyConfig(ctx, ch))
		}
	}
	object := ConfigObject{Kind: "meter", ID: "n", Body: "{}"}
	key := ConfigKey{Kind: "meter", ID: "m"}
	get := func(ctx context.Context, s *Storage) error {
		return second(s.Derive().CacheGet(ctx, []string{"k"}))
	}
	run(t, []fault{
		{"rev", drop("config_history"), state, "config rev"},
		{"objects", drop("config_object"), state, "config objects"},
		{"scan objects", `UPDATE config_object SET updated_at='x'`, state, "config objects"},
		{"settings", drop("config_setting"), state, "config settings"},
		{
			"scan settings", view("config_setting", "key, value", `SELECT 'k', NULL`), state,
			"config settings",
		},
		{"apply rev", drop("config_history"), apply(ConfigChange{}), "config rev"},
		{
			"delete object", fail("DELETE", "config_object"),
			apply(ConfigChange{Delete: []ConfigKey{key}}), "delete config",
		},
		{
			"put object", fail("INSERT", "config_object"),
			apply(ConfigChange{Put: []ConfigObject{object}}), "put config",
		},
		{
			"unset", fail("DELETE", "config_setting"), apply(ConfigChange{Unset: []string{"k"}}),
			"unset k",
		},
		{
			"set", fail("INSERT", "config_setting"),
			apply(ConfigChange{Set: map[string]string{"z": "1"}}), "set z",
		},
		{"history", fail("INSERT", "config_history"), apply(ConfigChange{}), "config history"},
		{"cache get", drop("derived_cache"), get, "cache get"},
		{
			"scan cache", view("derived_cache", "key, value", `SELECT 'k', NULL`), get,
			"scan cache",
		},
		{"cache put", fail("INSERT", "derived_cache"), func(ctx context.Context, s *Storage) error {
			return s.Derive().CachePut(ctx, s.Derive().CacheGen(), map[string]string{"z": "1"})
		}, "cache put z"},
	})
}

func TestImportFaults(t *testing.T) {
	t.Parallel()
	source := func(ctx context.Context, s *Storage) error {
		return second(s.Import().ImportSource(ctx))
	}
	imp := func(b ImportBatch) func(context.Context, *Storage) error {
		return func(ctx context.Context, s *Storage) error { return s.Import().Import(ctx, b) }
	}
	one := func(e EnergyBucket, carry float64) ImportBatch {
		return ImportBatch{Series: []ImportSeries{{
			Def: SeriesDef{SeriesKey: SeriesKey{"m", "new"}}, Buckets: []EnergyBucket{e},
			Carry: carry,
		}}}
	}
	ok := one(EnergyBucket{Slot: 5, Wh: 1}, 2)
	classedImport := ImportBatch{Series: []ImportSeries{{
		Def: SeriesDef{
			SeriesKey: SeriesKey{"m", "energy_in"}, Class: SeriesClass{Role: "consumer"},
		}, Carry: 1, Before: 5,
	}}}
	status := ImportBatch{Status: []StatusEvent{{Device: "d", Register: "r", At: 9}}}
	run(t, []fault{
		{"source", drop("meta"), source, "import source"},
		{"purge state", drop("meta"), imp(ok), "purge state"},
		{
			"purged", `INSERT INTO meta(key, value) VALUES('purged_before', 1)`, imp(ok),
			ErrPurged.Error(),
		},
		{
			"done", view("meta", "key, value", `SELECT 'import_source', NULL`), imp(ok),
			"import source",
		},
		{"series", drop("series"), imp(ok), "find series"},
		{"active from", fail("UPDATE", "series"), imp(ok), "active_from"},
		{"bucket", fail("INSERT", "b15_energy"), imp(ok), "import bucket"},
		{"unstorable energy", "", imp(one(EnergyBucket{Wh: math.NaN()}, 0)), "storage: import 4/0"},
		{
			"unstorable counter", "", imp(one(EnergyBucket{Counter: ptr(math.NaN())}, 0)),
			"import counter",
		},
		{"carry", fail("INSERT", "carry"), imp(ok), "storage: carry 4"},
		{"status", fail("INSERT", "status_event"), imp(status), "import status"},
		{"record", fail("INSERT", "meta"), imp(ok), "record import"},
		{"audit", fail("INSERT", "audit_log"), imp(ok), "storage: audit"},
		{"cache", drop("derived_cache"), imp(ok), "drop derived cache"},
		{"replaced meters", drop("b15_energy"), imp(classedImport), "replaced meters"},
		{"class", fail("UPDATE", "series"), imp(classedImport), "class of series"},
	})
}

func TestRetentionFaults(t *testing.T) {
	t.Parallel()
	cut := time.Unix(1_000_000, 0)
	purge := func(ctx context.Context, s *Storage) error {
		return second(s.Retention().Purge(ctx, cut))
	}
	run(t, []fault{
		{"has data", drop("series"), func(ctx context.Context, s *Storage) error {
			return second(s.Retention().HasData(ctx, 0, 10))
		}, "has data"},
		{"series", drop("series"), purge, "storage: series"},
		{"scan series", view("series", "id", `SELECT 'x'`), purge, "scan series"},
		{"carry", fail("INSERT", "carry"), purge, "storage: carry 1"},
		{"delete", fail("DELETE", "b15_energy"), purge, "storage: purge"},
		{
			"status", fail("DELETE", "status_event") + `;
			INSERT INTO status_event(device_id, register, at, code) VALUES ('d','r',6,1)`,
			purge, "storage: purge",
		},
		{"cache", drop("derived_cache"), purge, "purge cache"},
		{"boundary", fail("INSERT", "meta"), purge, "record purge"},
	})
}

// A purge of log entries alone records no boundary: an import stays possible.
func TestPurgeWithoutBuckets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := newStorage(t)
	n, err := s.Retention().Purge(ctx, t0)
	require.NoError(t, err)
	assert.Zero(t, n)
	_, err = db.ExecContext(ctx, `INSERT INTO audit_log(at, action) VALUES (1,'x')`)
	require.NoError(t, err)
	n, err = s.Retention().Purge(ctx, t0)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	var boundaries int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT count(*) FROM meta WHERE key='purged_before'`).Scan(&boundaries))
	assert.Zero(t, boundaries)
}

func TestCorrectionFaults(t *testing.T) {
	t.Parallel()
	exclude := Correction{Meter: "m", Channel: "energy_in", From: 96, To: 192}
	swap := Correction{Meter: "m", Swap: true, From: 0, To: 192}
	preview := func(c Correction) func(context.Context, *Storage) error {
		return func(ctx context.Context, s *Storage) error {
			return second(s.Correction().Preview(ctx, c))
		}
	}
	correct := func(c Correction) func(context.Context, *Storage) error {
		return func(ctx context.Context, s *Storage) error {
			return s.Correction().Correct(ctx, c, AuditEntry{Action: "a"})
		}
	}
	run(t, []fault{
		{"series", drop("series"), preview(exclude), "storage: series m/energy_in"},
		{"swap series", drop("series"), preview(swap), "storage: series m/energy_in"},
		{
			"scan series", view("series", "id, meter_id, channel", `SELECT 'x', 'm', 'energy_in'`),
			preview(exclude), "storage: series m/energy_in",
		},
		{"no export", `DELETE FROM series WHERE id=2`, preview(swap), ErrNoSeries.Error()},
		{"carry", drop("carry"), preview(exclude), "carry of 1"},
		{"imported", drop("b15_energy"), preview(Correction{
			Meter: "m", Channel: "energy_in", From: 1, To: 96,
		}), "imported day of 1"},
		{"spans", drop("unplaced_energy"), preview(swap), "spans of energy_in"},
		{"sum", drop("b15_gauge"), preview(exclude), "sum energy_in"},
		{"exclude", fail("DELETE", "b15_energy"), correct(exclude), "storage: correct"},
		{"swap", fail("UPDATE", "b15_energy"), correct(swap), "storage: correct"},
		{"audit", fail("INSERT", "audit_log"), correct(exclude), "storage: audit a"},
		{"refused", `DELETE FROM series WHERE id=2`, correct(swap), ErrNoSeries.Error()},
		{"generation in range", `INSERT INTO series(id, meter_id, channel, kind, origin, hidden,
			unit, active_from, active_to) VALUES (4,'m','energy_in',2,1,0,'Wh',1,50);
			DROP TABLE b15_gauge`, preview(swap), "data of series"},
	})
}

func TestTransactionFaults(t *testing.T) {
	t.Parallel()
	add := func(ctx context.Context, s *Storage) error {
		return s.Auth().AddAudit(ctx, AuditEntry{Action: "a"})
	}
	run(t, []fault{
		{
			"commit", `CREATE TABLE p (id INTEGER PRIMARY KEY);
			CREATE TABLE c (p INTEGER REFERENCES p DEFERRABLE INITIALLY DEFERRED);
			CREATE TRIGGER t AFTER INSERT ON audit_log BEGIN INSERT INTO c VALUES (1); END`,
			add, "storage: commit",
		},
		// SQLite ends the transaction itself, so the rollback fails too.
		{"rollback", `CREATE TRIGGER t BEFORE INSERT ON audit_log
			BEGIN SELECT RAISE(ROLLBACK, 'boom'); END`, add, "storage: rollback"},
	})
}

// A large flush reports progress, so that the health supervisor sees it is alive.
func TestFlushReportsProgress(t *testing.T) {
	t.Parallel()
	s, _ := seeded(t)
	calls := 0
	b := Batch{Progress: func() { calls++ }}
	for slot := range int64(2*progressRows + 1) {
		b.Energy = append(b.Energy, EnergyBucket{SeriesID: 1, Slot: 1000 + slot, Wh: 1})
	}
	require.NoError(t, s.Collector().Flush(context.Background(), b))
	assert.Equal(t, 2, calls)
}

func TestPreviewOnAClosedDatabase(t *testing.T) {
	t.Parallel()
	s, db := newStorage(t)
	require.NoError(t, db.Close())
	_, err := s.Correction().Preview(context.Background(), Correction{})
	require.ErrorContains(t, err, "storage: preview")
}

// The direction of a counter state survives; a state written without one stays unknown.
func TestCounterDirectionRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := seeded(t)
	got, err := s.Collector().CounterStates(ctx, []int64{1})
	require.NoError(t, err)
	assert.Nil(t, got[1].Reversed)
	// Up to v0.7.1 the column held the resolution of the counter, and later releases kept it.
	for _, old := range []float64{0, 0.1, 1, 2, 100} {
		_, err = db.ExecContext(ctx, `UPDATE counter_state SET resolution=?`, old)
		require.NoError(t, err)
		got, err = s.Collector().CounterStates(ctx, []int64{1})
		require.NoError(t, err)
		assert.Nil(t, got[1].Reversed, "resolution %v of an old release", old)
	}
	for _, reversed := range []bool{true, false} {
		require.NoError(t, s.Collector().Flush(ctx, Batch{Counters: []CounterState{
			{SeriesID: 1, At: 2, Reversed: &reversed},
		}}))
		got, err = s.Collector().CounterStates(ctx, []int64{1})
		require.NoError(t, err)
		require.NotNil(t, got[1].Reversed)
		assert.Equal(t, reversed, *got[1].Reversed)
	}
}

// classed gives the series of meter "m" a class, as the collector does.
const classed = `UPDATE series SET role='consumer', category='wallbox', nested=0`

func ensureAs(category string) func(ctx context.Context, s *Storage) error {
	return func(ctx context.Context, s *Storage) error {
		_, err := s.Collector().EnsureSeries(ctx, minClockSlot, []SeriesDef{{
			SeriesKey: SeriesKey{Meter: "m", Channel: "energy_in"}, Kind: 2, Origin: 1,
			Unit: "Wh", Source: "a",
			Class: SeriesClass{Role: "consumer", Category: category},
		}})
		return err
	}
}

// failSecondRow replaces table by a view whose second row fails while it is read.
func failSecondRow(table, columns, second string) string {
	return `ALTER TABLE ` + table + ` RENAME TO kept; CREATE VIEW ` + table + `(` + columns +
		`) AS SELECT ` + columns + ` FROM kept UNION ALL SELECT ` + second
}

func retired(ctx context.Context, s *Storage) error {
	return s.Collector().Retire(ctx, minClockSlot, nil)
}

func TestSeriesWriteFaults(t *testing.T) {
	t.Parallel()
	same, other := ensureAs("wallbox"), ensureAs("other")
	reclass := func(ctx context.Context, s *Storage) error {
		_, err := s.Correction().Reclassify(ctx, "m",
			SeriesClass{Role: "consumer", Category: "other"}, &AuditEntry{Action: "x"})
		return err
	}
	run(t, []fault{
		{"source", classed + "; " + drop("series_source"), same, "source of series"},
		{"data of a series", classed + "; " + drop("b15_gauge"), other, "data of"},
		{"close a series", classed + "; " + fail("UPDATE", "series"), other, "close series"},
		{"create a series", classed + "; " + fail("INSERT", "series"), other, "create series"},
		{
			"counter moves on", classed + "; " + fail("UPDATE", "counter_state"), other,
			"counter of",
		},
		{"fill in a class", fail("UPDATE", "series"), same, "class of series"},
		{"class without data", classed + "; DELETE FROM b15_energy; " +
			fail("UPDATE", "series"), other, "class of series"},
		{"retire", fail("UPDATE", "series"), retired, "retire series"},
		{"retire list", failSecondRow("series", "id, meter_id, channel, hidden, active_to",
			"json('{'), 'm', 'x', 0, NULL"), retired, "retire"},
		{"reclassify", classed + "; " + fail("UPDATE", "series"), reclass, "class of series"},
		{"replayed readings", drop("pending_poll"), func(ctx context.Context, s *Storage) error {
			return s.Collector().Flush(ctx,
				Batch{Replayed: []Replayed{{Device: "d", UpTo: 1}}})
		}, "drop pending polls"},
		{"add pending", drop("pending_poll"), func(ctx context.Context, s *Storage) error {
			return s.Collector().AddPending(ctx, PendingPoll{Device: "d"})
		}, "add pending poll"},
		{"drop open periods", drop("derived_cache"), func(ctx context.Context, s *Storage) error {
			return s.Derive().CacheDropOpen(ctx, "2026-11-19")
		}, "drop open periods"},
	})
}

func TestSeriesReadFaults(t *testing.T) {
	t.Parallel()
	pending := func(ctx context.Context, s *Storage) error {
		_, err := s.Collector().Pending(ctx, "d")
		return err
	}
	series := func(ctx context.Context, s *Storage) error {
		_, err := s.Read().ClassedSeries(ctx)
		return err
	}
	list := func(ctx context.Context, s *Storage) error {
		_, err := s.Correction().Reclassify(ctx, "m", SeriesClass{Role: "consumer"}, nil)
		return err
	}
	const add = `INSERT INTO pending_poll(device, boot, up, at, source, raw)
		VALUES('d', 'b', 1, 1, 's', x'00')`
	run(t, []fault{
		{"no pending table", drop("pending_poll"), pending, "pending polls of"},
		{
			"damaged pending", add + `; UPDATE pending_poll SET up='x'`, pending,
			"pending polls of",
		},
		// A generated column fails for the second row only, after the first was read.
		{
			"pending rows", `DROP TABLE pending_poll; CREATE TABLE pending_poll (id INTEGER PRIMARY
			KEY, device TEXT, boot TEXT, up INTEGER, source TEXT, raw BLOB);
			INSERT INTO pending_poll VALUES (1,'d','b',1,'s',x'00'), (2,'d','b',1,'s',x'00');
			ALTER TABLE pending_poll ADD COLUMN at INTEGER GENERATED ALWAYS AS (CASE id
			WHEN 2 THEN abs(-9223372036854775807 - 1) ELSE 0 END) VIRTUAL`,
			pending, "pending polls of",
		},
		{"damaged retire list", `UPDATE series SET hidden='x'`, retired, "retire"},
		{"no series to retire", drop("series"), retired, "retire"},
		{"no carry table", classed + "; " + drop("carry"), series, "series"},
		{"damaged series", classed + ", nested='x'", series, "series"},
		{"no series table", drop("series"), list, "series of"},
		{"damaged class", classed + ", nested='x'", list, "series of"},
		{"closed database", "", func(ctx context.Context, s *Storage) error {
			_ = s.db.Close() // the read only transaction cannot begin
			return list(ctx, s)
		}, "reclassify"},
		{"class rows", classed + "; " + failSecondRow("series",
			"id, meter_id, channel, role, category, nested, hidden",
			"json('{'), 'm', 'energy_in', 'consumer', '', 0, 0"), list, "series of"},
	})
}

// A source is recorded once, until it changes.
func TestSeriesSource(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, db := seeded(t)
	require.NoError(t, ensureAs("wallbox")(ctx, s))
	require.NoError(t, ensureAs("wallbox")(ctx, s))
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM series_source`).Scan(&n))
	assert.Equal(t, 1, n)
}
