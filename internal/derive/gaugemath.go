package derive

import (
	"maps"
	"slices"
	"sort"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// Gauge series combine stored 15-minute gauges. Pure: no I/O, clock or logging.

// gaugeTerm is one stored gauge series with its weight in a combination.
type gaugeTerm struct {
	Series string
	Weight float64
	End    int64 // the slot after the data of a past series, 0 while it is written
}

// GaugeFormula combines gauge series slot by slot: Σ weight × avg/min/max. The min and
// max of a sum are the sums of the parts' extremes, a band that contains the true one.
type GaugeFormula struct {
	Terms []gaugeTerm
	Unit  string
}

// GaugePoint is one slot of a gauge series.
type GaugePoint struct {
	Slot          int64
	Avg, Min, Max float64
	Cover         int // seconds covered by every term
}

// SiteGauges are the site quantities of the gauge endpoint.
const (
	GaugeSitePV  = "site/pv"
	GaugeSiteSoC = "site/soc"
)

// GaugeCatalogue returns every gauge name: the visible gauge series of the meters, the PV
// power of the site (Σ top-level PV meters) and the site SoC (weighted by capacity when
// every battery has one, else the mean).
func GaugeCatalogue(s *site.Site, past ...storage.StoredSeries) map[string]GaugeFormula {
	out := map[string]GaugeFormula{}
	for _, si := range s.Series() {
		if si.Kind == site.KindGauge && !si.Hidden {
			one := []gaugeTerm{{Series: si.Key(), Weight: 1}}
			out[si.Key()] = GaugeFormula{Terms: one, Unit: si.Unit}
		}
	}
	pv, bats := topLevel(s, profile.RolePV), topLevel(s, profile.RoleBattery)
	if terms := pvTerms(pv, past); len(terms) > 0 {
		out[GaugeSitePV] = GaugeFormula{Terms: terms, Unit: "W"}
	}
	if len(bats) > 0 {
		out[GaugeSiteSoC] = GaugeFormula{Terms: socTerms(bats), Unit: "%"}
	}
	return out
}

// pvTerms is the PV power of the site: the meters now, and the past series of PV meters.
// The site SoC has no past series: their capacity is not stored.
func pvTerms(pv []*site.Meter, past []storage.StoredSeries) []gaugeTerm {
	var out []gaugeTerm
	for _, m := range pv {
		out = append(out, gaugeTerm{Series: m.ID + "/power", Weight: 1})
	}
	for _, v := range past {
		if v.Class.Role == profile.RolePV && !v.Class.Nested && v.Channel == "power" {
			out = append(out, gaugeTerm{Series: pastName(v), Weight: 1, End: v.Last + 1})
		}
	}
	return out
}

// topLevel returns the meters of a role directly under the site, sorted by ID.
func topLevel(s *site.Site, role string) []*site.Meter {
	var out []*site.Meter
	for _, id := range sortedMeters(s) {
		if m := s.Meters[id]; m.Role == role && !m.Nested() {
			out = append(out, m)
		}
	}
	return out
}

func socTerms(bats []*site.Meter) []gaugeTerm {
	total := 0.0
	for _, m := range bats {
		if m.CapacityWh <= 0 {
			total = 0
			break
		}
		total += m.CapacityWh
	}
	out := make([]gaugeTerm, len(bats))
	for i, m := range bats {
		w := 1 / float64(len(bats))
		if total > 0 {
			w = m.CapacityWh / total
		}
		out[i] = gaugeTerm{Series: m.ID + "/soc", Weight: w}
	}
	return out
}

// existing returns the number and total weight of the terms that had begun at slot; a
// never stored series has no start and is always required.
func (f GaugeFormula) existing(starts map[string]int64, slot int64) (n int, weight float64) {
	for _, t := range f.Terms {
		if starts[t.Series] <= slot && (t.End == 0 || slot < t.End) {
			n, weight = n+1, weight+t.Weight
		}
	}
	return n, weight
}

// handedOver drops the last slot of a past series in which another series begins: after a
// rename both have a bucket there and the sum would count the meter twice.
func (f GaugeFormula) handedOver(buckets map[string][]storage.GaugeBucket,
	starts map[string]int64,
) (GaugeFormula, map[string][]storage.GaugeBucket) {
	f.Terms, buckets = slices.Clone(f.Terms), maps.Clone(buckets)
	begins := map[int64]bool{}
	for _, t := range f.Terms {
		begins[starts[t.Series]] = true
	}
	for i, t := range f.Terms {
		// Only a series with older data: two that began together are two meters.
		if t.End > 0 && starts[t.Series] < t.End-1 && begins[t.End-1] {
			f.Terms[i].End--
			buckets[t.Series] = slices.DeleteFunc(slices.Clone(buckets[t.Series]),
				func(b storage.GaugeBucket) bool { return b.Slot >= t.End-1 })
		}
	}
	return f, buckets
}

// Combine applies f to the buckets of its terms; a slot is only present when every term
// has it (a missing part never counts as 0). A meter added later is left out before the
// start of its series (spec 5.4).
func (f GaugeFormula) Combine(buckets map[string][]storage.GaugeBucket,
	starts map[string]int64,
) []GaugePoint {
	f, buckets = f.handedOver(buckets, starts)
	bySlot, count := f.weighted(buckets)
	out := make([]GaugePoint, 0, len(bySlot))
	for slot, p := range bySlot {
		n, weight := f.existing(starts, slot)
		if count[slot] != n {
			continue
		}
		if f.Unit == "%" && n < len(f.Terms) { // a mean over the batteries there were
			p.Avg, p.Min, p.Max = p.Avg/weight, p.Min/weight, p.Max/weight
		}
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out
}

// weighted sums the weighted buckets per slot and counts the terms of each slot.
func (f GaugeFormula) weighted(buckets map[string][]storage.GaugeBucket,
) (map[int64]*GaugePoint, map[int64]int) {
	bySlot := map[int64]*GaugePoint{}
	count := map[int64]int{}
	for _, t := range f.Terms {
		for _, b := range buckets[t.Series] {
			p, ok := bySlot[b.Slot]
			if !ok {
				p = &GaugePoint{Slot: b.Slot, Cover: b.Cover}
				bySlot[b.Slot] = p
			}
			p.Avg += t.Weight * b.Avg
			p.Min += t.Weight * b.Min
			p.Max += t.Weight * b.Max
			p.Cover = min(p.Cover, b.Cover)
			count[b.Slot]++
		}
	}
	return bySlot, count
}
