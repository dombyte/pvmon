package maintenance_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/maintenance"
	"github.com/dombyte/pvmon/internal/storage"
	storagemocks "github.com/dombyte/pvmon/internal/storage/mocks"
)

// A reclassification is written with its audit entry.
func TestApplyReclass(t *testing.T) {
	t.Parallel()
	class := storage.SeriesClass{Role: "consumer", Category: "other"}
	st := storagemocks.NewMockCorrectionStore(t)
	st.EXPECT().Reclassify(mock.Anything, "wb", class, mock.Anything).RunAndReturn(
		func(_ context.Context, _ string, _ storage.SeriesClass, a *storage.AuditEntry,
		) ([]storage.StoredSeries, error) {
			assert.Equal(t, int64(1000), a.At)
			assert.Equal(t, "data_reclass", a.Action)
			assert.JSONEq(t, `{"meter":"wb","role":"consumer","category":"other"}`, a.Detail)
			return nil, nil
		})
	require.NoError(t, maintenance.ApplyReclass(context.Background(), st, time.Unix(1, 0),
		"wb", class))
}
