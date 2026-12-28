package logging

import (
	"bytes"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRingKeepsTheNewestLines(t *testing.T) {
	t.Parallel()
	r := &Ring{}
	buf := []byte("x\n")
	for i := range RingSize + 2 {
		buf = append(buf[:0], strconv.Itoa(i)+"\n"...)
		_, err := r.Write(buf)
		require.NoError(t, err)
	}
	lines := r.Lines()
	require.Len(t, lines, RingSize)
	assert.Equal(t, "2", string(lines[0]))
	assert.Equal(t, strconv.Itoa(RingSize+1), string(lines[RingSize-1]))
}

func TestRingTakesConcurrentWrites(t *testing.T) {
	t.Parallel()
	r := &Ring{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				_, _ = r.Write([]byte("line\n"))
				r.Lines()
			}
		})
	}
	wg.Wait()
	assert.Len(t, r.Lines(), 800)
}

func TestLoggerFillsTheRingAtItsLevel(t *testing.T) {
	t.Parallel()
	l, err := New(&bytes.Buffer{}, Settings{Level: "warn"})
	require.NoError(t, err)
	l.Info().Msg("hidden")
	l.Warn().Msg("kept")
	require.Len(t, l.Ring.Lines(), 1)
	assert.Contains(t, string(l.Ring.Lines()[0]), `"message":"kept"`)
}
