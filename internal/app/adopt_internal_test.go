package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/config"
	"github.com/dombyte/pvmon/internal/configstore"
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

// A save in the UI must not make a string without its total.
func TestSaveRefusesAStringWithoutItsTotal(t *testing.T) {
	t.Parallel()
	add := func(kind, id string, body map[string]any) configstore.Change {
		return configstore.Change{Kind: kind, ID: id, Body: body}
	}
	_, err := newUIEnv(t).rt.PutObjects(context.Background(), "cli", nil, []configstore.Change{
		add(configstore.KindDevice, "inv", map[string]any{
			"profile": "solis/s6-hybrid", "address": "tcp://127.0.0.1:502",
		}),
		add(configstore.KindMeter, "south", map[string]any{"device": "inv", "source": "pv1"}),
	})
	var ve *configstore.ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "meters.south.parent", ve.Problems[0].Path)
}
