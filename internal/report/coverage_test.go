package report

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPINames(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ratio", KindRatio.String())
	assert.Equal(t, "energy", KindEnergy.String())
	assert.Equal(t, "higher", HigherIsBetter.String())
	assert.Equal(t, "lower", LowerIsBetter.String())
	assert.Equal(t, "neutral", Neutral.String())
	r := Range{From: day("2026-10-01"), To: day("2026-10-31")}
	assert.Equal(t, "2026-10-01..2026-10-31", r.String())
	d, err := ParseDay("2026-10-01")
	require.NoError(t, err)
	assert.Equal(t, r.From, d)
	_, err = ParseDay("1.10.2026")
	require.ErrorIs(t, err, ErrInvalidRange)
}

func TestYearBuckets(t *testing.T) {
	t.Parallel()
	got := Build(Input{
		Range:       Range{From: day("2025-12-31"), To: day("2026-01-01")},
		Granularity: ByYear,
	}).Buckets
	require.Len(t, got, 2)
	assert.Equal(t, "2025", got[0].Key)
	assert.Equal(t, "2026", got[1].Key)
	assert.True(t, got[0].Partial)
}

// A day without a partner in the comparison period is left out of the matched days.
func TestMatchDaysWithoutPartner(t *testing.T) {
	t.Parallel()
	cur := []Day{{Date: day("2028-02-28")}, {Date: day("2028-02-29")}}
	base := []Day{{Date: day("2027-02-28")}}
	r := Range{From: day("2028-02-28"), To: day("2028-02-29")}
	cmp, _ := CompareLastYear.Of(r)
	a, b := matchDays(cur, base, func(d time.Time) (time.Time, bool) {
		return partner(d, CompareLastYear, r, cmp)
	})
	assert.Equal(t, cur[:1], a)
	assert.Equal(t, base, b)
}

// Without a complete loadpoint day there is no house value, not a house of 0 kWh.
func TestLoadpointsWithoutCompleteDays(t *testing.T) {
	t.Parallel()
	lp := loadpoints(nil, []Meter{{ID: "wb", Category: "wallbox"}})
	require.NotNil(t, lp)
	assert.Nil(t, lp.House)
	assert.Nil(t, lp.HouseSolarShare)
	assert.Zero(t, lp.CompleteDays)
}

// Against the previous period, days match by position; a 31st has no partner in 30 days.
func TestPartnerPrevious(t *testing.T) {
	t.Parallel()
	r := Range{From: day("2026-10-01"), To: day("2026-10-31")}
	cmp, _ := ComparePrevious.Of(r)
	p, ok := partner(day("2026-10-02"), ComparePrevious, r, cmp)
	assert.True(t, ok)
	assert.Equal(t, day("2026-09-02"), p)
	_, ok = partner(day("2026-10-31"), ComparePrevious, r, cmp)
	assert.False(t, ok)
}
