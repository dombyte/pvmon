//go:build simulation

package collector_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/collector"
)

// Chaos: the fixed scenarios have one fault each, real installations have several at once.
// Each run draws its faults from its own seed, so a failure repeats by its name.

const (
	chaosRuns     = 4  // per setup in make check
	chaosFullRuns = 40 // PVMON_SIM=full
)

func pick[T any](r *rand.Rand, v ...T) T { return v[r.IntN(len(v))] }

// between is a random time in [low, high).
func between(r *rand.Rand, low, high time.Duration) time.Duration {
	return low + time.Duration(r.Int64N(int64(high-low))).Truncate(simInterval)
}

// randomScenario draws faults over the two days of a run.
func randomScenario(seed uint64) scenario {
	r := rand.New(rand.NewPCG(seed, 0x9e3779b9))
	h, m := time.Hour, time.Minute
	sc := scenario{
		name: fmt.Sprintf("seed %d", seed),
		start: pick(r, time.Date(2026, 7, 10, 0, 0, 0, 0, berlin),
			time.Date(2026, 10, 25, 0, 0, 0, 0, berlin),
			time.Date(2026, 3, 29, 0, 0, 0, 0, berlin)),
		drift:  pick(r, 0, 0, -40*time.Second, 7*m),
		netted: r.IntN(3) == 0,
		every:  pick(r, 0, 0, 17*m, 47*m),
		flush:  pick(r, 0, 0, 2, 5),
	}
	for at := between(r, 0, 20*h); at < 44*h; at += between(r, 3*h, 20*h) {
		down := pick(r, m, 4*m, 20*m, 2*h, 5*h)
		if at+down > 44*h {
			break // the run ends at 49 h and checks up to 47 h
		}
		if r.IntN(2) == 0 {
			sc.down = append(sc.down, window{at, at + down})
		} else {
			sc.stops = append(sc.stops, stop{at: at, down: down, crash: r.IntN(3) == 0})
		}
		at += down
	}
	if r.IntN(3) == 0 {
		sc.spike = between(r, h, 40*h)
	}
	if r.IntN(3) == 0 {
		sc.glitch = between(r, h, 40*h)
	}
	counterFault(r, &sc)
	return sc
}

// counterFault draws long zeros or a reboot of the counters, or neither.
func counterFault(r *rand.Rand, sc *scenario) {
	switch {
	case r.IntN(3) == 0:
		at := between(r, time.Hour, 30*time.Hour)
		sc.zeros = window{at, at + pick(r, 20*time.Minute, time.Hour, 5*time.Hour)}
		sc.young = r.IntN(2) == 0
	case r.IntN(4) == 0:
		sc.reboot = between(r, time.Hour, 40*time.Hour)
	}
}

func TestSimulationChaos(t *testing.T) {
	t.Parallel()
	runs := chaosRuns
	if os.Getenv("PVMON_SIM") == "full" {
		runs = chaosFullRuns
	}
	stress := inlineProfile(t, stressProfile)
	for _, d := range simDevices(stress) {
		for i := range runs {
			sc := randomScenario(simSeed()*1000 + uint64(i))
			t.Run(d.name+"/"+sc.name, func(t *testing.T) {
				t.Parallel()
				s := newSim(t, d, sc).run(t)
				s.checkNoInvention(t)
				s.check(t)
				if t.Failed() {
					t.Logf("faults: %+v", sc)
				}
			})
		}
	}
}

// checkNoInvention holds whatever happens: pvmon may not know when energy flowed, or lose
// what no register keeps, but it never books energy that did not flow. Shares are
// estimates and netting moves energy between the two grid series.
func (s *sim) checkNoInvention(t *testing.T) {
	t.Helper()
	from, to := collector.Slot(s.first), collector.Slot(s.end)+1
	for _, sr := range s.series(t) {
		if sr.shared || sr.netted {
			continue
		}
		want := 0.0
		for slot := from; slot < to; slot++ {
			want += s.dev.truth[sr.key][slot]
		}
		got := sr.booked(from, to)
		assert.LessOrEqual(t, got, want+2*sr.tolerance()+0.002*math.Abs(want),
			"%s: more booked than produced", sr.key)
		for _, sp := range sr.spans {
			assert.GreaterOrEqual(t, sp.Wh, -1e-6, "%s: negative span", sr.key)
		}
	}
}
