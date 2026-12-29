package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRejectsBrokenNumbers(t *testing.T) {
	t.Parallel()
	huge := strings.Repeat("9", 400)
	cases := []struct {
		name  string
		parse func() error
	}{
		{"gap between parts", func() error { _, err := ParseDuration("1h 30m"); return err }},
		{"days overflow", func() error { _, err := ParseDuration(huge + "d"); return err }},
		{"hours overflow", func() error { _, err := ParseDuration(huge + "h"); return err }},
		{"energy overflow", func() error { _, err := ParseEnergy(huge + "kWh"); return err }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, tc.parse())
		})
	}
}

func TestParsePrefix(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"10.0.0.1", "10.0.0.1/32"},
		{"::ffff:10.0.0.1", "10.0.0.1/32"},
		{"fd00::1", "fd00::1/128"},
		{"10.1.2.3/8", "10.0.0.0/8"},
		{"proxy.local", ""},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			p, err := ParsePrefix(tc.in)
			if tc.want == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, p.String())
		})
	}
}

func TestInvalidTrustedProxyHasItsPath(t *testing.T) {
	t.Parallel()
	_, err := Load(Source{Data: []byte(`app: {trusted_proxies: ["10.0.0.1", "nginx"]}`)})
	var ve *ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "app.trusted_proxies.1", ve.Problems[0].Path)
}

func TestSettingsOnlyLeavesObjectsOut(t *testing.T) {
	t.Parallel()
	data := []byte(`devices: {wr1: {profile: x}}`) // neither connection nor address
	_, err := Load(Source{Data: data})
	require.Error(t, err)
	res, err := Load(Source{Data: data, SettingsOnly: true})
	require.NoError(t, err)
	assert.Empty(t, res.Config.Devices)
}

type unmarshalable struct{}

func (unmarshalable) MarshalYAML() (any, error) { return nil, errors.New("no YAML form") }

func TestExportReportsAMarshalError(t *testing.T) {
	t.Parallel()
	_, err := Export(&Result{Layers: map[string]any{"site.name": unmarshalable{}}})
	require.ErrorContains(t, err, "config: export: no YAML form")
}
