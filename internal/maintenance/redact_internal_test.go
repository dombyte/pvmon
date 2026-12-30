package maintenance

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
)

func TestRedactError(t *testing.T) {
	t.Parallel()
	fx := profile.Fixture{Samples: []profile.Sample{
		{Err: `Get "http://shellypro3em-a0b1c2d3e4f5.local/rpc": timeout`},
	}}
	redact(&fx)
	assert.NotContains(t, fx.Samples[0].Err, "a0b1c2d3e4f5")
	assert.Contains(t, fx.Samples[0].Err, "timeout")
}
