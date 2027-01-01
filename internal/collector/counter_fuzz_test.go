package collector

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

var fuzzCounter = CounterConfig{Resolution: 1, MaxPower: 10000}

// An honest counter, read at any pace and across gaps, is booked exactly (AGENTS.md 5.1).
func FuzzHonestCounter(f *testing.F) {
	f.Add([]byte{5, 10, 0, 0, 0, 1, 255, 255, 1, 200, 9, 0})
	f.Fuzz(func(t *testing.T, steps []byte) {
		l := NewLifetime(fuzzCounter, nil, time.Time{})
		const start = 1000
		at, v, booked := sec(0), float64(start), 0.0
		l.Update(v, at)
		for ; len(steps) >= 2; steps = steps[2:] {
			wait := 1 + int(steps[0])*3
			at = at.Add(time.Duration(wait) * time.Second)
			// What MaxPower can add in the wait.
			most := int(fuzzCounter.MaxPower) * wait / 3600
			v += float64(int(steps[1]) * most / math.MaxUint8)
			d := l.Update(v, at)
			assert.False(t, d.Lost, "an honest counter loses nothing")
			booked += d.Wh
		}
		assert.InDelta(t, v-start, booked, 1e-6)
	})
}

// Whatever a device sends, a counter never books a negative or impossible energy.
func FuzzAnyCounter(f *testing.F) {
	f.Add([]byte{5, 0, 0, 3, 232, 200, 255, 255, 255, 255, 1, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, readings []byte) {
		l := NewLifetime(fuzzCounter, nil, time.Time{})
		d := NewDaily(fuzzCounter, nil, time.Time{})
		at := sec(0)
		for ; len(readings) >= 5; readings = readings[5:] {
			at = at.Add(time.Duration(1+int(readings[0])*60) * time.Second)
			v := float64(binary.BigEndian.Uint32(readings[1:]))
			gap := readings[0]%2 == 0
			for _, got := range []Delta{
				l.Update(v, at), d.update(v, at, false, false, gap),
			} {
				assert.GreaterOrEqual(t, got.Wh, 0.0)
				assert.False(t, math.IsInf(got.Wh, 0) || math.IsNaN(got.Wh))
			}
		}
	})
}
