package app

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
)

func TestPowerWarnings(t *testing.T) {
	t.Parallel()
	dev := func(maxPower float64) *site.Device {
		return &site.Device{Profile: &profile.Loaded{Profile: &profile.Profile{
			ID: "test/x", MaxPower: maxPower,
		}}}
	}
	got := powerWarnings(&site.Site{Devices: map[string]*site.Device{
		"guarded": dev(1000), "open": dev(0),
	}})
	assert.Len(t, got, 1)
	assert.Contains(t, got[0], "devices.open")
	assert.Empty(t, powerWarnings(nil))
}
