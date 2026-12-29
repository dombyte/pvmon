package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

type readStore struct{ s *Storage }

// SumEnergy sums one series over slots [from, to) in one SQL query, with the spans that
// lie inside; flags are ORed.
func (r *readStore) SumEnergy(ctx context.Context, seriesID, from, to int64,
) (EnergyTotal, error) {
	var (
		t  EnergyTotal
		wh int64
	)
	err := r.s.db.QueryRowContext(ctx, `SELECT coalesce(sum(wh), 0) +
		(SELECT coalesce(sum(wh), 0) FROM unplaced_energy
			WHERE series_id=? AND first>=? AND last<?), count(*),
		coalesce(max(flags & 1), 0) | coalesce(max(flags & 2), 0) |
		coalesce(max(flags & 4), 0) |
		coalesce(max(flags & 8), 0) | coalesce(max(flags & 16), 0)
		FROM b15_energy WHERE series_id=? AND slot>=? AND slot<?`,
		seriesID, from, to, seriesID, from, to,
	).Scan(&wh, &t.Buckets, &t.Flags)
	if err != nil {
		return EnergyTotal{}, fmt.Errorf("storage: sum energy: %w", err)
	}
	t.Wh = fromFixed(wh)
	return t, nil
}

// EnergyBuckets returns the energy buckets of a series in [from, to), ordered by slot.
func (r *readStore) EnergyBuckets(ctx context.Context, seriesID, from, to int64,
) ([]EnergyBucket, error) {
	rows, err := r.s.db.QueryContext(ctx, `SELECT series_id, slot, wh, counter, flags
		FROM b15_energy WHERE series_id=? AND slot>=? AND slot<? ORDER BY slot`,
		seriesID, from, to)
	if err != nil {
		return nil, fmt.Errorf("storage: energy buckets: %w", err)
	}
	defer rows.Close()
	var out []EnergyBucket
	for rows.Next() {
		var (
			b       EnergyBucket
			wh      int64
			counter sql.NullInt64
		)
		if err := rows.Scan(&b.SeriesID, &b.Slot, &wh, &counter, &b.Flags); err != nil {
			return nil, fmt.Errorf("storage: scan energy: %w", err)
		}
		b.Wh, b.Counter = fromFixed(wh), fromFixedNull(counter)
		out = append(out, b)
	}
	return out, wrapRows(rows.Err())
}

// GaugeBuckets returns the gauge buckets of a series in [from, to), ordered by slot.
func (r *readStore) GaugeBuckets(ctx context.Context, seriesID, from, to int64,
) ([]GaugeBucket, error) {
	rows, err := r.s.db.QueryContext(ctx, `SELECT series_id, slot, avg, min, max, cover
		FROM b15_gauge WHERE series_id=? AND slot>=? AND slot<? ORDER BY slot`,
		seriesID, from, to)
	if err != nil {
		return nil, fmt.Errorf("storage: gauge buckets: %w", err)
	}
	defer rows.Close()
	var out []GaugeBucket
	for rows.Next() {
		var (
			g           GaugeBucket
			avg, lo, hi int64
		)
		if err := rows.Scan(&g.SeriesID, &g.Slot, &avg, &lo, &hi, &g.Cover); err != nil {
			return nil, fmt.Errorf("storage: scan gauge: %w", err)
		}
		g.Avg, g.Min, g.Max = fromFixed(avg), fromFixed(lo), fromFixed(hi)
		out = append(out, g)
	}
	return out, wrapRows(rows.Err())
}

// SeriesID returns the active series of a meter channel.
func (r *readStore) SeriesID(ctx context.Context, key SeriesKey) (int64, error) {
	var id int64
	err := r.s.db.QueryRowContext(ctx, `SELECT id FROM series WHERE meter_id=? AND channel=?
		AND active_to IS NULL`, key.Meter, key.Channel).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%w: series %s/%s", ErrNotFound, key.Meter, key.Channel)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: series id: %w", err)
	}
	return id, nil
}

// ActiveFrom returns the slot each series begins at.
func (r *readStore) ActiveFrom(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out := make(map[int64]int64, len(ids))
	for _, id := range ids {
		var slot int64
		err := r.s.db.QueryRowContext(ctx, `SELECT active_from FROM series WHERE id=?`, id).
			Scan(&slot)
		if err != nil {
			return nil, fmt.Errorf("storage: series %d active_from: %w", id, err)
		}
		out[id] = slot
	}
	return out, nil
}

