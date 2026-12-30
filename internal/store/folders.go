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
	Hidden       bool
}

const folderColumns = `id, parent_id, path, name, mtime, missing_since, hidden`

func scanFolder(row interface{ Scan(...any) error }) (Folder, error) {
	var f Folder
	err := row.Scan(&f.ID, &f.ParentID, &f.Path, &f.Name, &f.MTime, &f.MissingSince, &f.Hidden)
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

// ChildFolders lists the folders directly inside parentID, sorted by name,
// including ones that are marked missing.
func (s *Store) ChildFolders(ctx context.Context, parentID int64) ([]Folder, error) {
	return s.queryFolders(ctx, `parent_id = ? ORDER BY name`, parentID)
}

// VisibleChildFolders lists the subfolders the web page shows, sorted by name:
// the ones on disk, and of those only the ones that aren't hidden unless withHidden is true.
func (s *Store) VisibleChildFolders(ctx context.Context, parentID int64, withHidden bool) ([]Folder, error) {
	return s.queryFolders(ctx,
		`parent_id = ? AND missing_since IS NULL AND (hidden = 0 OR ?) ORDER BY name COLLATE NOCASE`,
		parentID, withHidden)
}

// queryFolders runs a SELECT on folders with the given WHERE clause and collects the rows.
func (s *Store) queryFolders(ctx context.Context, where string, args ...any) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+folderColumns+` FROM folders WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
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
