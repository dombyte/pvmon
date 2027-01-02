package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// metaImportSource is the meta key that records an import (spec 7.1, 7.8).
const metaImportSource = "import_source"

// Import returns the write interface of the import CLI job.
func (s *Storage) Import() ImportStore { return &importStore{s: s} }

type importStore struct{ s *Storage }

func (i *importStore) ImportSource(ctx context.Context) (string, error) {
	var v string
	err := i.s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`,
		metaImportSource).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("storage: import source: %w", err)
	}
	return v, nil
}

func (i *importStore) FirstSlot(ctx context.Context) (int64, bool, error) {
	return (&readStore{s: i.s}).FirstSlot(ctx)
}

func (i *importStore) Import(ctx context.Context, b ImportBatch) error {
	tables := []string{
		"meta", "series", "b15_energy", "carry", "status_event", "derived_cache", "audit_log",
	}
	return i.s.write(ctx, DomainCLI, tables, func(tx *sql.Tx) error {
		if err := importable(ctx, tx); err != nil {
			return err
		}
		if err := importAll(ctx, tx, b); err != nil {
			return err
		}
		if err := insertAudit(ctx, tx, b.Audit); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM derived_cache`)
		if err != nil {
			return fmt.Errorf("storage: drop derived cache: %w", err)
		}
		return nil
	})
}

// importable refuses a second import and one after a purge.
func importable(ctx context.Context, tx *sql.Tx) error {
	var purged bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM meta WHERE key=?)`,
		metaPurgedBefore).Scan(&purged); err != nil {
		return fmt.Errorf("storage: purge state: %w", err)
	}
	if purged {
		return ErrPurged
	}
	var done string
	err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`,
		metaImportSource).Scan(&done)
	if err == nil {
		return fmt.Errorf("%w (%s)", ErrAlreadyImported, done)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("storage: import source: %w", err)
	}
	return nil
}

func importAll(ctx context.Context, tx *sql.Tx, b ImportBatch) error {
	for _, s := range b.Series {
		if err := importSeries(ctx, tx, s); err != nil {
			return err
		}
	}
	if err := insertStatus(ctx, tx, b.Status); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?)`,
		metaImportSource, b.Source)
	if err != nil {
		return fmt.Errorf("storage: record import: %w", err)
	}
	return nil
}

// importSeries ensures the series, lowers its active_from to the first imported slot and
// inserts buckets and carry; an occupied slot fails the whole import.
func importSeries(ctx context.Context, tx *sql.Tx, s ImportSeries) error {
	first := s.Before
	if len(s.Buckets) > 0 {
		first = firstBucket(s.Buckets)
	} else if s.Carry == 0 {
		return nil
	}
	id, err := oldestSeries(ctx, tx, first, s.Def)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE series SET active_from = min(active_from, ?)
		WHERE id = ?`, first, id)
	if err != nil {
		return fmt.Errorf("storage: series %d active_from: %w", id, err)
	}
	for _, e := range s.Buckets {
		if err := insertEnergy(ctx, tx, id, e); err != nil {
			return err
		}
	}
	return insertCarry(ctx, tx, id, s.Carry, first)
}

func firstBucket(bs []EnergyBucket) int64 {
	first := bs[0].Slot
	for _, e := range bs {
		first = min(first, e.Slot)
	}
	return first
}

// insertCarry stores the energy before slot first (spec 7.4); 0 stores nothing.
func insertCarry(ctx context.Context, tx *sql.Tx, id int64, wh float64, first int64) error {
	if wh == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO carry(key, wh, before_slot) VALUES(?, ?, ?)`,
		strconv.FormatInt(id, 10), wh, first)
	if err != nil {
		return fmt.Errorf("storage: carry %d: %w", id, err)
	}
	return nil
}

func insertEnergy(ctx context.Context, tx *sql.Tx, id int64, e EnergyBucket) error {
	wh, err := toFixed(e.Wh)
	if err != nil {
		return fmt.Errorf("storage: import %d/%d: %w", id, e.Slot, err)
	}
	counter, err := toFixedPtr(e.Counter)
	if err != nil {
		return fmt.Errorf("storage: import counter %d/%d: %w", id, e.Slot, err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO b15_energy(series_id, slot, wh, counter, flags)
		VALUES(?,?,?,?,?)`, id, e.Slot, wh, counter, e.Flags)
	if err != nil {
		return fmt.Errorf("storage: import bucket %d/%d: %w", id, e.Slot, err)
	}
	return nil
}

func insertStatus(ctx context.Context, tx *sql.Tx, events []StatusEvent) error {
	for _, e := range events {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO status_event(device_id,
			register, at, code) VALUES(?,?,?,?)`, e.Device, e.Register, e.At, e.Code)
		if err != nil {
			return fmt.Errorf("storage: import status %s/%s: %w", e.Device, e.Register, err)
		}
	}
	return nil
}

// oldestSeries is where imported history goes: the first series of the channel, which is
// older than every change of the meter.
func oldestSeries(ctx context.Context, tx *sql.Tx, slot int64, d SeriesDef) (int64, error) {
	if err := checkReplaced(ctx, tx, d); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM series WHERE meter_id=? AND channel=?
		ORDER BY active_from LIMIT 1`, d.Meter, d.Channel).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ensureOne(ctx, tx, slot, d)
	}
	if err != nil {
		return 0, fmt.Errorf("storage: find series %s/%s: %w", d.Meter, d.Channel, err)
	}
	if d.Class.Role == "" {
		return id, nil
	}
	return id, fillClass(ctx, tx, id, d.Class)
}

// checkReplaced refuses an import when another meter of the role has left data: history
// before that one would make the meter of d look empty while the other one ran.
func checkReplaced(ctx context.Context, tx *sql.Tx, d SeriesDef) error {
	if d.Class.Role == "" || d.Class.Nested {
		return nil
	}
	var gone bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM series s WHERE role=?
		AND channel=? AND meter_id<>? AND active_to IS NOT NULL AND ifnull(nested, 0)=0
		AND EXISTS(SELECT 1 FROM b15_energy WHERE series_id=s.id))`,
		d.Class.Role, d.Channel, d.Meter).Scan(&gone)
	if err != nil {
		return fmt.Errorf("storage: replaced meters: %w", err)
	}
	if gone {
		return fmt.Errorf("%w: %s/%s", ErrMeterChanged, d.Meter, d.Channel)
	}
	return nil
}

func fillClass(ctx context.Context, tx *sql.Tx, id int64, c SeriesClass) error {
	_, err := tx.ExecContext(ctx, `UPDATE series SET role=?, category=?, nested=?
		WHERE id=? AND role IS NULL`, c.Role, c.Category, boolInt(c.Nested), id)
	if err != nil {
		return fmt.Errorf("storage: class of series %d: %w", id, err)
	}
	return nil
}
