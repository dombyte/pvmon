package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/database"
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
