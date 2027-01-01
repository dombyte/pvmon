package profile_test

import (
	"encoding/binary"
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/profiles"
)

// maxStorable is what storage takes: 2^53 in 1/1000 of a unit.
const maxStorable = (1 << 53) / 1000

// stream repeats the fuzz input for as long as a poll needs values.
type stream struct {
	data []byte
	i    int
}

func (s *stream) next(n int) []byte {
	out := make([]byte, n)
	for k := range out {
		if len(s.data) > 0 {
			out[k] = s.data[s.i%len(s.data)]
			s.i++
		}
	}
	return out
}

// replace gives every number of a JSON body a value from the stream.
func (s *stream) replace(v any) any {
	switch x := v.(type) {
	case float64:
		return math.Float64frombits(binary.BigEndian.Uint64(s.next(8)))
	case map[string]any:
		m := map[string]any{}
		for _, k := range sortedNames(x) {
			m[k] = s.replace(x[k])
		}
		return m
	case []any:
		l := make([]any, len(x))
		for n := range x {
			l[n] = s.replace(x[n])
		}
		return l
	}
	return v
}

// fuzzed returns the raw data of a recorded poll with its values taken from data.
func fuzzed(raw profile.Raw, data []byte) profile.Raw {
	s := &stream{data: data}
	out := profile.Raw{Words: map[int]uint16{}, JSON: map[string]any{}}
	for _, addr := range sortedAddresses(raw.Words) {
		out.Words[addr] = binary.BigEndian.Uint16(s.next(2))
	}
	for _, k := range sortedNames(raw.JSON) {
		out.JSON[k] = s.replace(raw.JSON[k])
	}
	return out
}

func sortedAddresses(m map[int]uint16) []int {
	return slices.Sorted(maps.Keys(m))
}

func sortedNames(m map[string]any) []string {
	return slices.Sorted(maps.Keys(m))
}

// Whatever a device of a built-in profile sends, each decoded value can be stored: one
// that cannot would block every later write.
func FuzzDecodedValuesAreStorable(f *testing.F) {
	loader, err := profile.NewLoader(profiles.FS(), os.ReadFile)
	require.NoError(f, err)
	type device struct {
		p   *profile.Profile
		raw profile.Raw
	}
	var devices []device
	for _, id := range loader.IDs() {
		l, err := loader.Load(id, "")
		require.NoError(f, err)
		// The fixtures are not embedded.
		body, err := os.ReadFile(filepath.Join("../../profiles", id+".fixture.json"))
		require.NoError(f, err)
		var fx profile.Fixture
		require.NoError(f, json.Unmarshal(body, &fx))
		raw, err := fx.Samples[0].Raw()
		require.NoError(f, err)
		devices = append(devices, device{l.Profile, raw})
	}
	require.NotEmpty(f, devices)
	f.Add([]byte{0})
	f.Add([]byte{0xff})
	f.Add([]byte{0x7f, 0x7f, 0xff, 0xff, 0x80, 0x00})
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, d := range devices {
			raw := fuzzed(d.raw, data)
			for block := range d.p.Blocks {
				for name, v := range d.p.Channels(block, raw) {
					if v.Valid {
						assert.LessOrEqual(t, math.Abs(v.Num), float64(maxStorable),
							"%s %s.%s", d.p.ID, block, name)
						assert.False(t, math.IsNaN(v.Num), "%s %s.%s", d.p.ID, block, name)
					}
				}
			}
		}
	})
}
