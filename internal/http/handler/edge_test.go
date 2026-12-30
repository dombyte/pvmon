package handler_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/auth"
	"github.com/dombyte/pvmon/internal/http/handler"
	"github.com/dombyte/pvmon/internal/http/handler/mocks"
	"github.com/dombyte/pvmon/internal/service"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

type brokenClose struct{ io.Reader }

func (brokenClose) Close() error { return errors.New("close failed") }

// A client that leaves or a copy that does not close is logged; nothing else can be done.
func TestBrokenWritesAreLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	log := zerolog.New(&logs)
	get := func(h http.Handler, url string) {
		h.ServeHTTP(failWriter{httptest.NewRecorder()},
			httptest.NewRequest(http.MethodGet, url, nil))
	}

	cs := mocks.NewMockConfigService(t)
	cs.EXPECT().Export(mock.Anything).Return([]byte("a: 1"), nil)
	get(http.HandlerFunc(handler.NewConfig(cs, mocks.NewMockProfileLister(t), log).Export), "/")
	assert.Contains(t, logs.String(), "write export")

	rs := mocks.NewMockReportService(t)
	rs.EXPECT().Build(mock.Anything, service.ReportQuery{}).Return(sampleReport(), nil)
	rh, err := handler.NewReport(rs, info, clocktest.New(time.Unix(0, 0)), log)
	require.NoError(t, err)
	get(rh, "/api/v1/report?format=csv")
	assert.Contains(t, logs.String(), "write report")

	get(handler.NewStatic(fstest.MapFS{"index.html": {Data: []byte("<p>")}}, log), "/")
	assert.Contains(t, logs.String(), "write index.html")

	svc := mocks.NewMockAuthService(t)
	svc.EXPECT().ConfirmBackup(mock.Anything, admin(), "pw", "").Return(nil)
	ah, err := handler.NewAuth(svc, false, clocktest.New(time.Unix(0, 0)), time.UTC, log)
	require.NoError(t, err)
	src := mocks.NewMockBackupSource(t)
	src.EXPECT().Copy(mock.Anything).Return(handler.BackupFile{
		Name: "p.db", Size: 1, Body: brokenClose{strings.NewReader("x")},
	}, nil)
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"password":"pw"}`))
	req = req.WithContext(auth.WithPrincipal(req.Context(), admin()))
	ah.Backup(src)(httptest.NewRecorder(), req)
	assert.Contains(t, logs.String(), "close database copy")
}

// RFC 3339 bounds are taken as they are, a date of to includes its day, and without from
// the range is the 30 days up to to.
func TestAuditRangeBounds(t *testing.T) {
	t.Parallel()
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return v
	}
	cases := []struct{ name, query, from, to string }{
		{
			"instants", "from=2026-01-01T06:00:00Z&to=2026-01-01T12:00:00Z",
			"2026-01-01T06:00:00Z", "2026-01-01T12:00:00Z",
		},
		{"past to only", "to=2026-03-01", "2026-01-31T00:00:00+01:00", "2026-03-02T00:00:00+01:00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, svc := authHandler(t, false)
			svc.EXPECT().Audit(mock.Anything,
				mock.MatchedBy(func(v time.Time) bool { return v.Equal(at(tc.from)) }),
				mock.MatchedBy(func(v time.Time) bool { return v.Equal(at(tc.to)) }),
			).Return(nil, nil)
			rec := httptest.NewRecorder()
			h.Audit(rec, httptest.NewRequest(http.MethodGet, "/api/v1/audit?"+tc.query, nil))
			assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}

// A body above 64 KiB is refused before a service sees it.
func TestLargeBodiesAreRefused(t *testing.T) {
	t.Parallel()
	body := `{"name":"` + strings.Repeat("x", 64<<10) + `"}`
	h, _ := authHandler(t, false)
	assert.Equal(t, http.StatusBadRequest, call(h.Login, http.MethodPost, body, nil).Code)
	c := handler.NewConfig(mocks.NewMockConfigService(t), nil, zerolog.Nop())
	assert.Equal(t, http.StatusBadRequest,
		call(c.PutSettings, http.MethodPut, body, asAdmin).Code)
}
