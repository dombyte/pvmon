package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/profiles"
)

// A string without a parent that the UI stored must not stop the start; the file's is an
// error.
func TestAdoptStringsOfTheUI(t *testing.T) {
	t.Parallel()
	l, err := LoadConfig(config.Source{Data: []byte(retentionYAML)}, profiles.FS())
	require.NoError(t, err)
	stored := map[string]any{"meters": map[string]any{
		"south": map[string]any{"device": "wr1", "source": "pv1"},
	}}
	next, err := l.WithDB(stored, 1)
	require.NoError(t, err)
	assert.Equal(t, "pv", next.Site.Meters["south"].Parent)
	assert.Contains(t, next.Result.Warnings[0], "meters.south.parent")

	_, err = LoadConfig(config.Source{
		Data: []byte(retentionYAML + "  south: { device: wr1, source: pv1 }\n"),
	}, profiles.FS())
	assert.ErrorContains(t, err, "meters.south.parent")
}
