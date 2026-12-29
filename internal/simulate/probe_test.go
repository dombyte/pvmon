package simulate

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/util/clocktest"
	"github.com/dombyte/pvmon/profiles"
)

func TestProbe(t *testing.T) {
	t.Parallel()
	l, err := profile.NewLoader(profiles.FS(), os.ReadFile)
	require.NoError(t, err)
	p, err := l.Load("solis/s6-hybrid", ".")
	require.NoError(t, err)
	s := &site.Site{Meters: map[string]*site.Meter{
		"grid": {ID: "grid", Source: "grid", Role: profile.RoleGrid},
	}}
	// Only the block of the meter is encoded.
	d := &site.Device{ID: "a", Profile: p, Blocks: []string{"grid"}, Meters: []string{"grid"}}
	clock := clocktest.New(time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	src, release, err := Probe(time.UTC)(s, d, noTransport{}, clock, zerolog.Nop())
	require.NoError(t, err)
	release()
	smp, err := src.Fetch(context.Background())
	require.NoError(t, err)
	raw, err := smp.Raw()
	require.NoError(t, err)
	assert.NotZero(t, p.Channels("grid", raw)["power"].Num)
	assert.Zero(t, p.Channels("battery", raw)["power"].Num)
}

func TestOtherConsumerFollowsTheHouse(t *testing.T) {
	t.Parallel()
	got := powerFor(Powers{House: 300, Wallbox: 1}, profile.RoleConsumer, "other")
	assert.InDelta(t, 300, got, 0)
}
