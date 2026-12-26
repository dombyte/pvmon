package eventbus

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPublishSubscribe(t *testing.T) {
	t.Parallel()
	b := New()
	sub := b.Subscribe(0) // a buffer of at least 1
	b.Publish(ValueChanged{Key: "a"})
	b.Publish(DeviceState{Device: "d", State: "offline"})
	b.Publish(StatusChanged{Device: "d"})
	assert.Equal(t, StatusChanged{Device: "d"}, <-sub.C(), "the oldest are dropped")

	gone := b.Subscribe(1)
	b.Unsubscribe(gone)
	b.Unsubscribe(gone)
	_, open := <-gone.C()
	assert.False(t, open)
	b.Publish(ValueChanged{Key: "b"}) // no panic on removed subscriber
	assert.Equal(t, ValueChanged{Key: "b"}, <-sub.C())
}
