package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

func TestCanceledRequestIsNoError(t *testing.T) {
	t.Parallel()
	log := zerolog.New(io.Discard).Level(zerolog.InfoLevel)
	assert.False(t, logError(log, fmt.Errorf("x: %w", context.Canceled)).Enabled())
	assert.True(t, logError(log, errors.New("broken")).Enabled())
}
