package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A day of 1246 Wh shows as 1.2 kWh in history; rounding it to 1.25 first would show 1.3.
func TestReportEnergyKeepsWattHours(t *testing.T) {
	t.Parallel()
	assert.InDelta(t, 1.246, kwh(1246), 1e-9)
}
