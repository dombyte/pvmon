package ws

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A failed write ends the connection.
func TestWriteFailureKillsTheClient(t *testing.T) {
	t.Parallel()
	conns := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err == nil {
			conns <- conn
		}
	}))
	t.Cleanup(srv.Close)
	peer := dial(t, srv)
	conn := <-conns
	require.NoError(t, peer.CloseNow())
	require.NoError(t, conn.CloseNow())

	var logs bytes.Buffer
	killed := false
	c := newClient(func() { killed = true })
	c.send(simpleMsg{Type: typePong})
	(&Handler{log: zerolog.New(&logs)}).write(context.Background(), conn, c)
	assert.True(t, killed)
	assert.Contains(t, logs.String(), "websocket write")
}
