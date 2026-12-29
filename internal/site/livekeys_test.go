package site

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
)

func TestLiveKeys(t *testing.T) {
	t.Parallel()
	s := &Site{Meters: map[string]*Meter{
		"bat": {Role: profile.RoleBattery, Block: profile.Block{
			Channels: map[string]profile.Channel{"soc": {}, "power": {}},
		}},
	}}
	keys := s.LiveKeys()
	assert.IsIncreasing(t, keys)
	assert.Subset(t, keys, []string{
		"bat/power", "bat/soc", "site/soc", "site/battery_in.power",
	})
	assert.NotContains(t, keys, "site/soc.power")
}

func TestCycleCheckStopsAtUnknownParent(t *testing.T) {
	t.Parallel()
	b := &builder{site: &Site{Meters: map[string]*Meter{"a": {Parent: "gone"}}}}
	assert.False(t, b.inCycle("a"))
}
