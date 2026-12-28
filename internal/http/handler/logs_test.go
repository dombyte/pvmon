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
	src.EXPECT().Since("a:1").
		Return([][]byte{[]byte(`{"level":"warn"}`), []byte("torn{")}, "a:3", true)
	w := httptest.NewRecorder()
	handler.NewLogs(src, zerolog.Nop()).
		ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/logs?after=a:1", nil))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.JSONEq(t, `{"entries":[{"level":"warn"}],"cursor":"a:3","reset":false}`, w.Body.String())
}
