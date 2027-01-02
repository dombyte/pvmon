package collector_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
)

// Regression: a counter that the device refreshes less often than pvmon polls it was
// dropped as a jump, because only the time since the last read counted.
func TestSlowlyRefreshedCounterIsBooked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ watts float64 }{"3 kW": {3000}, "8 kW": {8000}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base, at := 1000.0, moreStart
			l := collector.NewLifetime(collector.CounterConfig{Resolution: 1, MaxPower: 10000},
				&base, at)
			v, booked := base, 0.0
			for i := 1; i <= 121; i++ {
				at = at.Add(5 * time.Second)
				if i%12 == 0 && i < 121 {
					v += tc.watts / 60
				}
				booked += l.Update(v, at).Wh
			}
			assert.InDelta(t, v-base, booked, 0.001)
		})
	}
}

// A jump that no step explains is still dropped, and it says so.
func TestDroppedJumpIsLost(t *testing.T) {
	t.Parallel()
	base, at := 1000.0, moreStart
	l := collector.NewLifetime(collector.CounterConfig{Resolution: 1, MaxPower: 10000}, &base, at)
	l.Update(base, at.Add(time.Hour))
	l.Update(base+50_000, at.Add(time.Hour+5*time.Second))
	d := l.Update(base+50_000, at.Add(time.Hour+10*time.Second))
	assert.True(t, d.Lost)
	assert.Zero(t, d.Wh)
}

// Regression: a meter that reads another register than before booked the difference
// between the two counters as energy.
func TestAnotherRegisterBooksNoDifference(t *testing.T) {
	t.Parallel()
	other := nettingProfile(1)
	for name, tc := range map[string]struct {
		profile string
		unit    int
	}{
		"scale corrected": {profile: scaled(other), unit: 1},
		"other unit":      {profile: other, unit: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
				return gridWords(500_000, 300_000, 0), nil
			}}
			build := func(profile string, unit int) *collector.Collector {
				s := buildSite(t, inlineProfile(t, profile),
					map[string]site.DeviceSpec{"d1": {Unit: unit, Netting: "meter"}},
					map[string]site.MeterSpec{"grid": {Device: "d1", Source: "grid"}})
				return e.build(t, s, map[string]collector.Source{"d1": src})
			}
			e.runStopped(t, build(other, 1), moreStart.Add(5*time.Minute))
			e.runStopped(t, build(tc.profile, tc.unit), moreStart.Add(40*time.Minute))

			from, to := moreStart.Add(-time.Hour), moreStart.Add(time.Hour)
			assert.InDelta(t, 0, e.total(t, "grid", "energy_in", from, to).Wh, 0)
			assert.InDelta(t, 0, e.total(t, "grid", "energy_out", from, to).Wh, 0)
		})
	}
}

// scaled reads the counters with another scale.
func scaled(profile string) string {
	return strings.ReplaceAll(profile, "unit: Wh, counter", "scale: 2, unit: Wh, counter")
}

// The same for a daily counter.
func TestSlowlyRefreshedDailyCounterIsBooked(t *testing.T) {
	t.Parallel()
	at := moreStart
	base := 1000.0
	d := collector.NewDaily(collector.CounterConfig{Resolution: 1, MaxPower: 10000}, &base, at)
	g := collector.NewGroup([]*collector.Daily{d}, 0, time.UTC, at, time.Time{})
	v, booked := base, 0.0
	for i := 1; i <= 121; i++ {
		at = at.Add(5 * time.Second)
		if i%12 == 0 && i < 121 {
			v += 8000.0 / 60
		}
		booked += g.Update(at, false, []collector.Reading{{Value: v, Valid: true}})[0].Wh
	}
	assert.InDelta(t, v-base, booked, 0.001)
}

