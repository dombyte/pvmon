package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/service"
)

func TestNettingCheck(t *testing.T) {
	t.Parallel()
	block := func(role string, in, out float64) service.ProbeBlock {
		return service.ProbeBlock{Role: role, Channels: []service.ProbeChannel{
			{Name: "energy_in", Value: &in}, {Name: "energy_out", Value: &out},
		}}
	}
	phases := []service.ProbeBlock{
		block("phase", 4000, 100), block("phase", 3000, 2000), block("phase", 3000, 900),
	}
	for name, c := range map[string]struct {
		in, out float64
		want    string
	}{
		"totals are the sums":   {10000, 3000, "app"},
		"lower on both sides":   {9000, 2000, "meter"},
		"lower on one side":     {9000, 3000, ""},
		"lower by other amount": {9000, 2900, ""},
	} {
		got := service.NettingCheck(append([]service.ProbeBlock{block("grid", c.in, c.out)},
			phases...))
		assert.Equal(t, c.want, got, name)
	}
	assert.Empty(t, service.NettingCheck([]service.ProbeBlock{block("grid", 1, 1)}), "no phases")
	assert.Empty(t, service.NettingCheck([]service.ProbeBlock{
		block("grid", 2, 0), block("phase", 1, 0), block("phase", 1, 0),
	}), "nothing exported yet")
}
