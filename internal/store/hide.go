package store

import (
	"context"
	"fmt"
)

// SetMediaHidden hides (true) or shows (false) one media row.
func (t *Tx) SetMediaHidden(ctx context.Context, id int64, hidden bool) error {
	res, err := t.tx.ExecContext(ctx,
		`UPDATE media SET hidden = ? WHERE id = ? AND missing_since IS NULL`, hidden, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("media %d: %w", id, ErrNotFound)
	}
	return nil
}

// LogEvent writes one row to the events table, the audit log.
func (t *Tx) LogEvent(ctx context.Context, at int64, op, path string) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO events (at, op, path) VALUES (?, ?, ?)`, at, op, path)
	return err
}
