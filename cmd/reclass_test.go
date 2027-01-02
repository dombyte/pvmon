package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/storage"
	storagemocks "github.com/dombyte/pvmon/internal/storage/mocks"
)

// The imported history of pv counts as pv; a class of an older config is put right.
func TestDataReclass(t *testing.T) {
	t.Parallel()
	cfg, mapFile, solis := importEnv(t, importMap)
	code, _, errOut := runArgs("import-solis", "-config", cfg, "--db", solis, "--map", mapFile)
	require.Equal(t, exitOK, code, errOut)
	args := []string{"data", "reclass", "-config", cfg, "--meter", "pv"}

	code, out, errOut := runArgs(args...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "nothing to change")

	setRole(t, filepath.Join(filepath.Dir(cfg), "data", "pvmon.db"), "pv", "consumer")
	code, out, errOut = runArgs(args...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "pv/energy_out: consumer -> pv")
	assert.Contains(t, out, "nothing written")

	code, out, errOut = runArgs(append(args, "--yes")...)
	require.Equal(t, exitOK, code, errOut)
	assert.Contains(t, out, "backup: ")
	assert.Contains(t, out, "done")

	code, _, _ = runArgs("data", "reclass", "-config", cfg)
	assert.Equal(t, exitUsage, code)
	code, _, errOut = runArgs("data", "reclass", "-config", cfg, "--meter", "nope")
	assert.Equal(t, exitUsage, code)
	assert.Contains(t, errOut, "not configured")
}

func setRole(t *testing.T, path, meter, role string) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, path)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	_, err = db.ExecContext(ctx, `UPDATE series SET role=? WHERE meter_id=?`, role, meter)
	require.NoError(t, err)
}

// A reclassification writes only after a backup, and reports what stops it.
func TestReclassFailures(t *testing.T) {
	t.Parallel()
	busy := errors.New("busy")
	found := []storage.StoredSeries{{SeriesKey: storage.SeriesKey{Meter: "wb"}}}
	for name, c := range map[string]struct {
		read, write, backup error
	}{
		"read":   {read: busy},
		"backup": {backup: busy},
		"write":  {write: busy},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := storagemocks.NewMockCorrectionStore(t)
			var none *storage.AuditEntry
			st.EXPECT().Reclassify(mock.Anything, "wb", mock.Anything, none).
				Return(found, c.read)
			if c.write != nil {
				st.EXPECT().Reclassify(mock.Anything, "wb", mock.Anything, mock.Anything).
					Return(nil, c.write)
			}
			var out bytes.Buffer
			err := reclass(env{ctx: context.Background(), stdout: &out},
				reclassArgs{meter: "wb", yes: true}, st,
				func() (string, error) { return "b", c.backup })
			require.ErrorIs(t, err, busy)
			assert.NotContains(t, out.String(), "done")
		})
	}
}

func TestClassName(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "unknown", className(storage.SeriesClass{}))
	assert.Equal(t, "consumer/other (part of another meter)", className(storage.SeriesClass{
		Role: "consumer", Category: "other", Nested: true,
	}))
}

func TestReclassNeedsTheStoppedDatabase(t *testing.T) {
	t.Parallel()
	cfg, mapFile, solis := importEnv(t, importMap)
	code, _, errOut := runArgs("import-solis", "-config", cfg, "--db", solis, "--map", mapFile)
	require.Equal(t, exitOK, code, errOut)
	run := func(config string) (int, string) {
		code, _, errOut := runArgs("data", "reclass", "-config", config, "--meter", "pv")
		return code, errOut
	}
	code, _ = run(cfg + ".none")
	assert.NotEqual(t, exitOK, code)

	db := filepath.Join(filepath.Dir(cfg), "data", "pvmon.db")
	lock, err := maintenance.AcquireExclusive(db)
	require.NoError(t, err)
	code, errOut = run(cfg)
	assert.NotEqual(t, exitOK, code, errOut)
	require.NoError(t, lock.Release())

	// A database of a newer pvmon is left alone.
	ctx := context.Background()
	raw, err := database.Open(ctx, db)
	require.NoError(t, err)
	_, err = raw.ExecContext(ctx, `UPDATE meta SET value='999' WHERE key='schema_version'`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())
	code, errOut = run(cfg)
	assert.NotEqual(t, exitOK, code, errOut)

	require.NoError(t, os.WriteFile(db, []byte("no database"), 0o600))
	code, errOut = run(cfg)
	assert.NotEqual(t, exitOK, code, errOut)
}
