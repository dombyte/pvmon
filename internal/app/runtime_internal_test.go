package app

import (
	"testing"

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
