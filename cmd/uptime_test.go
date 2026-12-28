package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestBookDelay(t *testing.T) {
	t.Parallel()
	assert.Equal(t, bookAfter, bookDelay(0, true), "just booted")
	assert.Equal(t, 3*time.Minute, bookDelay(2*time.Minute, true))
	assert.Zero(t, bookDelay(time.Hour, true), "a restart on a running machine")
	assert.Zero(t, bookDelay(0, false), "uptime unknown")
}
