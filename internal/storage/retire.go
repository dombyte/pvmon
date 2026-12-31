package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// Retire ends the series of meters that left the configuration, and the visible series a
// meter no longer has. Their counters are forgotten: a meter that comes back starts afresh,
// as the time in between is counted by whatever replaced it.
func (c *collectorStore) Retire(ctx context.Context, slot int64, current []SeriesKey) error {
	tables := []string{"series", "counter_state"}
	return c.s.write(ctx, DomainCollector, tables, func(tx *sql.Tx) error {
		gone, err := goneSeries(ctx, tx, current)
		if err != nil {
			return fmt.Errorf("storage: retire: %w", err)
		}
		for _, id := range gone {
			err := execAll(ctx, tx,
				statement{`UPDATE series SET active_to=? WHERE id=?`, []any{slot, id}},
				statement{`DELETE FROM counter_state WHERE series_id=?`, []any{id}})
			if err != nil {
				return fmt.Errorf("storage: retire series %d: %w", id, err)
			}
		}
		return nil
	})
}

// goneSeries lists the active series that current does not have. The hidden inputs of a
// meter that stays are kept: a changed netting setting takes their counters over.
func goneSeries(ctx context.Context, tx *sql.Tx, current []SeriesKey) ([]int64, error) {
	keys, meters := map[SeriesKey]bool{}, map[string]bool{}
	for _, k := range current {
		keys[k], meters[k.Meter] = true, true
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, meter_id, channel, hidden FROM series WHERE active_to IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close() // rows.Err reports the read errors
	return scanGone(rows, func(k SeriesKey, hidden bool) bool {
		return !keys[k] && (!hidden || !meters[k.Meter])
	})
}

func scanGone(rows *sql.Rows, gone func(SeriesKey, bool) bool) ([]int64, error) {
	var out []int64
	for rows.Next() {
		var (
			id     int64
			k      SeriesKey
			hidden bool
		)
		if err := rows.Scan(&id, &k.Meter, &k.Channel, &hidden); err != nil {
			return nil, err
		}
		if gone(k, hidden) {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}
