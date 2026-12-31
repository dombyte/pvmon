package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/dombyte/pvmon/internal/util"
)

// Correction returns the write interface of the data correction CLI jobs (spec 13).
func (s *Storage) Correction() CorrectionStore { return &correctionStore{s: s} }

type correctionStore struct{ s *Storage }

// Preview returns what Correct would change, per channel, and fails when it would refuse.
func (c *correctionStore) Preview(ctx context.Context, cor Correction,
) (out []ChannelSum, err error) {
	tx, err := c.s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("storage: preview: %w", err)
	}
	defer func() { _ = tx.Rollback() }() //nolint:errcheck // read only, nothing to keep
	t, err := c.s.checked(ctx, tx, cor)
	if err != nil {
		return nil, err
	}
	for _, x := range t {
		sum, err := sumRange(ctx, tx, x, cor)
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}
	return out, nil
}

// Correct excludes or swaps the range in one transaction, with its audit entry.
func (c *correctionStore) Correct(ctx context.Context, cor Correction, audit AuditEntry) error {
	tables := []string{
		"series", "b15_energy", "b15_gauge", "unplaced_energy", "derived_cache", "audit_log",
	}
	err := c.s.write(ctx, DomainCLI, tables, func(tx *sql.Tx) error {
		t, err := c.s.checked(ctx, tx, cor)
		if err != nil {
			return err
		}
		if cor.Swap {
			err = swapRange(ctx, tx, t, cor)
		} else {
			err = excludeRange(ctx, tx, t, cor)
		}
		if err != nil {
			return err
		}
		if err := insertAudit(ctx, tx, audit); err != nil {
			return err
		}
		return execAll(ctx, tx, statement{query: `DELETE FROM derived_cache`})
	})
	if err == nil {
		c.s.gen.Add(1)
	}
	return err
}

// checked resolves the series of a correction and refuses a range that pvmon cannot
// correct as a whole.
func (s *Storage) checked(ctx context.Context, tx *sql.Tx, cor Correction) ([]target, error) {
	ts, err := targets(ctx, tx, cor)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		for _, id := range t.ids {
			if err := s.checkCarry(ctx, tx, id, cor.From); err != nil {
				return nil, fmt.Errorf("%w: %s", err, t.channel)
			}
			if err := s.checkImported(ctx, tx, id, cor); err != nil {
				return nil, fmt.Errorf("%w: %s", err, t.channel)
			}
		}
	}
	return ts, nil
}

// checkCarry refuses a range that starts inside carried energy (spec 7.4). The limit is a
// midnight: an import ends its carry at the last slot of its first day, which is stored.
func (s *Storage) checkCarry(ctx context.Context, tx *sql.Tx, id, from int64) error {
	var before int64
	err := tx.QueryRowContext(ctx, `SELECT before_slot FROM carry WHERE key = ? AND wh <> 0`,
		strconv.FormatInt(id, 10)).Scan(&before)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("storage: carry of %d: %w", id, err)
	}
	start := util.Midnight(time.Unix(before*SlotSeconds, 0), s.loc)
	if from >= start.Unix()/SlotSeconds {
		return nil
	}
	return fmt.Errorf("%w, --from must be %s or later", ErrCarried,
		start.Format("2006-01-02T15:04"))
}

