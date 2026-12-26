package collector

import (
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/mock"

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
