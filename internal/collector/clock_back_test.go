package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
)

// A slow endpoint is due again after the clock went back, not only when it catches up.
func TestSlowEndpointDueAfterClockStepBack(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	e := profile.Endpoint{ID: "ids", Interval: profile.Interval(time.Hour)}
	f := &Fetcher{slow: map[string]slowEndpoint{"ids": {at: now}}}
	assert.False(t, f.due(e, now.Add(time.Minute)))
	assert.True(t, f.due(e, now.Add(time.Hour)))
	assert.True(t, f.due(e, now.Add(-24*time.Hour)))
}
