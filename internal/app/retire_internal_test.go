package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/database"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
	"github.com/dombyte/pvmon/profiles"
)

// Applying a site ends the series of what is not in it; an empty site ends nothing.
func TestRetireSeries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "pvmon.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.Migrate(ctx, db, nil, time.Unix(0, 0)))
	st, err := storage.New(db, time.UTC)
	require.NoError(t, err)
	key := storage.SeriesKey{Meter: "old", Channel: "energy_in"}
	_, err = st.Collector().EnsureSeries(ctx, 1, []storage.SeriesDef{
		{SeriesKey: key, Kind: site.KindEnergy, Origin: site.OriginMeasured, Unit: "Wh"},
	})
	require.NoError(t, err)
	l, err := LoadConfig(config.Source{Data: []byte(retentionYAML)}, profiles.FS())
	require.NoError(t, err)
	r := &runtime{
		o: ServeOptions{Clock: util.NewRealClock()}, d: liveDeps{st: st}, log: zerolog.Nop(),
	}
	r.retireSeries(&site.Site{})
	_, err = st.Read().SeriesID(ctx, key)
	require.NoError(t, err)
	input := storage.SeriesKey{Meter: collector.HiddenMeter("wr1", "pv"), Channel: "energy_out"}
	_, err = st.Collector().EnsureSeries(ctx, 1, []storage.SeriesDef{{
		SeriesKey: input, Kind: site.KindEnergy, Origin: site.OriginMeasured, Hidden: true,
		Unit: "Wh",
	}})
	require.NoError(t, err)
	l.Site.Meters = map[string]*site.Meter{"grid": l.Site.Meters["grid"]}
	// The counter of a block with a meter can be read for the shares of a string too.
	grid := l.Site.Meters["grid"]
	share := storage.SeriesKey{
		Meter: collector.HiddenMeter(grid.Device, grid.Source), Channel: "energy_out",
	}
	_, err = st.Collector().EnsureSeries(ctx, 1, []storage.SeriesDef{{
		SeriesKey: share, Kind: site.KindEnergy, Origin: site.OriginMeasured, Hidden: true,
		Unit: "Wh",
	}})
	require.NoError(t, err)
	r.retireSeries(l.Site)
	_, err = st.Read().SeriesID(ctx, share)
	assert.NoError(t, err, "a hidden counter of a used block stays")
	_, err = st.Read().SeriesID(ctx, key)
	assert.ErrorIs(t, err, storage.ErrNotFound)
	_, err = st.Read().SeriesID(ctx, input)
	assert.NoError(t, err, "the input of a block without a meter stays")
}