// Every change of what a series is read from is recorded, an unchanged one is not.
func TestSeriesSourceIsRecorded(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	src := &fnSource{clock: e.clock, f: func(time.Time) (map[int]uint16, error) {
		return gridWords(1, 1, 0), nil
	}}
	for i, unit := range []int{1, 1, 2} {
		s := oneDevice(t, nettingProfile(1), site.DeviceSpec{Unit: unit}, "grid")
		c := e.build(t, s, map[string]collector.Source{"d1": src})
		e.runStopped(t, c, moreStart.Add(time.Duration(i+1)*time.Hour))
	}
	var rows int
	require.NoError(t, e.db.QueryRow(`SELECT count(*) FROM series_source s
		JOIN series x ON x.id=s.series_id WHERE x.channel='energy_in'`).Scan(&rows))
	assert.Equal(t, 2, rows)
}

// One bad reading of an idle counter is never energy, and no reset.
func TestOneBadReadingAfterIdleIsNotBooked(t *testing.T) {
	t.Parallel()
	at, base := moreStart, 20_000.0
	cfg := collector.CounterConfig{Resolution: 100, MaxPower: 23000}
	l := collector.NewLifetime(cfg, &base, at)
	booked := 0.0
	for i, v := range []float64{20_000, 20_000, 21_500, 20_000, 20_000} {
		booked += l.Update(v, at.Add(time.Hour+time.Duration(i)*5*time.Second)).Wh
	}
	assert.Zero(t, booked)
}

// Regression: a daily counter kept a held reading, so a second bad one hours later
// confirmed it.
func TestTwoBadReadingsApartBookNothing(t *testing.T) {
	t.Parallel()
	at, base := moreStart, 20_000.0
	d := collector.NewDaily(collector.CounterConfig{Resolution: 100, MaxPower: 23000}, &base, at)
	g := collector.NewGroup([]*collector.Daily{d}, 0, time.UTC, at, time.Time{})
	booked := 0.0
	for i := 1; i <= 1500; i++ {
		at = at.Add(5 * time.Second)
		v := base
		if i == 10 || i == 730 {
			v = 21_500
		}
		booked += g.Update(at, false, []collector.Reading{{Value: v, Valid: true}})[0].Wh
	}
	assert.Zero(t, booked)
}

// Regression: a counter step that was held for one poll made method 2 skip that poll and
// book the whole step again from the counters.
func TestNettingSlowlyRefreshedCounterIsBookedOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t, moreStart)
	s := oneDevice(t, nettingProfile(10), site.DeviceSpec{Unit: 1, Netting: "app"}, "grid")
	src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
		sec := int(now.Sub(moreStart).Seconds()) / 60 * 60 // 8 kW, counter refreshed each 60 s
		wh := uint32(8000*sec/3600) / 10 * 10
		return gridWords(100_000+wh, 100_000, 8000), nil
	}}
	e.runStopped(t, e.build(t, s, map[string]collector.Source{"d1": src}),
		moreStart.Add(time.Hour))
	from, to := moreStart.Add(-time.Hour), moreStart.Add(2*time.Hour)
	assert.InDelta(t, 8000, e.total(t, "grid", "energy_in", from, to).Wh, 40)
	assert.Zero(t, e.total(t, "grid", "energy_out", from, to).Wh)
}

// Regression: a clear drop kept a held jump, so the same bad value after it confirmed it.
func TestBadReadingAroundADropBooksNothing(t *testing.T) {
	t.Parallel()
	at, base := moreStart, 20_000.0
	l := collector.NewLifetime(collector.CounterConfig{Resolution: 100, MaxPower: 23000}, &base, at)
	booked := 0.0
	read := func(v float64) {
		at = at.Add(5 * time.Second)
		booked += l.Update(v, at).Wh
	}
	for range 100 { // idle, so that the jump fits into the time since the last change
		read(20_000)
	}
	for _, v := range []float64{21_500, 100, 21_500, 20_000} {
		read(v)
	}
	assert.Zero(t, booked)
}
