package util_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/util"
)

func TestRealClockMachine(t *testing.T) {
	t.Parallel()
	m := util.NewRealClock().Machine()
	assert.Positive(t, m.Up)
}
