package collector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// weights is the weight map of s since from.
func weights(s *Shape, from time.Time) map[int64]float64 {
	w, _ := s.Weights(from, 0)
	return w
}

func TestShapeReportsUnexplainedEnergy(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	min := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	s := NewShape(1)
	s.Add(400, t0)
	s.Add(400, min(15))               // 100 Wh measured
	for _, m := range []int{30, 60} { // two outages, each followed by one reading
		s.Lose(min(m))
		s.Add(0, min(m))
	}
	w, lost := s.Weights(t0, 250)
	assert.InDelta(t, 100, w[Slot(t0)], 1e-9)
	assert.Equal(t, Energy{Wh: 150, From: min(15), To: min(60)}, lost,
		"what the power does not explain, from the first to the last outage")
	_, lost = s.Weights(t0, 80)
	assert.Zero(t, lost.Wh, "never negative")
	_, lost = s.Weights(min(60), 80)
	assert.True(t, lost.From.IsZero(), "no outage since from")
}

func TestShapeIntegratesOneDirection(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	s := NewShape(-1) // e.g. battery energy_in: negative power charges
	assert.Nil(t, weights(s, t0), "nothing covered yet")
	s.Add(-1000, t0)
	s.Add(-1000, t0) // same instant: ignored
	s.Add(-1000, t0.Add(30*time.Minute))
	s.Add(500, t0.Add(45*time.Minute)) // discharging: trapezoid of the clipped part
	w := weights(s, t0)
	require.NotNil(t, w)
	assert.InDelta(t, 250, w[Slot(t0)], 1e-9)
	assert.InDelta(t, 250, w[Slot(t0.Add(15*time.Minute))], 1e-9)
	assert.InDelta(t, 125, w[Slot(t0.Add(30*time.Minute))], 1e-9, "1 kW → 0 W over 15 min")
	_, lost := s.Weights(t0.Add(-time.Minute), 2000)
	assert.Equal(t, Energy{Wh: 2000 - 625, From: t0.Add(-time.Minute), To: t0}, lost,
		"the time before the first reading is unmeasured")
	late := weights(s, t0.Add(10*time.Minute))
	assert.InDelta(t, 250.0/3, late[Slot(t0)], 1e-9, "5 of the 15 covered minutes")
	assert.InDelta(t, 250, late[Slot(t0.Add(15*time.Minute))], 1e-9)
	assert.InDelta(t, 250, weights(s, t0)[Slot(t0)], 1e-9, "the shape itself is unchanged")
	s.Pin() // the reading at 12:30 may have started a reset
	pinned := weights(s, t0.Add(30*time.Minute))
	assert.InDelta(t, 125, pinned[Slot(t0.Add(30*time.Minute))], 1e-9,
		"all of the slot flowed after the pinned reading, not a share by time")
	s.Cut(t0.Add(45 * time.Minute))
	assert.Empty(t, weights(s, t0.Add(45*time.Minute)))
	_, lost = s.Weights(t0, 10)
	assert.Equal(t, t0.Add(45*time.Minute), lost.To, "a cut forgets the old span")
}

func TestAddShaped(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	to := t0.Add(40 * time.Minute) // the last slot is covered for 10 min
	c := 7.0
	e := Energy{Wh: 100, From: t0, To: to, Counter: &c}
	for name, tc := range map[string]struct {
		w    map[int64]float64
		want []float64
	}{
		"shaped":    {w: map[int64]float64{Slot(t0): 1, Slot(to): 3}, want: []float64{25, 0, 75}},
		"no weight": {w: map[int64]float64{Slot(t0) - 1: 5}, want: []float64{37.5, 37.5, 25}},
		"nil":       {want: []float64{37.5, 37.5, 25}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := NewAccumulator()
			a.AddShaped(1, e, tc.w)
			b := a.Batch(0)
			require.Len(t, b.Energy, len(tc.want), "every slot of the span gets a row")
			for i, want := range tc.want {
				assert.InDelta(t, want, b.Energy[i].Wh, 1e-9, i)
			}
			assert.Nil(t, b.Energy[0].Counter)
			assert.Equal(t, &c, b.Energy[2].Counter, "the counter ends the last slot")
		})
	}
}
