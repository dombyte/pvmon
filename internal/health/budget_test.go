package health_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/health"
	"github.com/dombyte/pvmon/internal/health/mocks"
)

// A slow restart must not look like a restarted instance that kept beating: an instance
// that beats only at its start would reset the budget forever.
func TestSlowRestartOfHungComponentStaysInBudget(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.sup.Add("hung", func() (health.Component, error) {
		h.clock.Advance(5 * time.Second) // building and stopping take time
		c := mocks.NewMockComponent(t)
		var started time.Time
		c.EXPECT().Start(mock.Anything).RunAndReturn(func(context.Context) error {
			started = h.clock.Now()
			return nil
		})
		c.EXPECT().Stop().Return(nil).Maybe()
		c.EXPECT().State().Return(health.Healthy).Maybe()
		c.EXPECT().LastBeat().RunAndReturn(func() time.Time { return started }).Maybe()
		return c, nil
	}, grace)
	h.run()
	for range 40 {
		if h.sup.Snapshot().Fatal {
			break
		}
		h.tick(t)
	}
	require.True(t, h.sup.Snapshot().Fatal, "budget exhausted")
	assert.Equal(t, health.RestartBudget, h.sup.Snapshot().Components[0].Restarts)
}

func TestSnapshotSortsComponents(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, name := range []string{"b", "a"} {
		h.sup.Add(name, nil, grace)
	}
	comps := h.sup.Snapshot().Components
	require.Len(t, comps, 2)
	assert.Equal(t, "a", comps[0].Name)
	assert.Equal(t, "failed", comps[0].State, "not built yet")
}

// Regression: a component whose start failed counted as healthy until its grace passed.
// The same applies to a restart whose build failed and kept the stopped instance.
func TestFailedStartIsNotHealthy(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	c := mocks.NewMockComponent(t)
	c.EXPECT().Start(mock.Anything).Return(errors.New("database locked"))
	c.EXPECT().State().Return(health.Healthy).Maybe()
	c.EXPECT().LastBeat().RunAndReturn(h.clock.Now).Maybe()
	c.EXPECT().Stop().Return(nil).Maybe()
	h.run()
	h.sup.Set("late", func() (health.Component, error) { return c, nil }, grace)
	state := func() string { return h.sup.Snapshot().Components[0].State }
	assert.Equal(t, "recovering", state())
	h.tick(t)
	assert.Equal(t, "recovering", state(), "a sweep does not turn it healthy")
}
