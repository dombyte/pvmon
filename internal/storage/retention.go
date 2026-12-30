package storage

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

// metaPurgedBefore is the meta key with the first slot the retention kept (spec 7.4).
const metaPurgedBefore = "purged_before"

// Retention returns the write interface of the retention job.
func (s *Storage) Retention() RetentionStore { return &retentionStore{s: s} }

type retentionStore struct{ s *Storage }

// HasData reports whether any bucket lies in the slots [from, to).
func (r *retentionStore) HasData(ctx context.Context, from, to int64) (bool, error) {
	var found bool
	err := r.s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM series s WHERE
		EXISTS(SELECT 1 FROM b15_energy WHERE series_id=s.id AND slot>=?1 AND slot<?2)
		OR EXISTS(SELECT 1 FROM b15_gauge WHERE series_id=s.id AND slot>=?1 AND slot<?2))`,
		from, to).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("storage: has data: %w", err)
	}
	return found, nil
}

// OldestSlot returns the earliest slot of any bucket, also one of an unset clock: the
// purge deletes it, so it counts for the backup before.
func (r *retentionStore) OldestSlot(ctx context.Context) (int64, bool, error) {
	return (&readStore{s: r.s}).minSlot(ctx, math.MinInt64)
}

// Purge deletes everything before cut, a local midnight, in one transaction and returns
// the number of rows deleted. The energy of the purged buckets and spans is added to
// carry, so lifetime totals do not change. A span that reaches past cut stays whole.
func (r *retentionStore) Purge(ctx context.Context, cut time.Time) (int64, error) {
	tables := []string{
		"b15_energy", "b15_gauge", "unplaced_energy", "carry", "status_event", "audit_log",
		"derived_cache", "meta",
	}
	var rows int64
	err := r.s.write(ctx, DomainRetention, tables, func(tx *sql.Tx) (err error) {
		slot := cut.Unix() / SlotSeconds
		buckets, err := purgeBuckets(ctx, tx, slot)
		if err != nil {
			return err
		}
		logs, err := purgeLogs(ctx, tx, cut.UnixMilli())
		if err != nil {
			return err
		}
		if rows = buckets + logs; rows == 0 {
			return nil
		}
		// Readers that started before this commit must not keep what they saw.
		r.s.gen.Add(1)
		return r.afterPurge(ctx, tx, cut, buckets > 0)
	})
	if err != nil {
		return 0, err
	}
	return rows, nil
}

// purgeBuckets carries and deletes the buckets and spans before slot, series by series so
// that every statement searches the primary key.
func purgeBuckets(ctx context.Context, tx *sql.Tx, slot int64) (int64, error) {
	ids, err := seriesIDs(ctx, tx)
	if err != nil {
		return 0, err
	}
	var rows int64
	for _, id := range ids {
		// A meter without a row would have no lifetime data, so 0 Wh is carried too.
		if _, err := tx.ExecContext(ctx, `INSERT INTO carry(key, wh, before_slot)
			SELECT CAST(?1 AS TEXT), sum(wh)/1000.0, ?2 FROM (
				SELECT wh FROM b15_energy WHERE series_id=?1 AND slot<?2
				UNION ALL SELECT wh FROM unplaced_energy WHERE series_id=?1 AND last<?2)
			HAVING count(*) > 0
			ON CONFLICT(key) DO UPDATE SET wh=wh+excluded.wh,
			before_slot=excluded.before_slot`, id, slot); err != nil {
			return 0, fmt.Errorf("storage: carry %d: %w", id, err)
		}
		for _, q := range []string{
			`DELETE FROM b15_energy WHERE series_id=? AND slot<?`,
			`DELETE FROM b15_gauge WHERE series_id=? AND slot<?`,
			`DELETE FROM unplaced_energy WHERE series_id=? AND last<?`,
		} {
			n, err := deleteRows(ctx, tx, q, id, slot)
			if err != nil {
				return 0, err
			}
			rows += n
		}
	}
	return rows, nil
}

func seriesIDs(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM series ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("storage: series: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("storage: scan series: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, wrapRows(rows.Err())
}

// purgeLogs deletes status changes and audit entries before ms. The newest change of a
// register before ms stays: it is the state at the start of what is kept.
func purgeLogs(ctx context.Context, tx *sql.Tx, ms int64) (int64, error) {
	status, err := deleteRows(ctx, tx, `DELETE FROM status_event WHERE at<?1 AND at<(
		SELECT max(e.at) FROM status_event e WHERE e.device_id=status_event.device_id
		AND e.register=status_event.register AND e.at<?1)`, ms)
	if err != nil {
		return 0, err
	}
	audit, err := deleteRows(ctx, tx, `DELETE FROM audit_log WHERE at<?`, ms)
	return status + audit, err
}

func deleteRows(ctx context.Context, tx *sql.Tx, q string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, fmt.Errorf("storage: purge: %w", err)
	}
	n, _ := res.RowsAffected() //nolint:errcheck // never fails with SQLite
	return n, nil
}

// afterPurge drops the cached periods that start before cut and, when buckets went,
// records the boundary.
func (r *retentionStore) afterPurge(ctx context.Context, tx *sql.Tx, cut time.Time,
	buckets bool,
) error {
	day := cut.In(r.s.loc).Format(time.DateOnly)
	// The period is the last field of a key: a day, a month or a year.
	if _, err := tx.ExecContext(ctx, `DELETE FROM derived_cache WHERE
		(key LIKE '%|day|%' AND substr(key, -10) < ?) OR
		(key LIKE '%|month|%' AND substr(key, -7) <= ?) OR
		(key LIKE '%|year|%' AND substr(key, -4) <= ?)`,
		day, day[:7], day[:4]); err != nil {
		return fmt.Errorf("storage: purge cache: %w", err)
	}
	if !buckets {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		metaPurgedBefore, cut.Unix()/SlotSeconds); err != nil {
		return fmt.Errorf("storage: record purge: %w", err)
	}
	return nil
}
