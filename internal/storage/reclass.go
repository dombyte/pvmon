package storage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// Reclassify makes the whole history of a meter count as class (spec 13). The grid is left
// alone: its one history goes over several meters.
func (c *correctionStore) Reclassify(ctx context.Context, meter string, class SeriesClass,
	audit *AuditEntry,
) (out []StoredSeries, err error) {
	if audit == nil {
		tx, err := c.s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, fmt.Errorf("storage: reclassify: %w", err)
		}
		defer func() { _ = tx.Rollback() }() //nolint:errcheck // read only, nothing to keep
		return otherClass(ctx, tx, meter, class)
	}
	tables := []string{"series", "audit_log"}
	err = c.s.write(ctx, DomainCLI, tables, func(tx *sql.Tx) error {
		if out, err = otherClass(ctx, tx, meter, class); err != nil || len(out) == 0 {
			return err
		}
		for _, v := range out {
			if err := setClass(ctx, tx, v.ID, class); err != nil {
				return err
			}
		}
		return insertAudit(ctx, tx, *audit)
	})
	return out, err
}

// otherClass lists the series of meter with another class than class.
func otherClass(ctx context.Context, tx *sql.Tx, meter string, class SeriesClass,
) ([]StoredSeries, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, channel, ifnull(role, ''),
		ifnull(category, ''), ifnull(nested, 0) FROM series
		WHERE meter_id=? AND hidden=0 ORDER BY channel, id`, meter)
	if err != nil {
		return nil, fmt.Errorf("storage: series of %s: %w", meter, err)
	}
	defer rows.Close() // rows.Err reports the read errors
	all, err := scanClasses(rows, meter)
	switch {
	case err != nil:
		return nil, fmt.Errorf("storage: series of %s: %w", meter, err)
	case len(all) == 0:
		return nil, fmt.Errorf("%w: meter %s", ErrNoSeries, meter)
	case class.Role == roleGrid || slices.ContainsFunc(all, isGrid):
		return nil, fmt.Errorf("%w: %s", ErrGridClass, meter)
	}
	return slices.DeleteFunc(all, func(v StoredSeries) bool { return v.Class == class }), nil
}

func isGrid(v StoredSeries) bool { return v.Class.Role == roleGrid }

func scanClasses(rows *sql.Rows, meter string) ([]StoredSeries, error) {
	var out []StoredSeries
	for rows.Next() {
		v := StoredSeries{SeriesKey: SeriesKey{Meter: meter}}
		err := rows.Scan(&v.ID, &v.Channel, &v.Class.Role, &v.Class.Category, &v.Class.Nested)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// roleGrid is profile.RoleGrid; storage does not import the profiles.
const roleGrid = "grid"
