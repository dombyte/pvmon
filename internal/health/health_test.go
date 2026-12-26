package health_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/health"
)

func TestBeatKeepsMonotonicReading(t *testing.T) {
	t.Parallel()
	var b health.Beat
	assert.True(t, b.Last().IsZero())
	now := time.Now()
	b.Set(now)
	assert.Equal(t, now, b.Last())
}
