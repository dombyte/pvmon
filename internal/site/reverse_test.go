package site_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/profiles"
)

func reverseSpec(t *testing.T, meters map[string]site.MeterSpec) site.Spec {
	t.Helper()
	loader, err := profile.NewLoader(profiles.FS(), os.ReadFile)
	require.NoError(t, err)
	p, err := loader.Load("eastron/sdm630", "")
	require.NoError(t, err)
	return site.Spec{
		Devices: map[string]site.DeviceSpec{
			"meter": {Address: "tcp://127.0.0.1:502", Unit: 1, Profile: p},
		},
		Meters: meters,
	}
}

func TestReverseMeter(t *testing.T) {
	t.Parallel()
	spec := reverseSpec(t, map[string]site.MeterSpec{
		"grid": {Device: "meter", Source: "total", Role: "grid", Reverse: true},
	})
	s, err := site.Build(spec)
	require.NoError(t, err)
	d := s.Devices["meter"]
	was, now := d.Unreversed.Blocks["total"].Channels, d.Profile.Blocks["total"].Channels
	assert.Equal(t, was["energy_in"], now["energy_out"])
	assert.Equal(t, was["energy_out"], now["energy_in"])
	assert.Equal(t, !was["power"].Invert, now["power"].Invert)
	assert.Equal(t, now, s.Meters["grid"].Block.Channels)
	assert.Same(t, d.Unreversed, spec.Devices["meter"].Profile, "the loaded profile is untouched")
}

func TestReverseProblems(t *testing.T) {
	t.Parallel()
	_, err := site.Build(reverseSpec(t, map[string]site.MeterSpec{
		"grid":  {Device: "meter", Source: "total", Role: "grid"},
		"other": {Device: "meter", Source: "total", Role: "consumer", Reverse: true},
		"pv":    {Device: "meter", Source: "l1", Role: "pv", Reverse: true},
	}))
	require.ErrorContains(t, err,
		`meters.other.source: "total" of device "meter" is already used by meter "grid"`)
	require.ErrorContains(t, err, "meters.pv.reverse: only grid and consumer meters")
}

func TestSharedSourceRejected(t *testing.T) {
	t.Parallel()
	_, err := site.Build(reverseSpec(t, map[string]site.MeterSpec{
		"grid":    {Device: "meter", Source: "total", Role: "grid"},
		"wallbox": {Device: "meter", Source: "total", Role: "consumer"},
	}))
	require.ErrorContains(t, err,
		`meters.wallbox.source: "total" of device "meter" is already used by meter "grid"`)
}
