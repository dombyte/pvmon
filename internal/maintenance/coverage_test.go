package maintenance

import (
	"context"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/storage/mocks"
)

func TestApplyCorrectionWritesItsAudit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		c      storage.Correction
		action string
	}{
		{storage.Correction{Meter: "grid", Channel: "power", From: 0, To: 1}, "data_exclude"},
		{storage.Correction{Meter: "grid", Swap: true, From: 0, To: 1}, "data_swap"},
	} {
		st := mocks.NewMockCorrectionStore(t)
		var audit storage.AuditEntry
		st.EXPECT().Correct(mock.Anything, tc.c, mock.Anything).
			Run(func(_ context.Context, _ storage.Correction, a storage.AuditEntry) { audit = a }).
			Return(nil)
		require.NoError(t, ApplyCorrection(context.Background(), st, now, tc.c))
		assert.Equal(t, tc.action, audit.Action)
		assert.Equal(t, "cli", audit.Actor)
		assert.Equal(t, now.UnixMilli(), audit.At)
		assert.Contains(t, audit.Detail, `"to":"1970-01-01T00:15:00Z"`)
	}
}

func TestLockError(t *testing.T) {
	t.Parallel()
	require.ErrorIs(t, lockError(syscall.EWOULDBLOCK), ErrLocked)
	err := lockError(syscall.ENOLCK)
	require.ErrorIs(t, err, syscall.ENOLCK)
	assert.NotErrorIs(t, err, ErrLocked)
}

// A period too short to be a date is no part of any month.
func TestPeriodSumsSkipsNonDates(t *testing.T) {
	t.Parallel()
	got := periodSums(LevelMonthly, []SolisValue{
		{Base: "a", Period: "x", KWh: 1}, {Base: "a", Period: "2026-03-01", KWh: 2},
	})
	assert.Equal(t, map[string]periodSum{"a|2026-03": {kwh: 2, days: 1}}, got)
}

func TestWrapRows(t *testing.T) {
	t.Parallel()
	require.NoError(t, wrapRows(nil))
	require.ErrorIs(t, wrapRows(syscall.EIO), syscall.EIO)
}
