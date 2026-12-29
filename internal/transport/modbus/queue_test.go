package modbus_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/transport/modbus"
	"github.com/dombyte/pvmon/internal/transport/modbus/mocks"
	"github.com/dombyte/pvmon/internal/util/clocktest"
)

// fill queues abandoned requests until the queue is full. No worker runs yet.
func fill(t *testing.T, c *modbus.Conn) {
	t.Helper()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for range 200 { // send and ctx are both ready: select picks either
		_, err := c.Read(canceled, 2, modbus.FuncInput, 0, 1)
		require.ErrorIs(t, err, context.Canceled)
	}
}

// Callers that give up are never sent to the bus, and a full queue does not hold them.
func TestCallersGiveUp(t *testing.T) {
	t.Parallel()
	opener := mocks.NewMockOpener(t)
	c, err := modbus.New(modbus.Settings{Address: "tcp://x:502", Timeout: time.Second},
		clocktest.New(t0), opener, zerolog.Nop())
	require.NoError(t, err)
	fill(t, c)

	// Only the request behind them reaches the bus.
	opener.EXPECT().Open(mock.Anything, mock.Anything).Return(nil, errors.New("refused")).Once()
	c.Start()
	t.Cleanup(c.Stop)
	_, err = read(c)
	require.ErrorContains(t, err, "refused")
}

func TestStoppedWithFullQueue(t *testing.T) {
	t.Parallel()
	c, err := modbus.New(modbus.Settings{Address: "tcp://x:502", Timeout: time.Second},
		clocktest.New(t0), mocks.NewMockOpener(t), zerolog.Nop())
	require.NoError(t, err)
	fill(t, c)
	c.Stop()
	_, err = read(c)
	require.ErrorIs(t, err, modbus.ErrStopped)
}

func TestStopDuringOpen(t *testing.T) {
	t.Parallel()
	opener := mocks.NewMockOpener(t)
	c, _ := newConn(t, opener)
	entered, release := make(chan struct{}), make(chan struct{})
	opener.EXPECT().Open(mock.Anything, mock.Anything).RunAndReturn(
		func(context.Context, modbus.Settings) (modbus.Client, error) {
			close(entered)
			<-release
			return nil, errors.New("refused")
		}).Once()
	got := make(chan error, 1)
	go func() {
		_, err := read(c)
		got <- err
	}()
	<-entered
	stopped := make(chan struct{})
	go func() {
		c.Stop()
		close(stopped)
	}()
	assert.ErrorIs(t, <-got, modbus.ErrStopped)
	close(release)
	<-stopped
}

type badClose struct{ net.Conn }

func (c badClose) Close() error {
	_ = c.Conn.Close() // the test reports its own error
	return errors.New("close failed")
}

func TestCloseError(t *testing.T) {
	t.Parallel()
	client, server := net.Pipe()
	t.Cleanup(func() { _ = server.Close() })
	g := modbus.GridX{Dial: func(context.Context, string, string) (net.Conn, error) {
		return badClose{client}, nil
	}}
	cl, err := g.Open(context.Background(),
		modbus.Settings{Address: "tcp://x:502", Timeout: time.Second})
	require.NoError(t, err)
	require.ErrorContains(t, cl.Close(), "close failed")
}
