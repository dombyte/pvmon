package derive

import (
	"maps"
	"math"
	"slices"
	"sort"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
	"github.com/dombyte/pvmon/internal/util"
)

// Site quantity names that are not in the live set (spec 2).
const (
	QuantityGridNet         = "site/grid_net"
	QuantitySelfSufficiency = "site/self_sufficiency"
	QuantitySelfConsumption = "site/self_consumption"
)

// Term is one stored series with its coefficient.
type Term struct {
	Series string // "<meter>/<channel>"
	Coef   float64
}

// Formula is a linear combination of stored series; a ratio has a denominator.
type Formula struct {
	Terms []Term
	Den   []Term // non-empty for ratios: 100 × Σ Terms / Σ Den
	Site  bool   // a site quantity: a meter outside its life counts 0
	// Unbalanced: it subtracts or divides series of which some have days the others lack
	// (set per period).
	Unbalanced bool
}

// Ratio reports whether f yields a percentage.
func (f Formula) Ratio() bool { return len(f.Den) > 0 }

// combined reports whether f is made of more than one stored series.
func (f Formula) combined() bool { return len(f.Terms)+len(f.Den) > 1 }

// spansMeters reports whether the life of each series matters for f.
func (f Formula) spansMeters() bool { return f.Site || f.combined() }

// balance reports whether f subtracts or divides series: it then needs all of them for the
// same days, or energy that only some of them have would shift the result.
func (f Formula) balance() bool {
	return f.Ratio() || slices.ContainsFunc(f.Terms, func(t Term) bool { return t.Coef < 0 })
}

// start is where a stored series begins.
type start struct {
	slot   int64
	day    string // its local date
	end    int64  // the slot after its data, 0 while it is written
	endDay string // the local date of its last data
}

// ended reports whether nothing writes the series any more.
func (s start) ended() bool { return s.end > 0 }

// outside reports whether the series had no data at all in p.
func (s start) outside(p Period) bool {
	total := p.To == math.MaxInt64 // its From is only what was asked for
	return p.To <= s.slot || !total && s.ended() && p.From >= s.end
}

// without drops the days before the series began or after it ended.
func (s start) without(days []string) []string {
	return slices.DeleteFunc(slices.Clone(days), func(day string) bool {
		return day < s.day || s.ended() && day > s.endDay
	})
}

// existing restricts a site quantity to the meters that existed in p (spec 5.4): a meter
// added later counts 0 before its first data, so it does not hide the older history. A
// meter with one series stays as it is.
func (f Formula) existing(starts map[string]start, p Period, aggs map[string]Agg,
) (Formula, map[string]Agg) {
	ended := func(t Term) bool { return starts[t.Series].ended() }
	if !f.spansMeters() && !slices.ContainsFunc(f.Terms, ended) {
		return f, aggs
	}
	aggs = trimmed(starts, aggs)
	absent := absentIn(starts, p, aggs)
	out := Formula{
		Terms: slices.DeleteFunc(slices.Clone(f.Terms), absent),
		Den:   slices.DeleteFunc(slices.Clone(f.Den), absent),
		Site:  f.Site,
	}
	if f.Ratio() && !out.Ratio() {
		return Formula{}, aggs // a ratio without a denominator is no data, not a sum
	}
	out.startedSilent(starts, p, aggs)
	out.Unbalanced = out.balance() && out.mixed(starts, aggs)
	return out, aggs
}

// absentIn reports that a series does not count in p: p is outside its life, or it ended
// and has neither data nor a missing day there, as after a purge.
func absentIn(starts map[string]start, p Period, aggs map[string]Agg) func(Term) bool {
	return func(t Term) bool {
		st, ok := starts[t.Series]
		a := aggs[t.Series]
		purged := st.ended() && !a.Data && len(a.Missing) == 0
		return ok && (st.outside(p) || purged)
	}
}

// startedSilent counts a meter that was added within p and has not answered yet as 0, so it
// does not hide the other meters. Its missing days keep the result incomplete.
func (f Formula) startedSilent(starts map[string]start, p Period, aggs map[string]Agg) {
	all := concat(f.Terms, f.Den)
	if !slices.ContainsFunc(all, func(t Term) bool { return aggs[t.Series].Data }) {
		return
	}
	for _, t := range all {
		if st, ok := starts[t.Series]; ok && st.slot > p.From && st.slot < p.To {
			a := aggs[t.Series]
			a.Data = true
			aggs[t.Series] = a
		}
	}
}

// mixed reports that a past day has no data of one series but data of another one. The
// first and last day of a series do not tell: a replaced meter shares them with its
// successor, and before and after them it counts 0.
func (f Formula) mixed(starts map[string]start, aggs map[string]Agg) bool {
	all := concat(f.Terms, f.Den)
	var void []string
	for _, t := range all {
		void = union(void, aggs[t.Series].Void)
	}
	return slices.ContainsFunc(void, func(day string) bool {
		var with, without bool
		for _, t := range all {
			if st, ok := starts[t.Series]; ok && !st.inside(day) {
				continue
			}
			if slices.Contains(aggs[t.Series].Void, day) {
				without = true
			} else {
				with = true
			}
		}
		return with && without
	})
}

// inside reports whether day is between the first and the last day of the series.
func (s start) inside(day string) bool { return day > s.day && (!s.ended() || day < s.endDay) }

// trimmed is aggs without the missing days outside the life of each series.
func trimmed(starts map[string]start, aggs map[string]Agg) map[string]Agg {
	out := maps.Clone(aggs)
	for name, a := range out {
		if st, ok := starts[name]; ok {
			a.Missing, a.Void = st.without(a.Missing), st.without(a.Void)
			out[name] = a
		}
	}
	return out
}

