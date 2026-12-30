package configstore

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChangeDecodesOnlyAnExplicitBody(t *testing.T) {
	t.Parallel()
	var c Change
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"meter","id":"a","body":{"x":1}}`), &c))
	assert.Equal(t, Change{Kind: "meter", ID: "a", Body: map[string]any{"x": 1.0}}, c)
	require.NoError(t, json.Unmarshal([]byte(`{"kind":"meter","id":"a","body":null}`), &c))
	assert.Nil(t, c.Body, "null deletes")
	for _, bad := range []string{
		`{"kind":"meter","id":"a"}`,
		`{"kind":"meter","id":"a","bdy":null,"body":null}`,
		`{"kind":"meter","id":"a","body":1}`,
		`1`,
	} {
		assert.Error(t, json.Unmarshal([]byte(bad), &c), bad)
	}
}