// checkImported refuses an edge inside a day whose energy is one imported bucket in its
// last slot (spec 7.8).
func (s *Storage) checkImported(ctx context.Context, tx *sql.Tx, id int64, cor Correction,
) error {
	for _, edge := range []int64{cor.From, cor.To} {
		t := time.Unix(edge*SlotSeconds, 0).In(s.loc)
		if t.Equal(util.Midnight(t, s.loc)) {
			continue
		}
		next := util.Day(t.Year(), t.Month(), t.Day()+1, s.loc)
		var imported bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM b15_energy
			WHERE series_id = ? AND slot = ? AND flags & ? <> 0)`,
			id, next.Unix()/SlotSeconds-1, FlagImported).Scan(&imported)
		if err != nil {
			return fmt.Errorf("storage: imported day of %d: %w", id, err)
		}
		if imported {
			return fmt.Errorf("%w (%s)", ErrImportedDay, t.Format(time.DateOnly))
		}
	}
	return nil
}

// target is a channel of the meter with its series.
type target struct {
	channel string
	ids     []int64
}

// targets resolves the series of a correction. A swap needs exactly one series of each
// energy channel; the power is optional.
func targets(ctx context.Context, tx *sql.Tx, cor Correction) ([]target, error) {
	if !cor.Swap {
		t, err := resolve(ctx, tx, cor.Meter, cor.Channel)
		if err == nil && len(t.ids) == 0 {
			err = fmt.Errorf("%w: %s/%s", ErrNoSeries, cor.Meter, cor.Channel)
		}
		return []target{t}, err
	}
	out := make([]target, 0, len(swapped()))
	for _, ch := range swapped() {
		t, err := swapTarget(ctx, tx, cor, ch)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, checkSpans(ctx, tx, out[:2], cor)
}

// swapped lists the channels of a swap in the order import, export, power.
func swapped() []string { return []string{"energy_in", "energy_out", "power"} }

func swappable(meter string, t target) error {
	switch {
	case len(t.ids) > 1:
		return fmt.Errorf("%w: %s/%s", ErrManySeries, meter, t.channel)
	case len(t.ids) == 0 && t.channel != "power":
		return fmt.Errorf("%w: %s/%s", ErrNoSeries, meter, t.channel)
	}
	return nil
}

// swapTarget is a channel of a swap with its one series in the range.
func swapTarget(ctx context.Context, tx *sql.Tx, cor Correction, ch string) (target, error) {
	t, err := resolve(ctx, tx, cor.Meter, ch)
	if err == nil && len(t.ids) > 1 {
		var with []int64
		with, err = inRange(ctx, tx, t.ids, cor)
		// Without data in the range nothing tells which generation receives the rows of the
		// other direction: refused. Power only negates what is there.
		if len(with) > 0 || ch == "power" {
			t.ids = with
		}
	}
	if err != nil {
		return t, err
	}
	return t, swappable(cor.Meter, t)
}

// inRange keeps the series with data in the range.
func inRange(ctx context.Context, tx *sql.Tx, ids []int64, cor Correction) ([]int64, error) {
	var out []int64
	for _, id := range ids {
		var has bool
		err := tx.QueryRowContext(ctx, `SELECT
			EXISTS(SELECT 1 FROM b15_energy WHERE series_id=?1 AND slot>=?2 AND slot<?3)
			OR EXISTS(SELECT 1 FROM b15_gauge WHERE series_id=?1 AND slot>=?2 AND slot<?3)
			OR EXISTS(SELECT 1 FROM unplaced_energy WHERE series_id=?1 AND last>=?2 AND first<?3)`,
			id, cor.From, cor.To).Scan(&has)
		if err != nil {
			return nil, fmt.Errorf("storage: data of series %d: %w", id, err)
		}
		if has {
			out = append(out, id)
		}
	}
	return out, nil
}

func resolve(ctx context.Context, tx *sql.Tx, meter, channel string) (target, error) {
	ids, err := channelSeries(ctx, tx, meter, channel)
	return target{channel: channel, ids: ids}, err
}

func channelSeries(ctx context.Context, tx *sql.Tx, meter, channel string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM series WHERE meter_id = ? AND channel = ?`, meter, channel)
	if err != nil {
		return nil, fmt.Errorf("storage: series %s/%s: %w", meter, channel, err)
	}
	defer func() { _ = rows.Close() }() // rows.Err reports the failures
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: series %s/%s: %w", meter, channel, err)
		}
		ids = append(ids, id)
	}
	return ids, wrapRows(rows.Err())
}

// checkSpans refuses a swap of a span that lies only partly in the range: its energy has
// no share per slot.
func checkSpans(ctx context.Context, tx *sql.Tx, ts []target, cor Correction) error {
	for _, t := range ts {
		var crosses bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM unplaced_energy
			WHERE series_id = ?1 AND first < ?3 AND last >= ?2
			AND (first < ?2 OR last >= ?3))`, t.ids[0], cor.From, cor.To).Scan(&crosses)
		if err != nil {
			return fmt.Errorf("storage: spans of %s: %w", t.channel, err)
		}
		if crosses {
			return fmt.Errorf("%w: %s", ErrSpanCrosses, t.channel)
		}
	}
	return nil
}

// sumRange counts the rows of a channel in the range; spans count when they overlap it.
func sumRange(ctx context.Context, tx *sql.Tx, t target, cor Correction) (ChannelSum, error) {
	out := ChannelSum{Channel: t.channel}
	for _, id := range t.ids {
		var buckets, spans, gauges int
		var wh, spanWh int64
		err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM b15_energy WHERE series_id=?1 AND slot>=?2 AND slot<?3),
			(SELECT coalesce(sum(wh),0) FROM b15_energy
				WHERE series_id=?1 AND slot>=?2 AND slot<?3),
			(SELECT count(*) FROM unplaced_energy WHERE series_id=?1 AND first<?3 AND last>=?2),
			(SELECT coalesce(sum(wh),0) FROM unplaced_energy
				WHERE series_id=?1 AND first<?3 AND last>=?2),
			(SELECT count(*) FROM b15_gauge WHERE series_id=?1 AND slot>=?2 AND slot<?3)`,
			id, cor.From, cor.To).Scan(&buckets, &wh, &spans, &spanWh, &gauges)
		if err != nil {
			return out, fmt.Errorf("storage: sum %s: %w", t.channel, err)
		}
		out.Buckets, out.Spans, out.Gauges = out.Buckets+buckets, out.Spans+spans, out.Gauges+gauges
		out.Wh, out.SpanWh = out.Wh+fromFixed(wh), out.SpanWh+fromFixed(spanWh)
	}
	return out, nil
}