// Catalogue returns every energy name a client may request: the visible stored energy
// series and the site quantities, as formulas over stored series. past are the series that
// count in the site quantities although no meter writes them any more.
func Catalogue(s *site.Site, past ...storage.StoredSeries) map[string]Formula {
	out := map[string]Formula{}
	addSite(out, members(s, past))
	for name, f := range out {
		f.Site = true
		out[name] = f
	}
	for _, si := range s.Series() {
		if si.Kind != site.KindEnergy || si.Hidden {
			continue
		}
		out[si.Key()] = Formula{Terms: generations(s, si, past)}
	}
	return out
}

// generations is the history of a meter channel: the series written now and the ended ones
// of the same name and role (a change of category or parent, or a meter that came back).
func generations(s *site.Site, si site.SeriesInfo, past []storage.StoredSeries) []Term {
	out := []Term{{si.Key(), 1}}
	role := s.Meters[si.Meter].Role
	for _, v := range past {
		if v.Meter == si.Meter && v.Channel == si.Channel && v.Class.Role == role {
			out = append(out, Term{pastName(v), 1})
		}
	}
	return out
}

// members maps "<group>/<channel>" to the series that count in it.
func members(s *site.Site, past []storage.StoredSeries) map[string][]string {
	out := map[string][]string{}
	add := func(g, channel, name string) { out[g+"/"+channel] = append(out[g+"/"+channel], name) }
	for _, id := range sortedMeters(s) {
		m := s.Meters[id]
		if m.Nested() {
			continue // inside its parent: PV string or consumer sub-meter
		}
		for _, ch := range []string{"energy_in", "energy_out"} {
			add(group(m.Role, m.Category), ch, id+"/"+ch)
		}
	}
	for _, v := range past {
		if !v.Class.Nested {
			add(group(v.Class.Role, v.Class.Category), v.Channel, pastName(v))
		}
	}
	return out
}

func sortedMeters(s *site.Site) []string {
	ids := make([]string, 0, len(s.Meters))
	for id := range s.Meters {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func terms(names []string) []Term {
	out := make([]Term, 0, len(names))
	for _, n := range names {
		out = append(out, Term{n, 1})
	}
	return out
}

func addSite(out map[string]Formula, m map[string][]string) {
	pv := terms(m[profile.RolePV+"/energy_out"])
	gIn := terms(m[profile.RoleGrid+"/energy_in"])
	gOut := terms(m[profile.RoleGrid+"/energy_out"])
	bIn := terms(m[profile.RoleBattery+"/energy_in"])
	bOut := terms(m[profile.RoleBattery+"/energy_out"])
	// Like evcc's home power: consumption minus loadpoints, wherever the loads are wired
	// (household or backup output of a hybrid inverter, behind the meter).
	var direct []Term
	for _, cat := range profile.Categories() {
		lp := terms(m["lp:"+cat+"/energy_in"])
		if len(lp) > 0 {
			out[site.QuantityLoadpoints+cat] = Formula{Terms: lp}
			direct = append(direct, lp...)
		}
	}
	cons := concat(pv, gIn, neg(gOut), bOut, neg(bIn))
	if len(pv) > 0 {
		out[site.QuantityPV] = Formula{Terms: pv}
		out[QuantitySelfConsumption] = Formula{Terms: concat(pv, neg(gOut)), Den: pv}
	}
	if len(bIn) > 0 {
		out[site.QuantityBatteryIn] = Formula{Terms: bIn}
		out[site.QuantityBatteryOut] = Formula{Terms: bOut}
	}
	out[site.QuantityGridIn] = Formula{Terms: gIn}
	out[site.QuantityGridOut] = Formula{Terms: gOut}
	out[QuantityGridNet] = Formula{Terms: concat(gOut, neg(gIn))}
	out[site.QuantityConsumption] = Formula{Terms: cons}
	out[site.QuantityHouseRest] = Formula{Terms: concat(cons, neg(direct))}
	out[QuantitySelfSufficiency] = Formula{Terms: concat(cons, neg(gIn)), Den: cons}
}

func neg(ts []Term) []Term {
	out := make([]Term, len(ts))
	for i, t := range ts {
		out[i] = Term{t.Series, -t.Coef}
	}
	return out
}

func concat(parts ...[]Term) []Term {
	var out []Term
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// Value is the result of a formula over one period.
type Value struct {
	Value     *float64 // Wh or percent; nil when there is no data
	Complete  bool
	Estimated bool
	Missing   []string // incomplete local days, sorted
}

// Evaluate applies f to the aggregates of its series (absent = no data).
func (f Formula) Evaluate(aggs map[string]Agg) Value {
	num := sum(f.Terms, aggs)
	quality := num
	var v float64
	ok := num.Data
	if f.Ratio() {
		den := sum(f.Den, aggs)
		quality = num.Combine(0, den)
		ok = quality.Data && den.Wh > 0
		if ok {
			v = util.Clamp(percent*num.Wh/den.Wh, 0, percent)
		}
	} else {
		v = num.Wh
	}
	ok = ok && !f.Unbalanced
	out := Value{
		Complete: ok && len(quality.Missing) == 0, Estimated: quality.Estimated,
		Missing: quality.Missing,
	}
	if ok {
		out.Value = &v
	}
	return out
}

const percent = 100

func sum(ts []Term, aggs map[string]Agg) Agg {
	acc := Agg{Data: len(ts) > 0}
	for _, t := range ts {
		acc = acc.Combine(t.Coef, aggs[t.Series])
	}
	return acc
}
