package handler_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/auth"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/handler/mocks"
)

func TestBackup(t *testing.T) {
	t.Parallel()
	const body = `{"password":"pw"}`
	tests := []struct {
		name      string
		confirm   error
		copyErr   error
		status    int
		wantInner string
	}{
		{"file", nil, nil, http.StatusOK, "SQLite"},
		{"wrong password", auth.ErrBadCredential, nil, http.StatusForbidden, "wrong_password"},
		{"token", auth.ErrSessionRequired, nil, http.StatusForbidden, "forbidden"},
		{
			"limit", &auth.RateLimitError{RetryAfter: 1}, nil, http.StatusTooManyRequests,
			"rate_limited",
		},
		{"busy", nil, handler.ErrBackupBusy, http.StatusConflict, "backup_busy"},
		{"failed", nil, errors.New("disk full"), http.StatusInternalServerError, "internal"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, svc := authHandler(t, false)
			svc.EXPECT().ConfirmBackup(mock.Anything, admin(), "pw", "").Return(tc.confirm)
			src := mocks.NewMockBackupSource(t)
			if tc.confirm == nil {
				src.EXPECT().Copy(mock.Anything).Return(handler.BackupFile{
					Name: "p.db", Size: 6, Body: io.NopCloser(strings.NewReader("SQLite")),
				}, tc.copyErr)
			}
			rec := call(h.Backup(src), http.MethodPost, body, asAdmin)
			assert.Equal(t, tc.status, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.wantInner)
			if tc.status == http.StatusOK {
				assert.Equal(t, `attachment; filename="p.db"`,
					rec.Header().Get("Content-Disposition"))
				assert.Equal(t, "6", rec.Header().Get("Content-Length"))
			}
		})
	}
}

func TestBackupRefusesABrokenBody(t *testing.T) {
	t.Parallel()
	h, _ := authHandler(t, false)
	rec := call(h.Backup(mocks.NewMockBackupSource(t)), http.MethodPost, "{", asAdmin)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// endless is a copy that no client buffer can take.
type endless struct{ closed chan struct{} }

func (e endless) Read(p []byte) (int, error) { return len(p), nil }

func (e endless) Close() error {
	close(e.closed)
	return nil
}

func TestBackupEndsAStalledDownloadOnStop(t *testing.T) {
	t.Parallel()
	h, svc := authHandler(t, false)
	svc.EXPECT().ConfirmBackup(mock.Anything, admin(), "pw", "").Return(nil)
	stopping := make(chan struct{})
	body := endless{make(chan struct{})}
	src := mocks.NewMockBackupSource(t)
	src.EXPECT().Copy(mock.Anything).Return(handler.BackupFile{
		Name: "p.db", Size: 1 << 40, Body: body, Stopping: stopping,
	}, nil)
	f := h.Backup(src)
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { f(w, asAdmin(r)) }))
	t.Cleanup(srv.Close)
	res, err := http.Post(srv.URL, "application/json", strings.NewReader(`{"password":"pw"}`))
	require.NoError(t, err)
	defer res.Body.Close() // never read: the client stalls
	close(stopping)
	select {
	case <-body.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the download did not end")
	}
}

// A client that leaves must not keep the next download waiting for its copy.
func TestBackupCopyEndsWithTheClient(t *testing.T) {
	t.Parallel()
	h, svc := authHandler(t, false)
	svc.EXPECT().ConfirmBackup(mock.Anything, admin(), "pw", "").Return(nil)
	src := mocks.NewMockBackupSource(t)
	src.EXPECT().Copy(mock.Anything).RunAndReturn(
		func(ctx context.Context) (handler.BackupFile, error) {
			return handler.BackupFile{}, ctx.Err()
		})
	f := h.Backup(src)
	rec := call(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		f(w, r.WithContext(ctx))
	}, http.MethodPost, `{"password":"pw"}`, asAdmin)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
