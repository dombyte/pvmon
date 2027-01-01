package profile_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/profiles"
)

// BenchmarkDecode is the decoding of one poll of the Solis profile, the largest one.
func BenchmarkDecode(b *testing.B) {
	loader, err := profile.NewLoader(profiles.FS(), os.ReadFile)
	require.NoError(b, err)
	l, err := loader.Load("solis/s6-hybrid", "")
	require.NoError(b, err)
	body, err := os.ReadFile("../../profiles/solis/s6-hybrid.fixture.json")
	require.NoError(b, err)
	var fx profile.Fixture
	require.NoError(b, json.Unmarshal(body, &fx))
	raw, err := fx.Samples[0].Raw()
	require.NoError(b, err)
	for b.Loop() {
		for block := range l.Blocks {
			l.Channels(block, raw)
		}
	}
}
