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

// HideEmptyFolders hides folderID if nothing visible is left in it, then does
// the same for its parent, and so on upwards. The root folder is never hidden.
func (t *Tx) HideEmptyFolders(ctx context.Context, folderID int64) error {
	for {
		var parentID *int64
		var visible int
		err := t.tx.QueryRowContext(ctx, `
			SELECT parent_id,
				(SELECT count(*) FROM media WHERE folder_id = f.id AND hidden = 0 AND missing_since IS NULL) +
				(SELECT count(*) FROM folders WHERE parent_id = f.id AND hidden = 0 AND missing_since IS NULL)
			FROM folders f WHERE id = ?`, folderID).Scan(&parentID, &visible)
		if err != nil {
			return err
		}
		if parentID == nil || visible > 0 {
			return nil // reached the root, or this folder still shows something
		}
		if _, err := t.tx.ExecContext(ctx, `UPDATE folders SET hidden = 1 WHERE id = ?`, folderID); err != nil {
			return err
		}
		folderID = *parentID
	}
}

// UnhideFolders shows folderID and every folder above it again.
func (t *Tx) UnhideFolders(ctx context.Context, folderID int64) error {
	for {
		var parentID *int64
		err := t.tx.QueryRowContext(ctx, `
		   UPDATE folders set hidden = 0 WHERE id = ? RETURNING parent_id
		   `, folderID).Scan(&parentID)
		if err != nil {
			return err
		}
		if parentID == nil {
			return nil
		}
		folderID = *parentID
	}
}

// HideMedia is the web page's "delete": it hides one photo or video, hides
// folders that end up empty, and logs it. The file on disk is not touched.
func (s *Store) HideMedia(ctx context.Context, id, now int64) error {
	m, err := s.MediaByID(ctx, id)
	if err != nil {
		return err
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		if err := tx.SetMediaHidden(ctx, id, true); err != nil {
			return err
		}
		if err := tx.LogEvent(ctx, now, "hidden", m.Path); err != nil {
			return err
		}
		return tx.HideEmptyFolders(ctx, m.FolderID)
	})
}

func (s *Store) RestoreMedia(ctx context.Context, id, now int64) error {
	m, err := s.MediaByID(ctx, id)
	if err != nil {
		return err
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		if err := tx.SetMediaHidden(ctx, id, false); err != nil {
			return err
		}
		if err := tx.LogEvent(ctx, now, "restored", m.Path); err != nil {
			return err
		}
		return tx.UnhideFolders(ctx, m.FolderID)
	})
}
