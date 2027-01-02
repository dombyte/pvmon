package storage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A flush removes the readings it books in the same transaction, and no others.
func TestFlushRemovesReplayedReadings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, _ := newStorage(t)
	c := st.Collector()
	for _, d := range []string{"a", "a", "a", "b"} {
		require.NoError(t, c.AddPending(ctx, PendingPoll{
			Device: d, Boot: "x", Up: 1, At: 2, Source: "s", Raw: []byte(`{}`),
		}))
	}
	all, err := c.Pending(ctx, "a")
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, PendingPoll{
		ID: all[0].ID, Device: "a", Boot: "x", Up: 1, At: 2, Source: "s",
		Raw: []byte(`{}`),
	}, all[0])
	require.NoError(t, c.Flush(ctx, Batch{Replayed: []Replayed{{Device: "a", UpTo: all[1].ID}}}))
	left, err := c.Pending(ctx, "a")
	require.NoError(t, err)
	assert.Equal(t, all[2:], left)
	other, err := c.Pending(ctx, "b")
	require.NoError(t, err)
	assert.Len(t, other, 1)
}
