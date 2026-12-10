package collector_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/collector"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// fineGridProfile has an export counter with a 0.1 Wh resolution, as a Shelly Pro 3EM.
const fineGridProfile = profHead + `  grid:
    role: grid
    channels:
      power: { addr: 104, type: i32, unit: W }
      energy_out: { addr: 101, type: u16, scale: 0.1, unit: Wh, counter: lifetime }
`

// TestSmallStepWithoutFlowIsNoSpan: the export counter moves after an idle hour while no
// power sample shows export (a blip between two polls, while the house imports). A small step goes into the slot of
// its poll; a large one has no known time and stays a span.
func TestSmallStepWithoutFlowIsNoSpan(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		tenths uint16 // counter step in 0.1 Wh
		spans  int
	}{
		"0.1 Wh": {tenths: 1},
		"10 Wh":  {tenths: 100},
		"50 Wh":  {tenths: 500, spans: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, moreStart)
			r := &coarseRun{
				e: e, s: oneDevice(t, fineGridProfile, site.DeviceSpec{Unit: 1}, "grid"),
			}
			src := &fnSource{clock: e.clock, f: func(now time.Time) (map[int]uint16, error) {
				counter := uint16(1000)
				if !now.Before(minutes(70)) {
					counter += c.tenths
				}
				return map[int]uint16{101: counter, 104: 0, 105: 500}, nil // 500 W import: no export
			}}
			e.runStopped(t, e.build(t, r.s, map[string]collector.Source{"d1": src}), minutes(90))

			require.Len(t, e.spans(t, "grid", "energy_out", moreStart, minutes(90)), c.spans)
			if c.spans > 0 {
				return
			}
			want := float64(c.tenths) / 10
			assert.InDelta(t, want, r.e.total(t, "grid", "energy_out", minutes(60), minutes(75)).Wh,
				1e-9)
			for _, b := range e.buckets(t, "grid", "energy_out", moreStart, minutes(90)) {
				assert.Zero(t, b.Flags&storage.FlagUnplaced, "slot %d", b.Slot)
			}
		})
	}
}
