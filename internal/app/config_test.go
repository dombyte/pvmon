package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/app"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/profiles"
)

// An environment override of a device that only the UI defines is valid together with
// the UI layer, and is checked there.
func TestOverrideOfUIDevice(t *testing.T) {
	t.Parallel()
	db := filepath.Join(t.TempDir(), "pvmon.db")
	src := config.Source{Environ: []string{
		"PVMON_STORAGE__PATH=" + db, "PVMON_DEVICES__WR1__INTERVAL=10s",
	}}
	_, err := app.LoadConfig(src, profiles.FS())
	require.ErrorContains(t, err, "devices.wr1.profile", "without a database it must be whole")

	require.NoError(t, os.WriteFile(db, nil, 0o600))
	l, err := app.LoadConfig(src, profiles.FS())
	require.NoError(t, err)
	_, err = l.WithDB(map[string]any{}, 1)
	require.ErrorContains(t, err, "devices.wr1.profile", "still checked")
	full, err := l.WithDB(map[string]any{
		"devices.wr1.profile": "solis/s6-hybrid", "devices.wr1.address": "tcp://10.0.0.1",
		"devices.wr1.unit": 1, "meters.grid.device": "wr1", "meters.grid.source": "grid",
	}, 1)
	require.NoError(t, err)
	assert.Equal(t, 10*time.Second, full.Site.Devices["wr1"].Interval)
}
