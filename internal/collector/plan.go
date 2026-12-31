package collector

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// ref names a block channel of a device profile ("block.channel").
type ref struct{ block, channel string }

func (r ref) String() string { return r.block + "." + r.channel }

func parseRef(s string) ref {
	b, c, _ := profile.ChannelRef(s)
	return ref{b, c}
}

// counterPlan is one counter input of a device.
type counterPlan struct {
	ref
	kind  string // lifetime | daily_reset
	group string // reset group of daily counters
	cfg   CounterConfig
	input storage.SeriesKey  // series holding its counter_state
	twin  *storage.SeriesKey // series holding it under the other netting setting
	book  *storage.SeriesKey // energy series booked directly (nil: netted or unused)
	power ref                // power of the same block that shapes its delta (sign != 0)
	sign  float64            // power sign that flows into the counter: +1, -1, 0 none
	// reversed: the meter reads the register of the other direction.
	reversed bool
	// source names the register and how it is read; a stored state of another is not used.
	source string
}

// sharePlan splits the delta of a counter over channels by their power (derive: share).
type sharePlan struct {
	of     ref
	by     ref
	peers  []ref // weight channels of every block sharing "of", configured or not
	series storage.SeriesKey
}

// integratePlan integrates power into energy for a meter without energy channels.
type integratePlan struct {
	power    ref
	pos, neg *storage.SeriesKey // energy for positive and negative power
}

// nettingPlan nets a grid meter per poll (spec 6, netting: app).
type nettingPlan struct {
	imp, exp, power ref
	in, out         storage.SeriesKey
}

// gaugePlan stores a gauge channel of a meter.
type gaugePlan struct {
	ref
	series storage.SeriesKey
}

// livePlan publishes every channel of a meter block under "<meter>/<channel>".
type livePlan struct {
	meter, block string
}

// devicePlan is everything one device poll feeds.
type devicePlan struct {
	counters   []counterPlan
	shares     []sharePlan
	integrates []integratePlan
	netting    *nettingPlan
	gauges     []gaugePlan
	live       []livePlan
	defs       []storage.SeriesDef
	needs      profile.Needs // channels decoded per poll: configured blocks + dependencies
	reads      string        // what a poll reads and how: a waiting reading of another is no use
}

// HiddenMeter names the hidden input series of a block that no meter uses.
func HiddenMeter(device, block string) string { return device + ":" + block }

// buildPlan derives the routing of one device from the site and its profile.
func buildPlan(s *site.Site, d *site.Device) *devicePlan {
	pl := &devicePlan{needs: d.Profile.NeedsFor(d.Blocks)}
	meters := blockMeters(s, d)
	addDefs(pl, s, d)
	for _, blockName := range pl.needs.Blocks() {
		blk := d.Profile.Blocks[blockName]
		m := meters[blockName]
		for _, ch := range sortedChannels(blk) {
			if pl.needs.Has(blockName, ch) {
				planChannel(pl, d, m, ref{blockName, ch}, blk.Channels[ch])
			}
		}
		if m != nil {
			pl.live = append(pl.live, livePlan{meter: m.ID, block: blockName})
			planIntegration(pl, m, blk)
		}
	}
	if m := gridMeter(meters); m != nil {
		planGrid(pl, d, m)
	}
	addSources(pl, s, d)
	pl.reads = reads(pl, d)
	return pl
}

func reads(pl *devicePlan, d *site.Device) string {
	parts := []any{d.Profile.ID, d.Profile.Version, d.Unit}
	for _, c := range pl.counters {
		parts = append(parts, c.source)
	}
	b, _ := json.Marshal(parts) //nolint:errcheck // strings and numbers always marshal
	return string(b)
}

// planGrid adds what only the grid meter needs.
func planGrid(pl *devicePlan, d *site.Device, m *site.Meter) {
	planTwins(pl, m)
	// With one counter there is nothing to net: it books as it is.
	if d.Netting == "app" && countsBoth(m.Block) {
		planNetting(pl, m)
	}
}

// blockMeters maps block names to the meter using them on this device.
func blockMeters(s *site.Site, d *site.Device) map[string]*site.Meter {
	out := map[string]*site.Meter{}
	for _, id := range d.Meters {
		m := s.Meters[id]
		out[m.Source] = m
	}
	return out
}

func gridMeter(meters map[string]*site.Meter) *site.Meter {
	for _, m := range meters {
		if m.Role == profile.RoleGrid {
			return m
		}
	}
	return nil
}

func countsBoth(b profile.Block) bool {
	return b.Channels["energy_in"].Counter != profile.CounterNone &&
		b.Channels["energy_out"].Counter != profile.CounterNone
}

