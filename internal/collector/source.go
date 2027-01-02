package collector

import (
	"encoding/json"
	"strings"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
)

// addSources records in every series definition what it is read from: after a wrong
// profile or setting this says which data is affected.
func addSources(pl *devicePlan, s *site.Site, d *site.Device) {
	raw := map[string]string{}
	for channel, name := range rawChannels() {
		raw[name] = channel
	}
	for i, def := range pl.defs {
		// A hidden input of a block without a meter is named "<device>:<block>".
		_, block, _ := strings.Cut(def.Meter, ":")
		reversed := false
		if m := s.Meters[def.Meter]; m != nil {
			block, reversed = m.Source, m.Reversed
		}
		channel := def.Channel
		if c, ok := raw[channel]; ok {
			channel = c
		}
		//nolint:errcheck // strings and numbers always marshal
		b, _ := json.Marshal(struct {
			Device, Profile string
			Version, Unit   int
			Block, Netting  string
			Reversed        bool
			Channel         profile.Channel
		}{
			d.ID, d.Profile.ID, d.Profile.Version, d.Unit, block, d.Netting,
			reversed, d.Profile.Blocks[block].Channels[channel],
		})
		pl.defs[i].Source = string(b)
	}
}
