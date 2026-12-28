package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/handler/mocks"
)

func TestLogs(t *testing.T) {
	t.Parallel()
	src := mocks.NewMockLogSource(t)
	src.EXPECT().Lines().Return([][]byte{[]byte(`{"level":"warn"}`), []byte("torn{")})
	w := httptest.NewRecorder()
	handler.NewLogs(src, zerolog.Nop()).
		ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"entries":[{"level":"warn"}]}`, w.Body.String())
}
