package collector

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
)

// The text is stored with every counter state: a change drops all bases on an upgrade.
func TestCounterSourceIsStable(t *testing.T) {
	t.Parallel()
	d := &site.Device{ID: "wr1", Unit: 1, Profile: &profile.Loaded{Profile: &profile.Profile{}}}
	c := profile.Channel{Field: profile.Field{Addr: profile.Addrs{100}, Type: "u32"}, Unit: "Wh"}
	want := `["wr1",1,"grid.energy_in","","",[100],"u32",null,"",0,1,0,"Wh","big","big"]`
	assert.Equal(t, want, counterSource(d, ref{"grid", "energy_in"}, c))

	d.Profile.Modbus = &profile.ModbusOptions{ByteOrder: "big"}
	assert.Equal(t, want, counterSource(d, ref{"grid", "energy_in"}, c), "the default spelt out")
}
