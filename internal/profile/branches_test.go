package profile

import (
	"math"
	"os"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnreadableJSONValues(t *testing.T) {
	t.Parallel()
	_, err := sumPaths(map[string]any{"a": 1.0}, []string{"$.a", "$.b"})
	require.ErrorIs(t, err, ErrMissing)
	_, err = jsonValue(map[string]any{"a": "on"}, Field{Path: "$.a"})
	require.ErrorContains(t, err, "not a number")
}

func TestEncodeEdges(t *testing.T) {
	t.Parallel()
	web := &Profile{Transport: TransportHTTP, Blocks: map[string]Block{"g": {
		Channels: map[string]Channel{
			"power": {Field: Field{Endpoint: "a", Path: "$.p"}},
			"far":   {Field: Field{Endpoint: "b", Path: "$.x[99999999999999999999]"}},
		},
	}}}
	_, err := web.Encode(map[string]float64{"g.power": math.NaN()})
	require.Error(t, err)
	smp, err := web.Encode(map[string]float64{"g.far": 1})
	require.NoError(t, err)
	assert.JSONEq(t, `{"x":null}`, string(smp.JSON["b"]), "an index beyond int writes nothing")

	bus := &Profile{
		Transport: TransportModbus, Modbus: &ModbusOptions{},
		Blocks: map[string]Block{"g": {Channels: map[string]Channel{"share": {Derive: "share"}}}},
	}
	smp, err = bus.Encode(map[string]float64{"g.share": 1})
	require.NoError(t, err)
	assert.Empty(t, smp.Words, "a composite channel has no register")
}

func TestBuiltinThatCannotBeRead(t *testing.T) {
	t.Parallel()
	_, err := NewLoader(fstest.MapFS{"test/dir.yaml/x": {}}, os.ReadFile)
	require.ErrorContains(t, err, "read built-in")
}

func TestNeededEndpointsAndRequestOrder(t *testing.T) {
	t.Parallel()
	p := &Profile{
		Transport: TransportHTTP,
		HTTP:      &HTTPOptions{Endpoints: []Endpoint{{ID: "v"}, {ID: "dir"}, {ID: "other"}}},
		Blocks: map[string]Block{"b": {Channels: map[string]Channel{"power": {
			Field:    Field{Endpoint: "v", Path: "$.p"},
			SignFrom: &SignFrom{Field: Field{Endpoint: "dir", Path: "$.d"}},
		}}}},
	}
	assert.Equal(t, []Endpoint{{ID: "v"}, {ID: "dir"}}, p.Endpoints(p.NeedsFor([]string{"b"})))

	got := directRequests(fieldRefs{
		{field: Field{Addr: Addrs{10}, Type: "u32"}},
		{field: Field{Addr: Addrs{10}, Type: "u16"}},
	})
	assert.Equal(t, []Request{{Start: 10, Count: 1}, {Start: 10, Count: 2}}, got)
}

func TestNormalUnit(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"kWh": "Wh", "kW": "W", "V": "V"} {
		assert.Equal(t, want, NormalUnit(in), in)
	}
}

func TestDescribeStatus(t *testing.T) {
	t.Parallel()
	p := &Profile{Status: map[string]Status{"err": {Level: LevelFault}}}
	assert.Equal(t, StatusValue{Code: 2, Level: LevelFault, Valid: true},
		p.DescribeStatus("err", 2))
	assert.False(t, p.DescribeStatus("gone", 2).Valid)
}

func TestInvalidReferences(t *testing.T) {
	t.Parallel()
	p := &Profile{}
	_, ok := p.channel("nodot")
	assert.False(t, ok)
	assert.False(t, hasEndpoint(p, "a"), "a modbus profile has no endpoint")
}