func sortedChannels(b profile.Block) []string {
	out := make([]string, 0, len(b.Channels))
	for c := range b.Channels {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func planChannel(pl *devicePlan, d *site.Device, m *site.Meter, r ref, c profile.Channel) {
	block, name := r.block, r.channel
	stored := m != nil && historised(d, name, c)
	switch {
	case c.Counter != profile.CounterNone:
		planCounter(pl, d, counterSpec{meter: m, ref: r, ch: c, stored: stored})
	case c.Derive != "" && stored:
		pl.shares = append(pl.shares, sharePlan{
			of: parseRef(c.Of), by: ref{block, c.By}, peers: sharePeers(d.Profile.Profile, c.Of),
			series: storage.SeriesKey{Meter: m.ID, Channel: name},
		})
	case stored && !c.IsEnergy():
		pl.gauges = append(pl.gauges, gaugePlan{r, storage.SeriesKey{
			Meter:   m.ID,
			Channel: name,
		}})
	}
}

// sharePeers returns the weight channels of every block sharing the counter "of".
func sharePeers(p *profile.Profile, of string) []ref {
	var out []ref
	for _, s := range p.Sharers(of) {
		out = append(out, ref{s[0], s[1]})
	}
	return out
}

// historised reports whether a channel is stored: by default or via devices.<id>.history.
func historised(d *site.Device, name string, c profile.Channel) bool {
	return c.Historised(name) || slices.Contains(d.History, name)
}

// counterSpec is one counter channel of a block.
type counterSpec struct {
	meter  *site.Meter
	ref    ref
	ch     profile.Channel
	stored bool
}

func planCounter(pl *devicePlan, d *site.Device, cs counterSpec) {
	m, r, c := cs.meter, cs.ref, cs.ch
	cp := counterPlan{
		ref: r, kind: c.Counter, group: c.ResetGroup, cfg: counterConfig(d, c),
		reversed: m != nil && m.Reversed, source: counterSource(d, r, c),
	}
	if !cs.stored {
		cp.input = storage.SeriesKey{Meter: HiddenMeter(d.ID, r.block), Channel: r.channel}
		pl.defs = append(pl.defs, hiddenDef(cp.input))
	} else {
		key := storage.SeriesKey{Meter: m.ID, Channel: r.channel}
		cp.input, cp.book = key, &key
	}
	// Also a counter without its own series: its shares are placed by its power.
	cp.power, cp.sign = ref{r.block, "power"}, powerSign(d, m, r)
	pl.counters = append(pl.counters, cp)
}

// counterSource names what a counter reads: whatever changes the meaning of its raw value.
// The address of the connection is not part of it: a new IP keeps the device. The fields
// are listed one by one and pinned by a test: a changed text drops every counter base.
func counterSource(d *site.Device, r ref, c profile.Channel) string {
	byteOrder, wordOrder := "big", "big"
	if m := d.Profile.Modbus; m != nil {
		byteOrder, wordOrder = cmp.Or(m.ByteOrder, byteOrder), cmp.Or(m.WordOrder, wordOrder)
	}
	id := profile.ValueID{}
	if c.ValueID != nil {
		id = *c.ValueID
	}
	//nolint:errcheck // strings and numbers always marshal
	b, _ := json.Marshal([]any{
		d.ID, d.Unit, r.String(), c.Endpoint, c.Path, []int(c.Addr), c.Type, c.Sum,
		id.IDs, id.ID, c.ScaleOr1(), c.Offset, c.Unit, byteOrder, wordOrder,
	})
	return string(b)
}

// powerSign is the sign of the block power that flows into counter r of meter m (spec 2),
// or 0 when the block has no power channel or the role has no direction for r. Without a
// meter the role of the block applies.
func powerSign(d *site.Device, m *site.Meter, r ref) float64 {
	if _, ok := d.Profile.Blocks[r.block].Channels["power"]; !ok {
		return 0
	}
	role := d.Profile.Blocks[r.block].Role
	if m != nil {
		role = m.FlowRole()
	}
	switch pos, neg := site.IntegratedChannels(role); r.channel {
	case pos:
		return 1
	case neg:
		return -1
	}
	return 0
}

func hiddenDef(k storage.SeriesKey) storage.SeriesDef {
	return storage.SeriesDef{
		SeriesKey: k, Kind: site.KindEnergy, Origin: site.OriginMeasured,
		Hidden: true, Unit: "Wh",
	}
}

// isInteger reports whether a register type counts in whole raw units.
func isInteger(typ string) bool {
	switch typ {
	case "u16", "i16", "u32", "i32", "u64":
		return true
	}
	return false
}

// counterConfig maps profile and device data onto the tracker configuration.
func counterConfig(d *site.Device, c profile.Channel) CounterConfig {
	const kWh, mWh = 1e3, 1e6
	factor := map[string]float64{"Wh": 1, "kWh": kWh, "MWh": mWh}[c.Unit]
	cfg := CounterConfig{
		Resolution: c.Resolution * factor, MaxPower: d.Profile.MaxPower,
		Float32: c.Type == "f32", UnitFactor: factor,
		Refresh: refresh(d.Profile.Profile, c.Endpoint),
	}
	cfg.Outage = max(GapAfter, gapIntervals*d.Interval) + cfg.Refresh
	if isInteger(c.Type) {
		cfg.Step = c.ScaleOr1() * factor
	}
	if c.Type == "u32" {
		cfg.Wrap = (math.MaxUint32 + 1) * c.ScaleOr1() * factor
	}
	return cfg
}

// refresh is the fetch interval of a slow HTTP endpoint, 0 for one fetched every poll.
func refresh(p *profile.Profile, endpoint string) time.Duration {
	if p.HTTP != nil {
		for _, e := range p.HTTP.Endpoints {
			if e.ID == endpoint {
				return time.Duration(e.Interval)
			}
		}
	}
	return 0
}

// planIntegration integrates power for meters whose block has no energy channel.
func planIntegration(pl *devicePlan, m *site.Meter, blk profile.Block) {
	for name, c := range blk.Channels {
		if c.IsEnergy() || strings.HasPrefix(name, "energy_") {
			return
		}
	}
	if _, ok := blk.Channels["power"]; !ok {
		return
	}
	pos, neg := site.IntegratedChannels(m.FlowRole())
	ip := integratePlan{power: ref{m.Source, "power"}}
	if pos != "" {
		ip.pos = &storage.SeriesKey{Meter: m.ID, Channel: pos}
	}
	if neg != "" {
		ip.neg = &storage.SeriesKey{Meter: m.ID, Channel: neg}
	}
	pl.integrates = append(pl.integrates, ip)
}

// rawChannels maps a grid counter to the series that holds its state while netted.
func rawChannels() map[string]string {
	return map[string]string{
		"energy_in":  site.ChannelGridImportRaw,
		"energy_out": site.ChannelGridExportRaw,
	}
}

// planTwins names the netted series of each grid counter, so that a change of the netting
// setting continues from the newest state instead of an old one (spec 6).
func planTwins(pl *devicePlan, m *site.Meter) {
	for i, cp := range pl.counters {
		raw, ok := rawChannels()[cp.channel]
		if !ok || cp.block != m.Source {
			continue
		}
		twin := storage.SeriesKey{Meter: m.ID, Channel: raw}
		pl.counters[i].twin = &twin
	}
}

// planNetting books the grid meter's counters into hidden raw series, so that a netting
// error can be repaired later, and the netted energy into the public series.
func planNetting(pl *devicePlan, m *site.Meter) {
	np := &nettingPlan{
		imp: ref{m.Source, "energy_in"}, exp: ref{m.Source, "energy_out"},
		power: ref{m.Source, "power"},
		in:    storage.SeriesKey{Meter: m.ID, Channel: "energy_in"},
		out:   storage.SeriesKey{Meter: m.ID, Channel: "energy_out"},
	}
	for i, cp := range pl.counters {
		if raw, ok := rawChannels()[cp.channel]; ok && cp.block == m.Source {
			public := storage.SeriesKey{Meter: m.ID, Channel: cp.channel}
			pl.counters[i].input = storage.SeriesKey{Meter: m.ID, Channel: raw}
			raws := pl.counters[i].input
			pl.counters[i].twin, pl.counters[i].book = &public, &raws
		}
	}
	pl.netting = np
}

// addDefs adds the catalogue series of this device's meters.
func addDefs(pl *devicePlan, s *site.Site, d *site.Device) {
	for _, si := range s.Series() {
		if s.Meters[si.Meter].Device != d.ID {
			continue
		}
		pl.defs = append(pl.defs, storage.SeriesDef{
			SeriesKey: storage.SeriesKey{Meter: si.Meter, Channel: si.Channel},
			Kind:      si.Kind, Origin: si.Origin, Hidden: si.Hidden, Unit: si.Unit,
			Class: storage.SeriesClass(si.Class),
		})
	}
}

// staleAfter is how long a device may go without a successful poll before it is offline.
func staleAfter(interval time.Duration) time.Duration {
	const intervals = 3 // spec 8.2
	return intervals * interval
}
