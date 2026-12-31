package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/derive"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/service/mocks"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

func TestEnergyValueWithoutJSONForm(t *testing.T) {
	t.Parallel()
	_, err := json.Marshal(service.EnergyValue{Value: ptr(math.NaN())})
	require.ErrorContains(t, err, "service: marshal energy value")
}

func TestProfilesLeavesOutWhatDoesNotLoad(t *testing.T) {
	t.Parallel()
	src := mocks.NewMockProfileSource(t)
	src.EXPECT().IDs().Return([]string{"a/broken"})
	src.EXPECT().Load("a/broken", "").Return(nil, errors.New("broken"))
	assert.Empty(t, service.NewProfiles(src).List())
}

func TestNettingCheckNeedsBothCounters(t *testing.T) {
	t.Parallel()
	in := []service.ProbeChannel{{Name: "energy_in", Value: ptr(5)}}
	assert.Empty(t, service.NettingCheck([]service.ProbeBlock{
		{Role: profile.RoleGrid, Channels: in},
		{Role: profile.RolePhase, Channels: in},
		{Role: profile.RolePhase, Channels: in},
	}))
}

// The stale and unknown codes of the connection register have their own levels, and a
// failed read fails the overview.
func TestOverviewConnectionLevelsAndErrors(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		code  int64
		level string
	}{
		{"stale", storage.ConnectionStale, profile.LevelFault},
		{"unknown code", 99, service.LevelNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, st := newDevices(t)
			st.EXPECT().EachStatus(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything).RunAndReturn(
				func(_ context.Context, _ string, _, _ int64, f func(storage.StatusEvent)) error {
					f(storage.StatusEvent{
						Register: storage.ConnectionRegister, At: from.UnixMilli(), Code: tc.code,
					})
					return nil
				})
			out, err := svc.Overview(t.Context(), from, from.Add(time.Hour))
			require.NoError(t, err)
			require.NotNil(t, out[0].Last)
			assert.Equal(t, tc.level, out[0].Last.Level)
		})
	}
	svc, st := newDevices(t)
	boom := errors.New("boom")
	st.EXPECT().EachStatus(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(boom)
	_, err := svc.Overview(t.Context(), from, from)
	require.ErrorIs(t, err, boom)
}

// Meters without energy counters are no part of the report, and a range without data has
// no patterns and lists its days.
func TestReportWithoutCountersAndData(t *testing.T) {
	t.Parallel()
	d := mocks.NewMockEnergyDeriver(t)
	d.EXPECT().PastQuantities(mock.Anything).Return(nil, nil).Maybe()
	d.EXPECT().Names().Return([]string{"site/consumption", "site/grid_in"})
	d.EXPECT().Energy(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).RunAndReturn(func(_ context.Context, _ []string, l derive.Level,
		f, to time.Time,
	) ([]derive.Result, error) {
		if l == derive.LevelBucket {
			return nil, nil
		}
		periods, err := derive.Periods(l, f, to, time.UTC)
		return []derive.Result{{
			Name: "site/consumption", Values: make([]derive.PeriodValue, len(periods)),
		}}, err
	})
	clock := clocktest.New(time.Date(2026, 6, 5, 12, 0, 0, 0, time.UTC))
	svc, err := service.NewReports(devSite(t), d, clock, time.UTC)
	require.NoError(t, err)
	r, err := svc.Build(t.Context(), service.ReportQuery{From: "2026-06-01", To: "2026-06-02"})
	require.NoError(t, err)
	assert.Empty(t, r.Layout.PV)
	assert.Empty(t, r.Layout.Batteries)
	assert.Empty(t, r.Layout.Loadpoints)
	m := service.NewReportModel(r)
	assert.Equal(t, []string{"2026-06-01", "2026-06-02"}, m.MissingDays)
	assert.Nil(t, m.Patterns.MaxConsumption)
}

func TestReportComparisonError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	svc := newReports(t, func(ctx context.Context, n []string, l derive.Level, f, to time.Time,
	) ([]derive.Result, error) {
		if f.Month() == time.May {
			return nil, boom
		}
		return fakeEnergy(ctx, n, l, f, to)
	})
	_, err := svc.Build(t.Context(), service.ReportQuery{
		From: "2026-06-01", To: "2026-06-02", Compare: "previous",
	})
	require.ErrorIs(t, err, boom)
}
