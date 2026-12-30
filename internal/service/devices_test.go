package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/service/mocks"
	"github.com/dombyte/pvmon/internal/storage"
	utilmocks "github.com/dombyte/pvmon/internal/util/mocks"
)

func newDevices(t *testing.T) (*service.Devices, *mocks.MockStatusReader) {
	t.Helper()
	snap := mocks.NewMockSnapshotSource(t)
	snap.EXPECT().Snapshot().Return(health.Snapshot{
		Devices: map[string]string{"wr1": "online"},
		Polls: map[string]health.Poll{
			"wr1": {At: time.UnixMilli(1000), Took: 312 * time.Millisecond, OK: true},
		},
	}).Maybe()
	st := mocks.NewMockStatusReader(t)
	clock := utilmocks.NewMockClock(t)
	clock.EXPECT().Now().Return(time.Date(2026, 11, 4, 6, 0, 0, 0, time.UTC)).Maybe()
	svc, err := service.NewDevices(devSite(t), snap, st, clock, time.UTC)
	require.NoError(t, err)
	return svc, st
}

func TestDevicesListAndGet(t *testing.T) {
	t.Parallel()
	svc, _ := newDevices(t)
	list := svc.List()
	require.Len(t, list, 4)
	assert.Equal(t, "meter", list[0].ID)
	assert.Equal(t, health.DeviceUnconfigured, list[0].State)
	wr1 := list[3]
	assert.Equal(t, "online", wr1.State)
	assert.Equal(t, []string{"backup", "battery", "pv"}, wr1.Meters)
	assert.InDelta(t, 5, wr1.IntervalS, 0)
	require.NotNil(t, wr1.LastPoll)
	assert.Equal(t, int64(312), wr1.LastPoll.TookMS)
	assert.True(t, wr1.LastPoll.OK)
	assert.Nil(t, list[0].LastPoll, "not polled yet")
	b, err := json.Marshal(list)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "s3cret", "credentials never leave the server")
	assert.NotContains(t, string(b), "10.0.0", "nor addresses")

	d, err := svc.Get("meter")
	require.NoError(t, err)
	assert.Equal(t, "meter", d.Netting)
	require.Len(t, d.Blocks, 1)
	assert.Equal(t, "grid", d.Blocks[0].Meter)
	assert.Contains(t, d.Blocks[0].Channels, service.DeviceChannel{Name: "power", Key: "grid/power", Unit: "W"})
	w, err := svc.Get("wr1")
	require.NoError(t, err)
	assert.Contains(t, w.Status, service.StatusRegister{
		Name: "operating", Label: profile.Text{"en": "Operating state", "de": "Betriebszustand"},
	})
	assert.Empty(t, w.Netting, "no grid meter on wr1")
	_, err = svc.Get("nope")
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestDevicesStatus(t *testing.T) {
	t.Parallel()
	svc, st := newDevices(t)
	ctx := context.Background()
	from, to := time.UnixMilli(1000), time.UnixMilli(5000)
	st.EXPECT().StatusEvents(mock.Anything, "wr1", int64(1000), int64(5000), 5001).Return(
		[]storage.StatusEvent{
			{Device: "wr1", Register: "operating", At: 2000, Code: 0},
			{Device: "wr1", Register: "operating", At: 900, Code: 3},
			{Device: "wr1", Register: "gone", At: 800, Code: 1},
			{Device: "wr1", Register: storage.ConnectionRegister, At: 700, Code: 1},
		}, nil).Once()
	ev, truncated, err := svc.Status(ctx, "wr1", from, to)
	assert.False(t, truncated)
	require.NoError(t, err)
	require.Len(t, ev, 4)
	assert.Equal(t, "notice", ev[0].Level)
	assert.Equal(t, "Wartend", ev[0].Texts[0]["de"])
	assert.Equal(t, "ok", ev[1].Level)
	assert.Equal(t, "notice", ev[2].Level, "a removed register is a notice")
	assert.Empty(t, ev[2].Texts, "removed register: no text")
	assert.Equal(t, "offline", ev[3].Level)

	_, _, err = svc.Status(ctx, "nope", from, to)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, _, err = svc.Status(ctx, "wr1", to, from)
	require.ErrorIs(t, err, service.ErrInvalidRange)
	st.EXPECT().StatusEvents(mock.Anything, "wr1", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("boom")).Once()
	_, _, err = svc.Status(ctx, "wr1", from, to)
	require.Error(t, err)
	_, err = service.NewDevices(nil, nil, nil, nil, nil)
	require.Error(t, err)
}

