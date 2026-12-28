package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
)

// The configuration is unchanged, but the local profile file behind it was edited.
func TestSiteChangedByAnEditedProfile(t *testing.T) {
	t.Parallel()
	loaded := func(vendor string) *Loaded {
		p := &profile.Loaded{Profile: &profile.Profile{Vendor: vendor}}
		return &Loaded{
			Result: &config.Result{Config: &config.Config{}},
			Site:   &site.Site{Devices: map[string]*site.Device{"a": {Profile: p}}},
		}
	}
	assert.False(t, siteChanged(loaded("x"), loaded("x")))
	assert.True(t, siteChanged(loaded("x"), loaded("y")))
}

// A fast poller must not be restarted for one slow database write: a flush and a status
// write may each take 5 s.
func TestCollectorGraceHasAFloor(t *testing.T) {
	t.Parallel()
	s := &site.Site{Devices: map[string]*site.Device{
		"fast": {Interval: time.Second}, "slow": {Interval: time.Minute},
	}}
	assert.Equal(t, 30*time.Second, collectorGrace(s, &site.Connection{Devices: []string{"fast"}}))
	assert.Equal(t, 5*time.Minute,
		collectorGrace(s, &site.Connection{Devices: []string{"fast", "slow"}}))
}