// statement is one SQL write of a correction.
type statement struct {
	query string
	args  []any
}

func execAll(ctx context.Context, tx *sql.Tx, sts ...statement) error {
	for _, s := range sts {
		if _, err := tx.ExecContext(ctx, s.query, s.args...); err != nil {
			return fmt.Errorf("storage: correct: %w", err)
		}
	}
	return nil
}

func excludeRange(ctx context.Context, tx *sql.Tx, ts []target, cor Correction) error {
	for _, id := range ts[0].ids {
		a := []any{id, cor.From, cor.To}
		err := execAll(ctx, tx,
			// A span that goes leaves a gap also outside the range, where only the span
			// marked its periods incomplete. Its empty rows go: a row means "measured",
			// and a day of such rows would read 0 kWh.
			statement{
				`DELETE FROM b15_energy WHERE series_id=?1 AND wh=0 AND flags & ?4 <> 0
				AND EXISTS(SELECT 1 FROM unplaced_energy u WHERE u.series_id=?1 AND u.first<?3
				AND u.last>=?2 AND b15_energy.slot BETWEEN u.first AND u.last)`,
				append(a[:3:3], FlagUnplaced),
			},
			statement{
				`UPDATE b15_energy SET flags = flags | ?4 WHERE series_id=?1 AND EXISTS(
				SELECT 1 FROM unplaced_energy u WHERE u.series_id=?1 AND u.first<?3
				AND u.last>=?2 AND b15_energy.slot BETWEEN u.first AND u.last)`,
				append(a[:3:3], FlagGap),
			},
			statement{`DELETE FROM b15_energy WHERE series_id=?1 AND slot>=?2 AND slot<?3`, a},
			statement{`DELETE FROM b15_gauge WHERE series_id=?1 AND slot>=?2 AND slot<?3`, a},
			statement{`DELETE FROM unplaced_energy
				WHERE series_id=?1 AND first<?3 AND last>=?2`, a},
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// swapRange exchanges the energy rows of import and export (over the unused series -1) and
// turns the power around.
func swapRange(ctx context.Context, tx *sql.Tx, ts []target, cor Correction) error {
	in, out := ts[0].ids[0], ts[1].ids[0]
	move := func(table, slot string, from, to int64) statement {
		return statement{`UPDATE ` + table + ` SET series_id=?1 WHERE series_id=?2 AND ` +
			slot + `>=?3 AND ` + slot + `<?4`, []any{to, from, cor.From, cor.To}}
	}
	const spare = -1
	sts := []statement{
		move("b15_energy", "slot", in, spare), move("b15_energy", "slot", out, in),
		move("b15_energy", "slot", spare, out),
		move("unplaced_energy", "first", in, spare), move("unplaced_energy", "first", out, in),
		move("unplaced_energy", "first", spare, out),
		// A moved bucket may be older than the series that receives it.
		{
			`UPDATE series SET active_from = min(active_from, coalesce((SELECT min(slot)
			FROM b15_energy WHERE series_id = series.id), active_from)) WHERE id IN (?1, ?2)`,
			[]any{in, out},
		},
	}
	for _, id := range ts[2].ids {
		sts = append(sts, statement{`UPDATE b15_gauge SET avg=-avg, min=-max, max=-min
			WHERE series_id=?1 AND slot>=?2 AND slot<?3`, []any{id, cor.From, cor.To}})
	}
	return execAll(ctx, tx, sts...)
}