// feed answers EachStatus with the changes, oldest first.
func feed(st *mocks.MockStatusReader, id string, ev []storage.StatusEvent) {
	st.EXPECT().EachStatus(mock.Anything, id, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _, _ int64,
			f func(storage.StatusEvent),
		) error {
			for _, e := range ev {
				f(e)
			}
			return nil
		})
}

func at(day, hour int) int64 {
	return time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC).UnixMilli()
}

func TestDevicesOverview(t *testing.T) {
	t.Parallel()
	svc, st := newDevices(t) // now: 2026-11-04 06:00 UTC
	ctx := context.Background()
	conn := storage.ConnectionRegister
	feed(st, "meter", nil)
	feed(st, "warp", nil)
	feed(st, "warp2", nil)
	feed(st, "wr1", []storage.StatusEvent{
		{Register: "operating", At: at(1, 1), Code: 3}, // before the range
		{Register: conn, At: at(1, 2), Code: storage.ConnectionOnline},
		{Register: "gone", At: at(2, 1), Code: 1}, // not in the profile any more
		{Register: conn, At: at(2, 8), Code: storage.ConnectionOffline},
		{Register: "operating", At: at(2, 12), Code: 0x1015},
		{Register: conn, At: at(2, 12), Code: storage.ConnectionOnline},
		{Register: "operating", At: at(3, 0), Code: 3}, // exactly at midnight
	})
	from := time.UnixMilli(at(2, 0))
	devs, err := svc.Overview(ctx, from, from.Add(72*time.Hour+time.Hour))
	require.NoError(t, err)
	require.Len(t, devs, 4)
	assert.Nil(t, devs[0].Last)
	assert.Empty(t, devs[0].Days[0].Level)
	wr1 := devs[3]
	require.Len(t, wr1.Days, 4)
	hour := time.Hour.Milliseconds()
	assert.Equal(t, service.StatusDay{Date: "2026-11-02", Level: "fault", Spans: []service.StatusSpan{
		{Level: "fault", MS: 12 * hour}, {Level: "ok", MS: 8 * hour}, {Level: "offline", MS: 4 * hour},
	}}, wr1.Days[0])
	assert.Equal(t, "fault", wr1.Days[1].Level, "a change at midnight keeps what held")
	assert.Equal(t, []service.StatusSpan{{Level: "ok", MS: 24 * hour}}, wr1.Days[1].Spans)
	assert.Equal(t, []service.StatusSpan{{Level: "ok", MS: 6 * hour}}, wr1.Days[2].Spans, "up to now")
	assert.Equal(t, service.StatusDay{Date: "2026-11-05", Spans: []service.StatusSpan{}}, wr1.Days[3])
	require.NotNil(t, wr1.Last)
	assert.Equal(t, at(3, 0), wr1.Last.At.UnixMilli())

	_, err = svc.Overview(ctx, from, from.Add(-time.Hour))
	require.ErrorIs(t, err, service.ErrInvalidRange)
	_, err = svc.Overview(ctx, from.AddDate(-2, 0, 0), from)
	require.ErrorIs(t, err, service.ErrInvalidRange, "too many days")
}

