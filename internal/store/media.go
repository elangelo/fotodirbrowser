package store

import (
	"context"
	"fmt"
)

// Media is one row of the media table.
type Media struct {
	ID           int64
	FolderID     int64
	Name         string
	Kind         string // "image" or "video"
	Size         int64
	MTime        int64 // file mtime, Unix seconds
	Fingerprint  string
	Width        int
	Height       int
	Orientation  int
	TakenAt      int64   // wall-clock time, Unix seconds
	Duration     float64 // seconds; 0 for images
	Camera       string
	MissingSince *int64 // nil while the file exists on disk
	Hidden       bool
	Favorite     bool

	Path string // not a column: folder path + "/" + name, filled in by queries
}

// mediaPath builds "/2020/a.jpg" from the folder path and the name.
// rtrim keeps the root from producing "//a.jpg".
const mediaPath = `rtrim(f.path, '/') || '/' || m.name`

const mediaColumns = `m.id, m.folder_id, m.name, m.kind, m.size, m.mtime, m.fingerprint, m.width, m.height, m.orientation, m.taken_at, m.duration, m.camera, m.missing_since, m.hidden, m.favorite, ` + mediaPath

func scanMedia(row interface{ Scan(...any) error }) (Media, error) {
	var m Media
	err := row.Scan(&m.ID, &m.FolderID, &m.Name, &m.Kind, &m.Size, &m.MTime, &m.Fingerprint,
		&m.Width, &m.Height, &m.Orientation, &m.TakenAt, &m.Duration, &m.Camera, &m.MissingSince, &m.Hidden, &m.Favorite, &m.Path)
	return m, err
}

// queryMedia runs a SELECT that returns mediaColumns and collects the rows.
func (s *Store) queryMedia(ctx context.Context, where string, args ...any) ([]Media, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+mediaColumns+` FROM media m JOIN folders f ON f.id = m.folder_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// MediaInFolder lists every media row in a folder, including missing ones.
func (s *Store) MediaInFolder(ctx context.Context, folderID int64) ([]Media, error) {
	return s.queryMedia(ctx, `m.folder_id = ? ORDER BY m.name`, folderID)
}

// FindByFingerprint lists media rows with this size and fingerprint.
func (s *Store) FindByFingerprint(ctx context.Context, size int64, fp string) ([]Media, error) {
	return s.queryMedia(ctx, `m.size = ? AND m.fingerprint = ?`, size, fp)
}

// InsertMedia adds a new row and sets m.ID.
func (t *Tx) InsertMedia(ctx context.Context, m *Media) error {
	return t.tx.QueryRowContext(ctx, `
		INSERT INTO media (folder_id, name, kind, size, mtime, fingerprint,
			width, height, orientation, taken_at, duration, camera)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`,
		m.FolderID, m.Name, m.Kind, m.Size, m.MTime, m.Fingerprint,
		m.Width, m.Height, m.Orientation, m.TakenAt, m.Duration, m.Camera).Scan(&m.ID)
}

func (t *Tx) UpdateMedia(ctx context.Context, m *Media) error {
	_, err := t.tx.ExecContext(ctx, `
			UPDATE media SET kind = ?, size = ?, mtime = ?, fingerprint = ?,
				width = ?, height = ?, orientation = ?, taken_at = ?, duration = ?, 
				camera = ?, missing_since = NULL
			WHERE id = ?`,
		m.Kind, m.Size, m.MTime, m.Fingerprint,
		m.Width, m.Height, m.Orientation, m.TakenAt, m.Duration, m.Camera, m.ID)
	return err
}

func (t *Tx) MoveMedia(ctx context.Context, id int64, folderId int64, name string, mtime int64) error {
	_, err := t.tx.ExecContext(ctx, `
			UPDATE media SET folder_id = ?, name = ?, mtime = ?, missing_since = NULL 
			WHERE id = ?`,
		folderId, name, mtime, id)
	return err
}

// SetMissing marks rows of table ("media" or "folders") as gone from disk since `since`.
func (t *Tx) SetMissing(ctx context.Context, table string, ids []int64, since int64) error {
	if table != "media" && table != "folders" {
		return fmt.Errorf("SetMissing: unknown table %q", table)
	}
	for _, id := range ids {
		_, err := t.tx.ExecContext(ctx,
			`UPDATE `+table+` SET missing_since = ? WHERE id = ? AND missing_since IS NULL`, since, id)
		if err != nil {
			return err
		}
	}
	return nil
}

// DeleteMissing removes every media and folder row that is marked missing,
// and logs one "removed" event per media row. It returns how many media rows went.
func (t *Tx) DeleteMissing(ctx context.Context, now int64) (int64, error) {
	_, err := t.tx.ExecContext(ctx, `
		INSERT INTO events (at, op, path)
		SELECT ?, 'removed', `+mediaPath+`
		FROM media m JOIN folders f ON f.id = m.folder_id
		WHERE m.missing_since IS NOT NULL`, now)
	if err != nil {
		return 0, err
	}

	res, err := t.tx.ExecContext(ctx, `DELETE FROM media WHERE missing_since IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	removed, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}

	// SQLite checks foreign keys at the end of the statement, so one DELETE
	// can remove a missing folder together with its missing subfolders.
	_, err = t.tx.ExecContext(ctx, `DELETE FROM folders WHERE missing_since IS NOT NULL`)
	return removed, err
}

// VisibleMedia lists the media the web page shows for a folder: the files on
// disk, and of those only the ones that aren't hidden unless withHidden is true.
// byName sorts by file name; otherwise by capture time, then name.
func (s *Store) VisibleMedia(ctx context.Context, folderID int64, byName, withHidden bool) ([]Media, error) {
	order := `m.taken_at, m.name COLLATE NOCASE`
	if byName {
		order = `m.name COLLATE NOCASE`
	}
	return s.queryMedia(ctx,
		`m.folder_id = ? AND m.missing_since IS NULL AND (m.hidden = 0 OR ?) ORDER BY `+order,
		folderID, withHidden)
}

// MediaByID finds one visible media row by its id.
func (s *Store) MediaByID(ctx context.Context, id int64) (Media, error) {
	list, err := s.queryMedia(ctx, `m.id = ? AND m.missing_since IS NULL`, id)
	if err != nil {
		return Media{}, err
	}
	if len(list) == 0 {
		return Media{}, fmt.Errorf("media %d: %w", id, ErrNotFound)
	}
	return list[0], nil
}