// FirstSlot returns the earliest slot of any energy or gauge bucket; ok is false when
// nothing is stored yet. The primary keys start with series_id, so it asks per series: a
// min(slot) over the whole table scans it.
func (r *readStore) FirstSlot(ctx context.Context) (int64, bool, error) {
	var slot sql.NullInt64
	err := r.s.db.QueryRowContext(ctx, `SELECT min(m) FROM (
		SELECT (SELECT min(slot) FROM b15_energy WHERE series_id=s.id) AS m FROM series s
		UNION ALL
		SELECT (SELECT min(slot) FROM b15_gauge WHERE series_id=s.id) FROM series s)`,
	).Scan(&slot)
	if err != nil {
		return 0, false, fmt.Errorf("storage: first slot: %w", err)
	}
	return slot.Int64, slot.Valid, nil
}

// maxInList caps the variables of one IN list, far below SQLite's variable limit.
const maxInList = 500

// chunks splits items into slices of at most maxInList elements.
func chunks[T any](items []T) [][]T {
	var out [][]T
	for len(items) > maxInList {
		out = append(out, items[:maxInList])
		items = items[maxInList:]
	}
	if len(items) > 0 {
		out = append(out, items)
	}
	return out
}

// SumEnergyMany sums several series over slots [from, to), one grouped query per chunk.
func (r *readStore) SumEnergyMany(ctx context.Context, ids []int64, from, to, closedBefore int64,
) (map[int64]EnergySum, error) {
	out := make(map[int64]EnergySum, len(ids))
	for _, part := range chunks(ids) {
		//nolint:gosec // only "?" placeholders are concatenated; all values are bound
		q := `SELECT series_id, sum(wh), count(*),
			coalesce(sum(slot < ? AND (flags & 2) = 0), 0),
			coalesce(max((flags & 3) != 0), 0), coalesce(max((flags & 8) != 0), 0)
			FROM b15_energy WHERE series_id IN (` + placeholders(len(part)) + `)
			AND slot>=? AND slot<? GROUP BY series_id`
		args := append([]any{closedBefore}, int64Args(part)...)
		rows, err := r.s.db.QueryContext(ctx, q, append(args, from, to)...)
		if err != nil {
			return nil, fmt.Errorf("storage: sum energy many: %w", err)
		}
		err = scanEnergySums(rows, out)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanEnergySums(rows *sql.Rows, out map[int64]EnergySum) error {
	defer rows.Close()
	for rows.Next() {
		var (
			id  int64
			wh  int64
			sum EnergySum
			est int
			imp int
		)
		if err := rows.Scan(&id, &wh, &sum.Buckets, &sum.Closed, &est, &imp); err != nil {
			return fmt.Errorf("storage: scan energy sum: %w", err)
		}
		sum.Wh = fromFixed(wh)
		sum.Estimated = est != 0
		sum.Imported = imp != 0
		out[id] = sum
	}
	return wrapRows(rows.Err())
}

// CountSlots counts the slots of ids by quality in [from, to), one grouped query per
// chunk. Flags: 1 estimated, 2 gap, 8 imported, 16 unplaced.
func (r *readStore) CountSlots(ctx context.Context, ids []int64, from, to int64,
) (map[int64]SlotCount, error) {
	out := make(map[int64]SlotCount, len(ids))
	for _, part := range chunks(ids) {
		// shortcut: an imported bucket counts as 96 slots although it stands for one local
		// day (92 or 100 slots on a DST change); count by day if that ever shows.
		//nolint:gosec // only "?" placeholders are concatenated; all values are bound
		q := `SELECT series_id,
			sum(CASE WHEN (flags & 19) = 0 THEN iif((flags & 8) != 0, 96, 1) ELSE 0 END),
			sum(CASE WHEN (flags & 19) = 1 THEN iif((flags & 8) != 0, 96, 1) ELSE 0 END)
			FROM b15_energy WHERE series_id IN (` + placeholders(len(part)) + `)
			AND slot>=? AND slot<? GROUP BY series_id`
		rows, err := r.s.db.QueryContext(ctx, q, append(int64Args(part), from, to)...)
		if err != nil {
			return nil, fmt.Errorf("storage: count slots: %w", err)
		}
		if err := scanSlotCounts(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanSlotCounts(rows *sql.Rows, out map[int64]SlotCount) error {
	defer rows.Close()
	for rows.Next() {
		var (
			id int64
			c  SlotCount
		)
		if err := rows.Scan(&id, &c.Measured, &c.Estimated); err != nil {
			return fmt.Errorf("storage: scan slot count: %w", err)
		}
		out[id] = c
	}
	return wrapRows(rows.Err())
}

// Spans returns the spans of ids that overlap the slots [from, to), one query per chunk.
func (r *readStore) Spans(ctx context.Context, ids []int64, from, to int64) ([]Span, error) {
	var out []Span
	for _, part := range chunks(ids) {
		//nolint:gosec // only "?" placeholders are concatenated; all values are bound
		q := `SELECT series_id, first, last, wh FROM unplaced_energy WHERE series_id IN (` +
			placeholders(len(part)) + `) AND last>=? AND first<?
			ORDER BY series_id, first, last`
		rows, err := r.s.db.QueryContext(ctx, q, append(int64Args(part), from, to)...)
		if err != nil {
			return nil, fmt.Errorf("storage: spans: %w", err)
		}
		if out, err = scanSpans(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanSpans(rows *sql.Rows, out []Span) ([]Span, error) {
	defer rows.Close()
	for rows.Next() {
		var (
			s  Span
			wh int64
		)
		if err := rows.Scan(&s.SeriesID, &s.First, &s.Last, &wh); err != nil {
			return nil, fmt.Errorf("storage: scan span: %w", err)
		}
		s.Wh = fromFixed(wh)
		out = append(out, s)
	}
	return out, wrapRows(rows.Err())
}

// Carry returns the carried energy per series ID; keys that are no series IDs are ignored.
func (r *readStore) Carry(ctx context.Context, ids []int64) (map[int64]float64, error) {
	out := make(map[int64]float64, len(ids))
	for _, part := range chunks(ids) {
		keys := make([]any, len(part))
		for i, id := range part {
			keys[i] = strconv.FormatInt(id, 10)
		}
		//nolint:gosec // only "?" placeholders are concatenated; all values are bound
		rows, err := r.s.db.QueryContext(ctx, `SELECT key, wh FROM carry WHERE key IN (`+
			placeholders(len(part))+`)`, keys...)
		if err != nil {
			return nil, fmt.Errorf("storage: carry: %w", err)
		}
		if err := scanCarry(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanCarry(rows *sql.Rows, out map[int64]float64) error {
	defer rows.Close()
	for rows.Next() {
		var (
			key string
			wh  float64
		)
		if err := rows.Scan(&key, &wh); err != nil {
			return fmt.Errorf("storage: scan carry: %w", err)
		}
		if id, err := strconv.ParseInt(key, 10, 64); err == nil {
			out[id] = wh
		}
	}
	return wrapRows(rows.Err())
}

// StatusEvents returns the status changes of a device with from <= at < to (unix ms),
// newest first and at most limit; if fewer, plus per register the change active at from
// (spec 9.1).
func (r *readStore) StatusEvents(ctx context.Context, device string, from, to int64,
	limit int,
) ([]StatusEvent, error) {
	in, err := r.statusQuery(ctx, `SELECT device_id, register, at, code FROM status_event
		WHERE device_id=? AND at>=? AND at<? ORDER BY at DESC, register LIMIT ?`,
		device, from, to, limit)
	if err != nil {
		return nil, err
	}
	// Cut off at the limit: the state at from says nothing about the changes kept.
	if len(in) == limit {
		return in, nil
	}
	before, err := r.statusBefore(ctx, device, from)
	if err != nil {
		return nil, err
	}
	return append(in, before...), nil
}

// The reads without a limit: none may sort, a test reads their query plans.
const (
	sqlStatusBefore = `SELECT device_id, register, max(at), code FROM status_event
		WHERE device_id=? AND at<? GROUP BY register ORDER BY register`
	sqlStatusSince = `SELECT device_id, register, at, code FROM status_event
		WHERE device_id=? AND at>=? AND at<? ORDER BY at, register`
)

// statusBefore returns the newest change of each register before at, by register.
func (r *readStore) statusBefore(ctx context.Context, device string, at int64,
) ([]StatusEvent, error) {
	return r.statusQuery(ctx, sqlStatusBefore, device, at)
}

// EachStatus implements ReadStore.
func (r *readStore) EachStatus(ctx context.Context, device string, from, to int64,
	f func(StatusEvent),
) error {
	before, err := r.statusBefore(ctx, device, from)
	if err != nil {
		return err
	}
	slices.SortStableFunc(before, func(a, b StatusEvent) int { return cmp.Compare(a.At, b.At) })
	for _, e := range before {
		f(e)
	}
	return r.eachStatusRow(ctx, f, sqlStatusSince, device, from, to)
}

func (r *readStore) statusQuery(ctx context.Context, q string, args ...any,
) ([]StatusEvent, error) {
	var out []StatusEvent
	err := r.eachStatusRow(ctx, func(e StatusEvent) { out = append(out, e) }, q, args...)
	return out, err
}

func (r *readStore) eachStatusRow(ctx context.Context, f func(StatusEvent), q string, args ...any,
) error {
	rows, err := r.s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("storage: status events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e StatusEvent
		if err := rows.Scan(&e.Device, &e.Register, &e.At, &e.Code); err != nil {
			return fmt.Errorf("storage: scan status: %w", err)
		}
		f(e)
	}
	return wrapRows(rows.Err())
}
