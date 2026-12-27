package main

import (
	"context"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
)

func TestData(t *testing.T) {
	t.Parallel()
	cfg, mapFile, solis := importEnv(t, importMap)
	code, _, errOut := runArgs("import-solis", "-config", cfg, "--db", solis, "--map", mapFile)
	require.Equal(t, exitOK, code, errOut)
	exclude := []string{
		"data", "exclude", "-config", cfg, "--series", "pv/energy_out",
		"--from", "2000-01-01", "--to", "2100-01-01",
	}

	// The imported total is higher than the days: that part has no time.
	code, _, errOut = runArgs(exclude...)
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, errOut, "--from must be ")
	exclude[7] = firstDay(t, errOut)

	code, out, errOut := runArgs(exclude...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "33.750 kWh -> 0.000 kWh")
	assert.Contains(t, out, "nothing written")

	code, out, errOut = runArgs(append(exclude, "--yes")...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "backup: "+filepath.Dir(filepath.Dir(mapFile)))
	assert.Contains(t, out, "done")

	code, out, errOut = runArgs(append(exclude, "--yes")...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "nothing to change", "no second backup for no change")

	code, _, errOut = runArgs("data", "swap", "-config", cfg, "--meter", "battery",
		"--from", "2000-01-01", "--to", "2100-01-01")
	assert.Equal(t, exitFailure, code)
	assert.Contains(t, errOut, "no such series: battery/energy_out")

	seedGrid(t, filepath.Join(filepath.Dir(cfg), "data", "pvmon.db"))
	code, out, errOut = runArgs("data", "swap", "-config", cfg, "--meter", "grid",
		"--from", "2000-01-01", "--to", "2100-01-01", "--yes")
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "grid/energy_in: 1 quarter hours, 0 outage spans, "+
		"2.000 kWh -> 0.500 kWh")
	assert.Contains(t, out, "grid/power: 1 quarter hours, 0 outage spans, sign turns")
	assert.Contains(t, out, "done")
}

// firstDay takes the earliest --from out of the refusal.
func firstDay(t *testing.T, msg string) string {
	t.Helper()
	m := regexp.MustCompile(`--from must be (\S+) or later`).FindStringSubmatch(msg)
	require.Len(t, m, 2, msg)
	return m[1]
}

// seedGrid stores one quarter hour of a grid meter.
func seedGrid(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	_, err = db.ExecContext(ctx, `
		INSERT INTO series(id, meter_id, channel, kind, origin, unit, active_from) VALUES
			(101, 'grid', 'energy_in', 2, 1, 'Wh', 1),
			(102, 'grid', 'energy_out', 2, 1, 'Wh', 1),
			(103, 'grid', 'power', 1, 1, 'W', 1);
		INSERT INTO b15_energy(series_id, slot, wh) VALUES (101, 2000000, 2000000),
			(102, 2000000, 500000);
		INSERT INTO b15_gauge(series_id, slot, avg, min, max, cover)
			VALUES (103, 2000000, 1000, 0, 2000, 900)`)
	require.NoError(t, err)
}

func TestDataUsage(t *testing.T) {
	t.Parallel()
	ok := []string{"--from", "2026-01-01", "--to", "2026-01-02T12:15"}
	for name, args := range map[string][]string{
		"no action":        {"data"},
		"unknown action":   {"data", "drop"},
		"series w/o slash": append([]string{"data", "exclude", "--series", "pv"}, ok...),
		"meter with slash": append([]string{"data", "swap", "--meter", "a/b"}, ok...),
		"no times":         {"data", "swap", "--meter", "grid"},
		"off the quarter": {
			"data", "swap", "--meter", "grid", "--from", "2026-01-01T00:07",
			"--to", "2026-01-02",
		},
		"empty range": {
			"data", "swap", "--meter", "grid", "--from", "2026-01-02",
			"--to", "2026-01-02",
		},
	} {
		code, _, errOut := runArgs(args...)
		assert.Equal(t, exitUsage, code, "%s: %s", name, errOut)
	}
}
