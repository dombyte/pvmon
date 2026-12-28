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
	lines, _, _ := r.Since("")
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
				r.Since("")
			}
		})
	}
	wg.Wait()
	lines, _, _ := r.Since("")
	assert.Len(t, lines, 800)
}

func TestLoggerFillsTheRingAtItsLevel(t *testing.T) {
	t.Parallel()
	l, err := New(&bytes.Buffer{}, Settings{Level: "warn"})
	require.NoError(t, err)
	l.Info().Msg("hidden")
	l.Warn().Msg("kept")
	lines, _, _ := l.Ring.Since("")
	require.Len(t, lines, 1)
	assert.Contains(t, string(lines[0]), `"message":"kept"`)
}

func TestRingContinuesFromACursor(t *testing.T) {
	t.Parallel()
	r := &Ring{run: "a"}
	write := func(n int) {
		for range n {
			_, _ = r.Write([]byte("line\n"))
		}
	}
	write(2)
	lines, next, follows := r.Since("")
	assert.Len(t, lines, 2)
	assert.False(t, follows)
	write(1)
	lines, next, follows = r.Since(next)
	assert.Len(t, lines, 1)
	assert.True(t, follows)
	lines, _, follows = r.Since(next)
	assert.Empty(t, lines)
	assert.True(t, follows)
	for _, cursor := range []string{"b:1", "a:99", "a:x", "a:-9223372036854775808"} {
		lines, _, follows = r.Since(cursor)
		assert.Len(t, lines, 3, cursor)
		assert.False(t, follows, cursor)
	}
	write(RingSize)
	lines, _, follows = r.Since(next)
	assert.Len(t, lines, RingSize)
	assert.True(t, follows, "nothing between the cursor and the oldest line is lost")
	write(1)
	_, _, follows = r.Since(next)
	assert.False(t, follows)
}
