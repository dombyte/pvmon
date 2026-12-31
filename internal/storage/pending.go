package storage

import (
	"context"
	"database/sql"
	"fmt"
)

// AddPending stores a reading that waits for a confirmed clock.
func (c *collectorStore) AddPending(ctx context.Context, p PendingPoll) error {
	return c.s.write(ctx, DomainCollector, []string{"pending_poll"}, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO pending_poll(device, boot, up, at, source,
			raw) VALUES(?,?,?,?,?,?)`, p.Device, p.Boot, p.Up, p.At, p.Source, p.Raw)
		if err != nil {
			return fmt.Errorf("storage: add pending poll of %s: %w", p.Device, err)
		}
		return nil
	})
}

// Pending returns the waiting readings of a device, oldest first.
func (c *collectorStore) Pending(ctx context.Context, device string) ([]PendingPoll, error) {
	rows, err := c.s.db.QueryContext(ctx, `SELECT id, device, boot, up, at, source, raw
		FROM pending_poll WHERE device=? ORDER BY id`, device)
	if err != nil {
		return nil, fmt.Errorf("storage: pending polls of %s: %w", device, err)
	}
	defer rows.Close() // rows.Err reports the read errors
	var out []PendingPoll
	for rows.Next() {
		var p PendingPoll
		err := rows.Scan(&p.ID, &p.Device, &p.Boot, &p.Up, &p.At, &p.Source, &p.Raw)
		if err != nil {
			return nil, fmt.Errorf("storage: pending polls of %s: %w", device, err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: pending polls of %s: %w", device, err)
	}
	return out, nil
}

// dropReplayed removes the readings that the transaction books.
func dropReplayed(ctx context.Context, tx *sql.Tx, done []Replayed) error {
	for _, r := range done {
		_, err := tx.ExecContext(ctx, `DELETE FROM pending_poll WHERE device=? AND id<=?`,
			r.Device, r.UpTo)
		if err != nil {
			return fmt.Errorf("storage: drop pending polls of %s: %w", r.Device, err)
		}
	}
	return nil
}
