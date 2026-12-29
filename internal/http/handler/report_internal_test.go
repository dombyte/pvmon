package handler

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/report"
)

// A file that cannot be rendered answers with the error shape, not with a cut file.
func TestDownloadRenderFailure(t *testing.T) {
	t.Parallel()
	h := &Report{log: zerolog.Nop()}
	rec := httptest.NewRecorder()
	h.download(rec, report.Report{}, "pdf", "application/pdf", func(b *bytes.Buffer) error {
		b.WriteString("%PDF half")
		return errors.New("no glyph")
	})
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Empty(t, rec.Header().Get("Content-Disposition"))
	assert.NotContains(t, rec.Body.String(), "%PDF")
}
