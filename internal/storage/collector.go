package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type collectorStore struct{ s *Storage }

const maxCover = SlotSeconds

// EnsureSeries returns the IDs of the active series, creating missing ones from slot on.
func (c *collectorStore) EnsureSeries(ctx context.Context, slot int64, defs []SeriesDef,
) (map[SeriesKey]int64, error) {
	out := make(map[SeriesKey]int64, len(defs))
	tables := []string{"series", "series_source", "counter_state"}
	err := c.s.write(ctx, DomainCollector, tables, func(tx *sql.Tx) error {
		for _, d := range defs {
			id, err := ensureOne(ctx, tx, slot, d)
			if err != nil {
				return err
			}
			out[d.SeriesKey] = id
			if err := noteSource(ctx, tx, id, slot, d); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// ensureOne returns the active series of d. A series keeps the class it was written with:
// another class starts a new series from slot on, so the past totals stay.
func ensureOne(ctx context.Context, tx *sql.Tx, slot int64, d SeriesDef) (int64, error) {
	cur, err := activeSeries(ctx, tx, d.SeriesKey)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return insertSeries(ctx, tx, slot, d)
	case err != nil:
		return 0, fmt.Errorf("storage: find series %s/%s: %w", d.Meter, d.Channel, err)
	case d.Class.Role == "" || cur.class == d.Class:
		return cur.id, nil
	case cur.class.Role == "": // an older release: fill it in
		return cur.id, setClass(ctx, tx, cur.id, d.Class)
	}
	return reclassed(ctx, tx, cur.id, slot, d)
}

// reclassed starts a new series after the data of series id; without data there is nothing
// to keep apart. The clock can be behind that data.
func reclassed(ctx context.Context, tx *sql.Tx, id, slot int64, d SeriesDef) (int64, error) {
	var last sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT max(slot) FROM (
		SELECT max(slot) AS slot FROM b15_energy WHERE series_id=?1
		UNION ALL SELECT max(slot) FROM b15_gauge WHERE series_id=?1)`, id).Scan(&last)
	if err != nil {
		return 0, fmt.Errorf("storage: data of %s/%s: %w", d.Meter, d.Channel, err)
	}
	if !last.Valid {
		return id, setClass(ctx, tx, id, d.Class)
	}
	return replaceSeries(ctx, tx, id, max(slot, last.Int64+1), d)
}

type seriesRow struct {
	id, from int64
	class    SeriesClass
}

func activeSeries(ctx context.Context, tx *sql.Tx, key SeriesKey) (seriesRow, error) {
	var r seriesRow
	err := tx.QueryRowContext(ctx, `SELECT id, active_from, ifnull(role, ''),
		ifnull(category, ''), ifnull(nested, 0) FROM series
		WHERE meter_id=? AND channel=? AND active_to IS NULL`, key.Meter, key.Channel,
	).Scan(&r.id, &r.from, &r.class.Role, &r.class.Category, &r.class.Nested)
	return r, err
}

// replaceSeries closes series id at slot and starts the series of d there.
func replaceSeries(ctx context.Context, tx *sql.Tx, id, slot int64, d SeriesDef,
) (int64, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE series SET active_to=? WHERE id=?`,
		slot, id); err != nil {
		return 0, fmt.Errorf("storage: close series %s/%s: %w", d.Meter, d.Channel, err)
	}
	next, err := insertSeries(ctx, tx, slot, d)
	if err != nil {
		return 0, err
	}
	// The counter goes on: without its last reading the energy since then would be lost.
	if _, err := tx.ExecContext(ctx, `UPDATE counter_state SET series_id=? WHERE series_id=?`,
		next, id); err != nil {
		return 0, fmt.Errorf("storage: counter of %s/%s: %w", d.Meter, d.Channel, err)
	}
	return next, nil
}

func insertSeries(ctx context.Context, tx *sql.Tx, slot int64, d SeriesDef) (int64, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO series(meter_id, channel, kind, origin, hidden,
		unit, active_from) VALUES(?1,?2,?3,?4,?5,?6, max(?7, ifnull((SELECT max(active_from)+1
		FROM series WHERE meter_id=?1 AND channel=?2), ?7)))`, d.Meter, d.Channel, d.Kind,
		d.Origin, boolInt(d.Hidden), d.Unit, slot)
	if err != nil {
		return 0, fmt.Errorf("storage: create series %s/%s: %w", d.Meter, d.Channel, err)
	}
	id, _ := res.LastInsertId() //nolint:errcheck // never fails with SQLite
	if d.Class.Role == "" {
		return id, nil
	}
	return id, setClass(ctx, tx, id, d.Class)
}

func setClass(ctx context.Context, tx *sql.Tx, id int64, c SeriesClass) error {
	_, err := tx.ExecContext(ctx, `UPDATE series SET role=?, category=?, nested=? WHERE id=?`,
		c.Role, c.Category, boolInt(c.Nested), id)
	if err != nil {
		return fmt.Errorf("storage: class of series %d: %w", id, err)
	}
	return nil
}

// noteSource records the source of a series from slot on, when it differs from the newest.
func noteSource(ctx context.Context, tx *sql.Tx, id, slot int64, d SeriesDef) error {
	if d.Source == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO series_source(series_id, slot, source)
		SELECT ?1, ?2, ?3 WHERE ?3 IS NOT (SELECT source FROM series_source
			WHERE series_id=?1 AND slot<=?2 ORDER BY slot DESC LIMIT 1)
		ON CONFLICT(series_id, slot) DO UPDATE SET source=excluded.source`,
		id, slot, d.Source)
	if err != nil {
		return fmt.Errorf("storage: source of series %s/%s: %w", d.Meter, d.Channel, err)
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SeriesID returns the active series of a meter channel.
func (c *collectorStore) SeriesID(ctx context.Context, key SeriesKey) (int64, error) {
	return (&readStore{s: c.s}).SeriesID(ctx, key)
}

// CounterStates loads the persisted counter states of ids; missing ids are absent.
func (c *collectorStore) CounterStates(ctx context.Context, ids []int64,
) (map[int64]CounterState, error) {
	out := map[int64]CounterState{}
	if len(ids) == 0 {
		return out, nil
	}
	in := placeholders(len(ids))
	//nolint:gosec // only "?" placeholders are concatenated; all values are bound
	q := `SELECT series_id, raw, at, reset, seen, gap, resolution,
		coalesce(source, '') FROM counter_state
		WHERE series_id IN (` + in + `)`
	rows, err := c.s.db.QueryContext(ctx, q, int64Args(ids)...)
	if err != nil {
		return nil, fmt.Errorf("storage: counter states: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			st  CounterState
			dir *float64 // the column is named resolution (SPEC.md section 7.1)
		)
		if err := rows.Scan(&st.SeriesID, &st.Raw, &st.At, &st.ResetAt, &st.Seen,
			&st.GapFrom, &dir, &st.Source); err != nil {
			return nil, fmt.Errorf("storage: scan counter state: %w", err)
		}
		st.Reversed = reversedOf(dir)
		out[st.SeriesID] = st
	}
	return out, wrapRows(rows.Err())
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func int64Args(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

func wrapRows(err error) error {
	if err != nil {
		return fmt.Errorf("storage: rows: %w", err)
	}
	return nil
}

// progressRows is how often a flush reports progress.
const progressRows = 1000

// Flush writes gauge and energy buckets, spans and counter states in one transaction; energy is
// added to stored buckets, gauges are merged by covered seconds (spec 5.1, 5.3).
func (c *collectorStore) Flush(ctx context.Context, b Batch) error {
	tables := []string{"b15_gauge", "b15_energy", "unplaced_energy", "counter_state"}
	if len(b.Replayed) > 0 {
		tables = append(tables, "pending_poll")
	}
	return c.s.write(ctx, DomainCollector, tables, func(tx *sql.Tx) error {
		slots, err := writeBuckets(ctx, tx, b)
		if err != nil {
			return err
		}
		// The slots of a span are in the energy buckets, so they invalidate its days.
		if err := addSpans(ctx, tx, b.Spans); err != nil {
			return err
		}
		if err := saveCounters(ctx, tx, b.Counters); err != nil {
			return err
		}
		if err := dropReplayed(ctx, tx, b.Replayed); err != nil {
			return err
		}
		return c.s.invalidate(ctx, tx, slots, b.TodayStart)
	})
}

// writeBuckets upserts the buckets and returns their slots. A batch after a long outage
// has many rows, so each statement is prepared once.
func writeBuckets(ctx context.Context, tx *sql.Tx, b Batch) ([]int64, error) {
	slots := make([]int64, 0, len(b.Gauges)+len(b.Energy))
	step := func(slot int64) {
		slots = append(slots, slot)
		if b.Progress != nil && len(slots)%progressRows == 0 {
			b.Progress()
		}
	}
	if err := writeGauges(ctx, tx, b.Gauges, step); err != nil {
		return nil, err
	}
	return slots, writeEnergy(ctx, tx, b.Energy, step)
}

func writeGauges(ctx context.Context, tx *sql.Tx, gs []GaugeBucket, step func(int64)) error {
	return prepared(ctx, tx, upsertGaugeSQL, func(stmt *sql.Stmt) error {
		for _, g := range gs {
			if err := upsertGauge(ctx, stmt, g); err != nil {
				return err
			}
			step(g.Slot)
		}
		return nil
	})
}

func writeEnergy(ctx context.Context, tx *sql.Tx, es []EnergyBucket, step func(int64)) error {
	return prepared(ctx, tx, upsertEnergySQL, func(stmt *sql.Stmt) error {
		for _, e := range es {
			if err := upsertEnergy(ctx, stmt, e); err != nil {
				return err
			}
			step(e.Slot)
		}
		return nil
	})
}

// prepared runs fn with query prepared in tx.
func prepared(ctx context.Context, tx *sql.Tx, query string, fn func(*sql.Stmt) error) error {
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("storage: prepare: %w", err)
	}
	defer stmt.Close()
	return fn(stmt)
}

const upsertGaugeSQL = `INSERT INTO b15_gauge(series_id, slot, avg, min, max, cover)
	VALUES(?,?,?,?,?,?) ON CONFLICT(series_id, slot) DO UPDATE SET
	avg = CASE WHEN cover + excluded.cover > 0
		THEN CAST(round((avg * cover + excluded.avg * excluded.cover) * 1.0
			/ (cover + excluded.cover)) AS INTEGER)
		ELSE excluded.avg END,
	min = min(min, excluded.min), max = max(max, excluded.max),
	cover = min(?, cover + excluded.cover)`

const upsertEnergySQL = `INSERT INTO b15_energy(series_id, slot, wh, counter, flags)
	VALUES(?,?,?,?,?) ON CONFLICT(series_id, slot) DO UPDATE SET
	wh = wh + excluded.wh, counter = coalesce(excluded.counter, counter),
	flags = flags | excluded.flags`

func upsertGauge(ctx context.Context, stmt *sql.Stmt, g GaugeBucket) error {
	vals, err := fixedAll(g.Avg, g.Min, g.Max)
	if err != nil {
		return fmt.Errorf("storage: gauge %d/%d: %w", g.SeriesID, g.Slot, err)
	}
	_, err = stmt.ExecContext(ctx, g.SeriesID, g.Slot, vals[0], vals[1], vals[2], g.Cover,
		maxCover)
	if err != nil {
		return fmt.Errorf("storage: upsert gauge %d/%d: %w", g.SeriesID, g.Slot, err)
	}
	return nil
}

func upsertEnergy(ctx context.Context, stmt *sql.Stmt, e EnergyBucket) error {
	wh, err := toFixed(e.Wh)
	if err != nil {
		return fmt.Errorf("storage: energy %d/%d: %w", e.SeriesID, e.Slot, err)
	}
	counter, err := toFixedPtr(e.Counter)
	if err != nil {
		return fmt.Errorf("storage: counter %d/%d: %w", e.SeriesID, e.Slot, err)
	}
	_, err = stmt.ExecContext(ctx, e.SeriesID, e.Slot, wh, counter, e.Flags)
	if err != nil {
		return fmt.Errorf("storage: upsert energy %d/%d: %w", e.SeriesID, e.Slot, err)
	}
	return nil
}

func addSpans(ctx context.Context, tx *sql.Tx, spans []Span) error {
	for _, s := range spans {
		wh, err := toFixed(s.Wh)
		if err != nil {
			return fmt.Errorf("storage: span %d/%d: %w", s.SeriesID, s.First, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO unplaced_energy(series_id, first, last, wh)
			VALUES(?,?,?,?) ON CONFLICT(series_id, first, last) DO UPDATE SET
			wh = wh + excluded.wh`, s.SeriesID, s.First, s.Last, wh)
		if err != nil {
			return fmt.Errorf("storage: add span %d/%d: %w", s.SeriesID, s.First, err)
		}
	}
	return nil
}

// The direction in counter_state.resolution. Up to v0.7.1 the column held the resolution
// of the counter (never negative), so these values mark what a later release wrote.
const (
	dirAsCounted = -1
	dirReversed  = -2
)

func reversedOf(v *float64) *bool {
	if v == nil || (*v != dirAsCounted && *v != dirReversed) {
		return nil
	}
	r := *v == dirReversed
	return &r
}

func directionValue(reversed *bool) any {
	switch {
	case reversed == nil:
		return nil
	case *reversed:
		return dirReversed
	}
	return dirAsCounted
}

func saveCounters(ctx context.Context, tx *sql.Tx, states []CounterState) error {
	for _, st := range states {
		_, err := tx.ExecContext(ctx, `INSERT INTO counter_state(series_id, raw, at, reset,
			seen, gap, resolution, source) VALUES(?,?,?,?,?,?,?,?)
			ON CONFLICT(series_id) DO UPDATE SET raw=excluded.raw, at=excluded.at,
			reset=excluded.reset, seen=excluded.seen, gap=excluded.gap,
			resolution=excluded.resolution, source=excluded.source`,
			st.SeriesID, st.Raw, st.At, st.ResetAt, st.Seen, st.GapFrom,
			directionValue(st.Reversed), st.Source)
		if err != nil {
			return fmt.Errorf("storage: save counter %d: %w", st.SeriesID, err)
		}
	}
	return nil
}

// AddStatus stores status changes.
func (c *collectorStore) AddStatus(ctx context.Context, events []StatusEvent) error {
	return c.s.write(ctx, DomainCollector, []string{"status_event"}, func(tx *sql.Tx) error {
		for _, e := range events {
			_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO status_event(device_id,
				register, at, code) VALUES(?,?,?,?)`, e.Device, e.Register, e.At, e.Code)
			if err != nil {
				return fmt.Errorf("storage: add status %s/%s: %w", e.Device, e.Register, err)
			}
		}
		return nil
	})
}

// LastStatus returns the newest event per register of a device.
func (c *collectorStore) LastStatus(ctx context.Context, device string,
) (map[string]StatusEvent, error) {
	rows, err := c.s.db.QueryContext(ctx, `SELECT device_id, register, max(at), code
		FROM status_event WHERE device_id=? GROUP BY register`, device)
	if err != nil {
		return nil, fmt.Errorf("storage: last status: %w", err)
	}
	defer rows.Close()
	out := map[string]StatusEvent{}
	for rows.Next() {
		var e StatusEvent
		if err := rows.Scan(&e.Device, &e.Register, &e.At, &e.Code); err != nil {
			return nil, fmt.Errorf("storage: scan status: %w", err)
		}
		out[e.Register] = e
	}
	return out, wrapRows(rows.Err())
}
