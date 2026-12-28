package collector

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	healthmocks "github.com/dombyte/pvmon/internal/health/mocks"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	storagemocks "github.com/dombyte/pvmon/internal/storage/mocks"
)

// A status is written only on change: a failed write must be repeated.
func TestFailedStatusWriteIsRetried(t *testing.T) {
	t.Parallel()
	store := storagemocks.NewMockCollectorStore(t)
	c := &Collector{d: Deps{Store: store, Log: zerolog.Nop()}}
	ev := []storage.StatusEvent{{Device: "a", Register: "x", At: 1, Code: 2}}
	store.EXPECT().AddStatus(mock.Anything, ev).Return(errors.New("busy")).Once()
	store.EXPECT().AddStatus(mock.Anything, ev).Return(nil).Once()
	c.saveStatus(context.Background(), ev)
	c.saveStatus(context.Background(), nil)
	c.saveStatus(context.Background(), nil)
}

// A rebuilt collector must not report an unreachable device online within the grace.
func TestFailedPollReportsNoOnlineState(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	c := &Collector{d: Deps{Reporter: healthmocks.NewMockReporter(t), Log: zerolog.Nop()}}
	r := &deviceRun{
		dev: &site.Device{ID: "a", Interval: time.Minute}, failed: true, lastOK: now, conn: -1,
	}
	_, store := c.reportDevice(r, now, errors.New("timeout"))
	assert.Empty(t, r.state)
	assert.False(t, store, "no online in the connection history either")
}
