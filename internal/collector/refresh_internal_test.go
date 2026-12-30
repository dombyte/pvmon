package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
)

func TestRefreshIsTheIntervalOfASlowEndpoint(t *testing.T) {
	t.Parallel()
	p := &profile.Profile{HTTP: &profile.HTTPOptions{Endpoints: []profile.Endpoint{
		{ID: "fast"}, {ID: "slow", Interval: profile.Interval(time.Hour)},
	}}}
	assert.Equal(t, time.Hour, refresh(p, "slow"))
	assert.Zero(t, refresh(p, "fast"))
	assert.Zero(t, refresh(&profile.Profile{}, "slow"))
}
