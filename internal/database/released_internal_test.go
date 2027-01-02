package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests protect recorded data (AGENTS.md section 5.1).

// migrationHashes are the SHA-256 sums of the migrations. A released migration never
// changes: databases ran it already. Only a new migration adds a line here.
var migrationHashes = []string{
	"52a96b576a42d4e97e6d074a2e4bf19c8ab6828a0a8cb311db8037b3eff4384d",
	"f267ec6c9af486af1d6bf643a3cfb74ee542401df637ae4f91598e590791dec7",
	"19e77945bf353bce440dee9fdef6fb34eb6ba895553b02f699f808ffa3be8935",
	"c52a2ae252113556f986453c367eee3aafa8d5754e34ee66d42002a573555119",
	"6e88cd5b414b8f7334b8a5a4a4870967b62d57eacd2fb5facbfff06def72adcc",
	"467aad0021144214161d74a1205932115effd7f7668a368dcda524b57f5ce970",
	"dcfb87540f492a2dc289c57f037098c2e474610225334d2186ecfb82a1c97d14",
	"53b2aa32b82342ce23eb677b2ef04b48356946596a1add78b9b2d47151c6afcf",
	"c62cad7d75fbbd9e0e107c08cec0d9611a78c49b5475bcdf86e9de3754161d8f",
	"ff1959f4b2a391b95a360023eb0c1767152eb57a3794c18fdcd146d8e46b2735",
}

func TestMigrationsNeverChange(t *testing.T) {
	t.Parallel()
	var got []string
	for _, m := range embedded() {
		got = append(got, fmt.Sprintf("%x", sha256.Sum256([]byte(m.sql))))
	}
	assert.Equal(t, migrationHashes, got)
}

// firstRelease is the schema of the first release (v0.1.0).
const firstRelease = 4

// records are rows of recorded data, with the schema that brought their table or columns.
var records = []struct {
	since int
	sql   string
}{
	{4, `INSERT INTO series(id, meter_id, channel, kind, origin, hidden, unit, active_from,
		active_to) VALUES (1,'pv','energy_out',2,1,0,'Wh',100,NULL),
		(2,'wb','energy_in',2,1,0,'Wh',90,110), (3,'pv','power',1,1,0,'W',100,NULL)`},
	{4, `INSERT INTO b15_energy VALUES (1,100,1234567,99000000,0), (1,101,1,NULL,7),
		(2,100,0,5,8)`},
	{4, `INSERT INTO b15_gauge VALUES (3,100,1500,-2,4000000,900)`},
	{4, `INSERT INTO counter_state(series_id, raw, at, remainder, resolution, reset, seen)
		VALUES (1,123.456,1700000000000,0.5,10,1699990000000,1700000000001)`},
	{4, `INSERT INTO carry VALUES ('1', 4200.5, 100)`},
	{4, `INSERT INTO status_event VALUES ('wr1','state',1700000000000,3)`},
	{4, `INSERT INTO meta(key, value) VALUES ('import_source','solis')`},
	{5, `UPDATE counter_state SET gap=1699999000000`},
	{6, `INSERT INTO unplaced_energy VALUES (1,102,110,5000)`},
	{8, `INSERT INTO series_source VALUES (1,100,'holding 33004')`},
	{8, `UPDATE counter_state SET source='holding 33004'`},
	{9, `INSERT INTO pending_poll(device, boot, up, at, source, raw)
		VALUES ('wr1','b',1,2,'s',x'7b7d')`},
}

// recorded are the tables that hold what was measured.
var recorded = []string{
	"series", "b15_energy", "b15_gauge", "counter_state", "carry", "status_event", "meta",
	"unplaced_energy", "series_source", "pending_poll",
}

// A database of each released schema keeps every recorded value through the migration.
func TestMigrationKeepsRecords(t *testing.T) {
	t.Parallel()
	for from := firstRelease; from < len(embedded()); from++ {
		t.Run(strconv.Itoa(from), func(t *testing.T) {
			t.Parallel()
			db := released(t, from)
			queries := recordQueries(t, db)
			before := map[string][]string{}
			for table, q := range queries {
				before[table] = rowsOf(t, db, q)
				require.NotEmpty(t, before[table], "seed %s", table)
			}
			require.NoError(t, Migrate(context.Background(), db, noBackupNeeded,
				time.Unix(0, 0)))
			for table, q := range queries {
				assert.Equal(t, before[table], rowsOf(t, db, q), table)
			}
		})
	}
}

func noBackupNeeded(context.Context) error { return nil }

// released is a database of the schema from with its records.
func released(t *testing.T, from int) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "x.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, migrate(ctx, db, embedded()[:from], noBackupNeeded, time.Unix(0, 0)))
	for _, r := range records {
		if r.since <= from {
			_, err := db.ExecContext(ctx, r.sql)
			require.NoError(t, err, r.sql)
		}
	}
	return db
}

// recordQueries reads every recorded table that db has, with the columns it has now.
func recordQueries(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range recorded {
		if columns := columnsOf(t, db, table); columns != "" {
			out[table] = "SELECT " + columns + " FROM " + table
		}
	}
	// The migration itself writes the schema version.
	out["meta"] += " WHERE key <> 'schema_version'"
	return out
}

// columnsOf is the column list of table, "" when the schema does not have it yet.
func columnsOf(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	var columns sql.NullString
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT group_concat(name) FROM pragma_table_info(?)`, table).Scan(&columns))
	return columns.String
}

// rowsOf returns each row as text with its types.
func rowsOf(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), query)
	require.NoError(t, err)
	defer rows.Close()
	names, err := rows.Columns()
	require.NoError(t, err)
	var out []string
	for rows.Next() {
		values, into := make([]any, len(names)), make([]any, len(names))
		for i := range values {
			into[i] = &values[i]
		}
		require.NoError(t, rows.Scan(into...))
		out = append(out, fmt.Sprintf("%#v", values))
	}
	require.NoError(t, rows.Err())
	return out
}
