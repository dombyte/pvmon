package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDriftRoll(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	d := &drift{}
	_, ok := d.roll(day)
	assert.False(t, ok, "no day before the first")
	d.raw = 3
	done, ok := d.roll(day.AddDate(0, 0, 1))
	assert.True(t, ok)
	assert.InDelta(t, 3, done.raw, 0)
	assert.Zero(t, d.raw)
}
