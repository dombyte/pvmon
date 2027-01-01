package collector

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	storagemocks "github.com/dombyte/pvmon/internal/storage/mocks"
	"github.com/dombyte/pvmon/internal/util"
)

func waitingRun() *deviceRun {
	return &deviceRun{
		dev: &site.Device{ID: "d"}, plan: &devicePlan{reads: "s"},
		waiting: &storage.PendingPoll{},
	}
}

// A new reading must not be booked before the waiting ones that could not be read: it
// waits too.
func TestUnreadableWaitingReadingsKeepTheNewOne(t *testing.T) {
	t.Parallel()
	busy := errors.New("busy")
	store := storagemocks.NewMockCollectorStore(t)
	store.EXPECT().Pending(mock.Anything, "d").Return(nil, busy)
	store.EXPECT().AddPending(mock.Anything, mock.Anything).Return(nil)
	c := &Collector{d: Deps{Store: store, Log: zerolog.Nop()}}
	r := waitingRun()
	res := c.confirmed(context.Background(), r, polled{at: time.Unix(0, 0)},
		util.Machine{Synced: true})
	assert.Empty(t, res.statusEvents)
	assert.NotNil(t, r.waiting)
	require.ErrorIs(t, c.resume(context.Background(), r), busy)
}

func TestDamagedWaitingReadingIsLeftOut(t *testing.T) {
	t.Parallel()
	c := &Collector{d: Deps{Log: zerolog.Nop()}}
	res := c.bookStored(waitingRun(), []byte("{"), time.Unix(0, 0), 0)
	assert.Equal(t, pollResult{}, res)
}

func TestCounterBookkeeping(t *testing.T) {
	t.Parallel()
	assert.Equal(t, storage.FlagGap, flagsOf(Delta{Lost: true}))
	// A state of an older release has no time of its last reading: its base has one.
	assert.Equal(t, time.UnixMilli(5), lastRead(storage.CounterState{At: 5}))
	assert.Equal(t, time.UnixMilli(9), lastRead(storage.CounterState{At: 5, Seen: 9}))
	// Another value ID reads something else: the counter base must not be taken over.
	d := &site.Device{Profile: &profile.Loaded{Profile: &profile.Profile{}}}
	with := func(id int) string {
		return counterSource(d, ref{}, profile.Channel{ValueID: &profile.ValueID{ID: id}})
	}
	assert.NotEqual(t, with(1), with(2))
}
