package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/report"
	"github.com/dombyte/pvmon/internal/service/mocks"
	"github.com/dombyte/pvmon/internal/site"
)

// A removed only PV system and battery stay in reports; after them their values are 0.
func TestReportPlanWithPast(t *testing.T) {
	t.Parallel()
	d := mocks.NewMockEnergyDeriver(t)
	d.EXPECT().PastQuantities(mock.Anything).Return([]string{
		site.QuantityPV, site.QuantityBatteryIn, site.QuantityBatteryOut,
	}, nil)
	r := &Reports{energy: d, plan: reportPlan{day: map[string]string{}, slot: map[string]string{}}}
	got, err := r.withPast(context.Background())
	require.NoError(t, err)
	assert.True(t, got.plan.layout.HasPV())
	assert.True(t, got.plan.layout.HasBattery())
	assert.Equal(t, report.KeyPV, got.plan.day[site.QuantityPV])
	assert.Equal(t, report.KeyCharge, got.plan.slot[site.QuantityBatteryIn])
	assert.Empty(t, r.plan.day, "the plan of the service is not changed")

	v, ok := complete(site.QuantityPV, derive.PeriodValue{}, true)
	assert.True(t, ok)
	assert.Zero(t, v)
	gap := derive.PeriodValue{Value: derive.Value{Missing: []string{"2026-11-19"}}}
	_, ok = complete(site.QuantityPV, gap, true)
	assert.False(t, ok)
	_, ok = complete(site.QuantityGridIn, derive.PeriodValue{}, true)
	assert.False(t, ok)
	_, ok = complete(site.QuantityPV, derive.PeriodValue{}, false)
	assert.False(t, ok, "before the first data nothing is 0")
}
