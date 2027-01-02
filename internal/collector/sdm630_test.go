package collector_test

import (
	"context"
	"math"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/profiles"
)

// encoded is a device that shows values through the registers of its profile.
type encoded struct {
	p      *profile.Profile
	now    func() time.Time
	values func(time.Time) map[string]float64
}

func (e encoded) Fetch(context.Context) (profile.Sample, error) {
	at := e.now()
	s, err := e.p.Encode(e.values(at))
	s.At = at
	return s, err //nolint:wrapcheck // test source
}

// The SDM630 counts each phase, in steps that can be 10 Wh. Its two counters step in
// different polls: netting them per poll would book both directions (spec 6).
func TestSDM630NettingBooksNoEnergyThatCancels(t *testing.T) {
	t.Parallel()
	l, err := profile.NewLoader(profiles.FS(), os.ReadFile)
	require.NoError(t, err)
	p, err := l.Load("eastron/sdm630", ".")
	require.NoError(t, err)
	e := newEnv(t, moreStart)
	s, err := site.Build(site.Spec{
		Devices: map[string]site.DeviceSpec{"d1": {
			Address: "tcp://10.0.0.30", Unit: 1, Profile: p, Interval: pollInterval,
			Netting: "app",
		}},
		Meters: map[string]site.MeterSpec{"grid": {Device: "d1", Source: "total"}},
	})
	require.NoError(t, err)
	counter := func(wh float64) float64 { return 500_000 + math.Floor(wh/10)*10 }
	src := encoded{p: p.Profile, now: e.clock.Now, values: func(now time.Time) map[string]float64 {
		wh := now.Sub(moreStart).Hours() * 3000 // 3 kW in on one phase, 3 kW out on another
		return map[string]float64{
			"total.power": 0, "total.energy_in": counter(wh), "total.energy_out": counter(wh + 5),
		}
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}), minutes(60))
	for _, channel := range []string{"energy_in", "energy_out"} {
		got := e.total(t, "grid", channel, moreStart, minutes(75))
		assert.InDelta(t, 0, got.Wh, 20, channel)
	}
}
