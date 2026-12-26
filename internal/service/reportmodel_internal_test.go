package service

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/report"
)

// A period without a complete day has no energy, and a real 0 of a meter stays 0.
func TestMissingIsNotZero(t *testing.T) {
	t.Parallel()
	none := summaryModel(report.Summary{Days: 3}, report.Layout{})
	assert.Nil(t, none.Total.Import)
	assert.Nil(t, none.Sources.GridKWh)

	idle := sectionModels(&report.Section{
		CompleteDays: 1, Meters: []report.MeterEnergy{{}},
	}, true, false)
	assert.Zero(t, *idle[0].InKWh)
	assert.Nil(t, idle[0].OutKWh)
}
