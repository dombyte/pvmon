package derive

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dombyte/pvmon/internal/profile"
	"github.com/dombyte/pvmon/internal/site"
	"github.com/dombyte/pvmon/internal/storage"
)

// A series that no meter writes any more (the meter was removed, renamed or changed its
// role) still counts in the site totals, with the class it was written with (spec 5.4).

// pastSeries returns those series of all: closed ones and ones the site does not name.
func pastSeries(s *site.Site, all []storage.StoredSeries) []storage.StoredSeries {
	current := map[string]bool{}
	for _, si := range s.Series() {
		current[si.Key()] = true
	}
	var out []storage.StoredSeries
	for _, v := range all {
		if v.Closed || !current[v.Meter+"/"+v.Channel] {
			out = append(out, v)
		}
	}
	return out
}

// pastName names a past series in a formula: the meter name may be in use again.
func pastName(v storage.StoredSeries) string {
	return v.Meter + "/" + v.Channel + "#" + strconv.FormatInt(v.ID, 10)
}

// group is what a meter of a role counts in; loadpoints count per category.
func group(role, category string) string {
	if role == profile.RoleConsumer {
		return "lp:" + category
	}
	return role
}

func (s *Service) past(ctx context.Context) ([]storage.StoredSeries, error) {
	all, err := s.read.ClassedSeries(ctx)
	if err != nil {
		return nil, fmt.Errorf("derive: %w", err)
	}
	return pastSeries(s.site, all), nil
}

// PastQuantities returns the names of the site quantities that removed series count in.
func (s *Service) PastQuantities(ctx context.Context) ([]string, error) {
	past, err := s.past(ctx)
	if err != nil || len(past) == 0 {
		return nil, err
	}
	removed := func(t Term) bool { return strings.Contains(t.Series, "#") }
	var out []string
	for name, f := range Catalogue(s.site, past...) {
		if f.Site && slices.ContainsFunc(f.Terms, removed) {
			out = append(out, name)
		}
	}
	return out, nil
}

// starts is where the series of site quantities begin, and for past series where they end.
// The first grid series has no start: no site quantity is meaningful without the grid.
func (s *Service) starts(ctx context.Context, fs []Formula, ids map[string]int64,
	past []storage.StoredSeries,
) (map[string]start, error) {
	if !slices.ContainsFunc(fs, Formula.spansMeters) && len(past) == 0 {
		return nil, nil
	}
	from, err := s.read.ActiveFrom(ctx, slices.Collect(maps.Values(ids)))
	if err != nil {
		return nil, fmt.Errorf("derive: %w", err)
	}
	out := map[string]start{}
	for name, id := range ids {
		out[name] = start{slot: from[id], day: s.date(from[id])}
	}
	grid := s.gridSeries(ids, past)
	s.end(out, past)
	for _, names := range grid {
		s.chain(out, names)
	}
	return out, nil
}

// end sets where the past series stop.
func (s *Service) end(starts map[string]start, past []storage.StoredSeries) {
	for _, v := range past {
		if st, ok := starts[pastName(v)]; ok {
			// A meter removed long after its last reading misses that time.
			st.end = max(v.Last+1, v.Until)
			st.endDay = s.date(st.end - 1)
			starts[pastName(v)] = st
		}
	}
}

func (s *Service) date(slot int64) string {
	return time.Unix(slot*storage.SlotSeconds, 0).In(s.loc).Format(time.DateOnly)
}

// gridSeries lists the grid series of ids per channel.
func (s *Service) gridSeries(ids map[string]int64, past []storage.StoredSeries,
) map[string][]string {
	out := map[string][]string{}
	for _, v := range past {
		if _, ok := ids[pastName(v)]; ok && v.Class.Role == profile.RoleGrid {
			out[v.Channel] = append(out[v.Channel], pastName(v))
		}
	}
	for name := range ids {
		if channel, ok := s.gridChannel(name); ok {
			out[channel] = append(out[channel], name)
		}
	}
	return out
}

// gridChannel is the channel of a series that the grid meter writes now.
func (s *Service) gridChannel(name string) (string, bool) {
	meter, channel, _ := strings.Cut(name, "/")
	m, ok := s.site.Meters[meter]
	return channel, ok && m.Role == profile.RoleGrid && !strings.Contains(channel, "#")
}

// chain makes one history of the grid series of a channel: each reaches to the next, so
// the time between them is missing and not zero, and the earliest has no start.
func (s *Service) chain(starts map[string]start, names []string) {
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Compare(starts[a].slot, starts[b].slot)
	})
	for i, name := range names[:len(names)-1] {
		st, next := starts[name], starts[names[i+1]].slot
		if st.ended() && next > st.end {
			st.end, st.endDay = next, s.date(next-1)
			starts[name] = st
		}
	}
	first := starts[names[0]]
	first.slot, first.day = 0, ""
	starts[names[0]] = first
}
