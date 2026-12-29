package pdf

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dombyte/pvmon/internal/report"
)

func TestNiceMax(t *testing.T) {
	t.Parallel()
	for in, want := range map[float64]float64{0: 1, 1.5: 2, 2.2: 2.5, 4: 5, 7: 10, 10: 10, 180: 200} {
		assert.InDelta(t, want, niceMax(in), 1e-9, "%v", in)
	}
}

func TestChangeTextWithoutAChange(t *testing.T) {
	t.Parallel()
	en := newTr("en", texts())
	zero := 0.0
	for _, f := range []report.Figure{
		{Kind: report.KindRatio},
		{Kind: report.KindEnergy, Change: &zero}, // the base is 0: no percent
	} {
		text, color := changeText(en, f)
		assert.Equal(t, en.s("change.none"), text)
		assert.Equal(t, uint32(colorMuted), color)
	}
	assert.Equal(t, en.f("days.one", 1), en.plural(1, "days"))
}

// A failed drawing call stops the drawing and fails the write, with nothing written.
func TestStickyError(t *testing.T) {
	t.Parallel()
	d := newDoc(Meta{})
	d.newPage()
	d.rect(box{0, 0, 0, 10}, hex(colorInk)) // an empty rectangle is not drawn
	boom := errors.New("boom")
	d.fail(boom)
	d.text(box{0, 0, 10, 10}, "x", alignLeft)
	var buf bytes.Buffer
	require.ErrorIs(t, d.writeTo(&buf), boom)
	assert.Zero(t, buf.Len())
}

// Labels that would overlap are left out; long tables continue with a new header.
func TestCrowdedLayouts(t *testing.T) {
	t.Parallel()
	d := newDoc(Meta{})
	d.newPage()
	ticks := make([]string, 40)
	for i := range ticks {
		ticks[i] = "a long label"
	}
	d.xTicks(box{0, 0, contentW, 10}, ticks, 10)
	rows := make([][]string, 100)
	for i := range rows {
		rows[i] = []string{"a", "b"}
	}
	d.gridSmall([]float64{0, 0.5, 1}, []string{"one", "two"}, rows)
	assert.Equal(t, 3, d.pdf.GetNumberOfPages())
	require.NoError(t, d.err)
}

// One battery has no table of its own; two loadpoints of one category get a sum row;
// days without slots are named as estimated from the daily balance.
func TestSectionsWithFallbackDays(t *testing.T) {
	t.Parallel()
	r := report.Build(report.Input{
		Range: report.Range{From: day("2026-06-01"), To: day("2026-06-02")},
		Layout: report.Layout{
			Batteries: []report.Meter{{ID: "b"}},
			Loadpoints: []report.Meter{
				{ID: "a", Category: "wallbox"}, {ID: "c", Category: "wallbox"},
			},
		},
		Days: []report.Day{
			{Date: day("2026-06-01"), Values: map[string]float64{
				report.KeyConsumption: 1, report.KeyImport: 1, report.KeyExport: 0,
				report.KeyCharge: 0, report.KeyDischarge: 0, "lp:a": 1, "lp:c": 1,
			}},
		},
	})
	require.Equal(t, 1, r.Summary.FallbackDays)
	var buf bytes.Buffer
	require.NoError(t, Write(&buf, r, Meta{}))
	require.Len(t, r.Loadpoints.Categories, 1)
}
