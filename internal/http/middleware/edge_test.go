package middleware_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/dombyte/pvmon/internal/auth"
	"github.com/dombyte/pvmon/internal/http/middleware"
	"github.com/dombyte/pvmon/internal/http/middleware/mocks"
)

type gone struct{ *httptest.ResponseRecorder }

func (gone) Write([]byte) (int, error) { return 0, http.ErrHandlerTimeout }

// A client that left is no error of pvmon: both lines stay below the default level.
func TestClientThatLeftIsNoError(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	a := mocks.NewMockAuthenticator(t)
	a.EXPECT().AuthenticateToken(mock.Anything, "t").Return(auth.Principal{}, context.Canceled)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer t")
	middleware.Authenticate(a, zerolog.New(&logs), http.NotFoundHandler()).
		ServeHTTP(gone{httptest.NewRecorder()}, req)
	assert.Contains(t, logs.String(), `"level":"debug"`)
	assert.Contains(t, logs.String(), "write response")
	assert.NotContains(t, logs.String(), `"level":"error"`)
}