func TestDevicesStatusDays(t *testing.T) {
	t.Parallel()
	svc, st := newDevices(t)
	ctx := context.Background()
	feed(st, "wr1", []storage.StatusEvent{
		{Register: "operating", At: at(2, 0), Code: 0x1015},
		{Register: "operating", At: at(2, 6), Code: 3},
	})
	from := time.UnixMilli(at(2, 0))
	regs, err := svc.StatusDays(ctx, "wr1", from, from.Add(24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, storage.ConnectionRegister, regs[0].Register)
	assert.Nil(t, regs[0].Last)
	i := slices.IndexFunc(regs, func(r service.RegisterStatus) bool { return r.Register == "operating" })
	require.Positive(t, i)
	op := regs[i]
	require.NotNil(t, op.Last)
	assert.Equal(t, int64(3), op.Last.Code)
	require.Len(t, op.Days, 1)
	assert.Equal(t, "fault", op.Days[0].Level)
	require.Len(t, op.Days[0].Spans, 2)
	assert.Equal(t, 18*time.Hour.Milliseconds(), op.Days[0].Spans[0].MS)
	assert.NotEmpty(t, op.Days[0].Spans[0].Texts)

	_, err = svc.StatusDays(ctx, "nope", from, from)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = svc.StatusDays(ctx, "wr1", from, from.Add(-time.Hour))
	require.ErrorIs(t, err, service.ErrInvalidRange)
	st.EXPECT().EachStatus(mock.Anything, "meter", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("boom"))
	_, err = svc.StatusDays(ctx, "meter", from, from.Add(time.Hour))
	require.ErrorContains(t, err, "boom")
}

func TestDevicesStatusTruncated(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		changes   int
		truncated bool
	}{{5000, false}, {5001, true}} {
		svc, st := newDevices(t)
		ev := make([]storage.StatusEvent, tc.changes, tc.changes+1)
		for i := range ev {
			ev[i] = storage.StatusEvent{Register: "operating", At: int64(10000 - i), Code: 3}
		}
		ev = append(ev, storage.StatusEvent{Register: "operating", At: -1, Code: 3})
		st.EXPECT().StatusEvents(mock.Anything, "wr1", int64(0), int64(20000), 5001).Return(ev, nil)
		got, truncated, err := svc.Status(context.Background(), "wr1", time.UnixMilli(0),
			time.UnixMilli(20000))
		require.NoError(t, err)
		assert.Equal(t, tc.truncated, truncated)
		want := 5001 // every change and the state at from
		if tc.truncated {
			want = 5000
		}
		assert.Len(t, got, want)
	}
}

// A register with ever new codes must not grow a day without end.
func TestDevicesStatusDaysManyStates(t *testing.T) {
	t.Parallel()
	svc, st := newDevices(t)
	ev := make([]storage.StatusEvent, 100)
	for i := range ev {
		ev[i] = storage.StatusEvent{
			Register: "operating", At: at(2, 0) + int64(i)*60_000, Code: int64(50000 + i),
		}
	}
	feed(st, "wr1", ev)
	from := time.UnixMilli(at(2, 0))
	regs, err := svc.StatusDays(context.Background(), "wr1", from, from.Add(time.Hour))
	require.NoError(t, err)
	i := slices.IndexFunc(regs, func(r service.RegisterStatus) bool { return r.Register == "operating" })
	require.Positive(t, i)
	spans := regs[i].Days[0].Spans
	assert.Len(t, spans, 21, "20 states and one for the rest of their level")
	var total int64
	for _, s := range spans {
		total += s.MS
	}
	assert.Equal(t, 24*time.Hour.Milliseconds(), total)
}

// One fault clears in the poll that brings another: the device was at fault throughout.
func TestDevicesOverviewDecidesOncePerPoll(t *testing.T) {
	t.Parallel()
	svc, st := newDevices(t)
	for _, id := range []string{"meter", "warp", "warp2"} {
		feed(st, id, nil)
	}
	feed(st, "wr1", []storage.StatusEvent{
		{Register: storage.ConnectionRegister, At: at(2, 1), Code: storage.ConnectionOnline},
		{Register: "operating", At: at(2, 1), Code: 0x1015},
		{Register: "operating", At: at(2, 5), Code: 3},
		{Register: "grid_fault", At: at(2, 5), Code: 1},
	})
	from := time.UnixMilli(at(2, 0))
	devs, err := svc.Overview(t.Context(), from, from)
	require.NoError(t, err)
	require.NotNil(t, devs[3].Last)
	assert.Equal(t, "fault", devs[3].Last.Level)
	assert.Equal(t, at(2, 1), devs[3].Last.At.UnixMilli(), "no change at 05:00")
}
