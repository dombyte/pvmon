package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/dombyte/pvmon/internal/auth"
)

// ErrBackupBusy means that another database download runs.
var ErrBackupBusy = errors.New("handler: a database download is running")

// downloadTimeout replaces the write timeout of the server for a download: a database is
// too large for app.request_timeout on a slow link.
const downloadTimeout = 30 * time.Minute

// BackupFile is a verified copy of the database; Close releases it.
type BackupFile struct {
	Name string
	Size int64
	Body io.ReadCloser
	// Stopping is closed when pvmon stops.
	Stopping <-chan struct{}
}

// BackupSource copies the database.
type BackupSource interface {
	Copy(ctx context.Context) (BackupFile, error)
}

// Backup serves POST /api/v1/backup: the database as a file, for a logged-in admin who
// types the password again.
func (h *Auth) Backup(src BackupSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req passwordRequest
		if !h.decode(w, r, &req) {
			return
		}
		err := h.svc.ConfirmBackup(r.Context(), h.actor(r), req.Password,
			auth.ClientFrom(r.Context()).IP)
		// Not 401: the session is fine, and the UI would leave for the login page.
		if errors.Is(err, auth.ErrBadCredential) {
			h.fail(w, apiError{http.StatusForbidden, "wrong_password", "wrong password", nil})
			return
		}
		if err != nil {
			h.writeError(w, err)
			return
		}
		h.sendBackup(w, r, src)
	}
}

func (h *Auth) sendBackup(w http.ResponseWriter, r *http.Request, src BackupSource) {
	// Before the copy: it can use up the write timeout of the server.
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(downloadTimeout)); err != nil {
		h.log.Debug().Err(err).Msg("extend write deadline")
	}
	// The server sets no request timeout on this route: a large database takes longer to
	// copy and check. The copy ends when the client leaves or pvmon stops.
	ctx, cancel := context.WithTimeout(r.Context(), downloadTimeout)
	defer cancel()
	f, err := src.Copy(ctx)
	if errors.Is(err, ErrBackupBusy) {
		h.fail(w, apiError{http.StatusConflict, "backup_busy", "a download is running", nil})
		return
	}
	if err != nil {
		logError(h.log, err).Err(err).Msg("database download")
		h.fail(w, apiError{
			http.StatusInternalServerError, "internal", "the database cannot be copied", nil,
		})
		return
	}
	defer func() {
		if err := f.Body.Close(); err != nil {
			h.log.Warn().Err(err).Msg("close database copy")
		}
	}()
	defer abortOnStop(rc, f.Stopping)()
	head := w.Header()
	head.Set("Content-Type", "application/vnd.sqlite3")
	head.Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	head.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	head.Set("Cache-Control", "no-store")
	if _, err := io.Copy(w, f.Body); err != nil {
		h.log.Warn().Err(err).Msg("database download cut off")
	}
}

// abortOnStop ends the writing when pvmon stops: a client that stalls would else hold up
// the shutdown. Call the result before the handler returns.
func abortOnStop(rc *http.ResponseController, stopping <-chan struct{}) func() {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		select {
		case <-stopping:
			_ = rc.SetWriteDeadline(time.Now()) //nolint:errcheck // nothing else can end it
		case <-done:
		}
	})
	return func() {
		close(done)
		wg.Wait()
	}
}
