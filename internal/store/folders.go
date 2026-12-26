package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Folder struct {
	ID           int64
	ParentID     *int64
	Path         string // "/", "/2020", "/2020/2020-01-01"
	Name         string
	MTime        int64  // directory mtime (Unix seconds) at the last reconcile
	MissingSince *int64 // nil while the directory exists on disk
}

const folderColumns = `id, parent_id, path, name, mtime, missing_since`

func scanFolder(row interface{ Scan(...any) error }) (Folder, error) {
	var f Folder
	err := row.Scan(&f.ID, &f.ParentID, &f.Path, &f.Name, &f.MTime, &f.MissingSince)
	return f, err
}

func (s *Store) FolderByPath(ctx context.Context, path string) (Folder, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+folderColumns+` FROM folders WHERE path = ?`, path)
	f, err := scanFolder(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, fmt.Errorf("folder %q: %w", path, ErrNotFound)
	}
	return f, err
}

func (s *Store) ChildFolders(ctx context.Context, parentID int64) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+folderColumns+` FROM folders WHERE parent_id = ? ORDER BY name`, parentID)
	if err != nil {
		return nil, fmt.Errorf("failed to query child folders: %w", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan folder: %w", err)
		}
		folders = append(folders, f)
	}

	return folders, rows.Err()
}

// UpsertFolder inserts the folder, or finds the existing row with the same
// path. Either way f.ID is set afterwards and the folder is no longer missing.
// MTime is only stored for a new row; use SetFolderMTime to change it later.
func (t *Tx) UpsertFolder(ctx context.Context, f *Folder) error {
	return t.tx.QueryRowContext(ctx, `
		INSERT INTO folders (parent_id, path, name, mtime) VALUES (?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET missing_since = NULL
		RETURNING id`,
		f.ParentID, f.Path, f.Name, f.MTime).Scan(&f.ID)
}

// SetFolderMTime records the directory's mtime after a successful reconcile.
func (t *Tx) SetFolderMTime(ctx context.Context, id, mtime int64) error {
	_, err := t.tx.ExecContext(ctx,
		`UPDATE folders SET mtime = ?, missing_since = NULL WHERE id = ?`, mtime, id)
	return err
}
