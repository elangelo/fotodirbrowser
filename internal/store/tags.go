package store

import (
	"context"
	"fmt"
)

// SetFavorite marks one media row as a favorite (true) or not (false).
func (t *Tx) SetFavorite(ctx context.Context, mediaID int64, favorite bool) error {
	// your code
	res, err := t.tx.ExecContext(ctx,
		`UPDATE media SET favorite = ? WHERE id = ? AND missing_since IS NULL`, favorite, mediaID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("media %d: %w", mediaID, ErrNotFound)
	}
	return nil
}

// tagID returns the id of the tag with this name, creating the tag if needed.
// Names are compared without case: "Beach" finds the existing "beach".
func (t *Tx) tagID(ctx context.Context, name string) (int64, error) {
	var id int64
	err := t.tx.QueryRowContext(ctx, `
		INSERT INTO tags (name) VALUES (?)
		ON CONFLICT (name) DO UPDATE SET name = name
		RETURNING id`, name).Scan(&id)
	return id, err
}

// AddMediaTag puts one tag on one media row. Adding a tag twice does nothing.
func (t *Tx) AddMediaTag(ctx context.Context, mediaID int64, name string) error {
	tagID, err := t.tagID(ctx, name)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO media_tags (media_id, tag_id) VALUES (?, ?)`, mediaID, tagID)
	return err
}

// RemoveMediaTag takes one tag off one media row.
func (t *Tx) RemoveMediaTag(ctx context.Context, mediaID int64, name string) error {
	_, err := t.tx.ExecContext(ctx, `
		DELETE FROM media_tags
		WHERE media_id = ? AND tag_id = (SELECT id FROM tags WHERE name = ?)`, mediaID, name)
	return err
}

// SetMediaTags replaces all tags of one media row with names.
func (t *Tx) SetMediaTags(ctx context.Context, mediaID int64, names []string) error {
	if _, err := t.tx.ExecContext(ctx, `DELETE FROM media_tags WHERE media_id = ?`, mediaID); err != nil {
		return err
	}
	for _, name := range names {
		if err := t.AddMediaTag(ctx, mediaID, name); err != nil {
			return err
		}
	}
	return nil
}

func (t *Tx) AddFolderTag(ctx context.Context, folderID int64, name string) error {
	tagID, err := t.tagID(ctx, name)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO folder_tags (folder_id, tag_id) VALUES (?, ?)`, folderID, tagID)
	return err
}

func (t *Tx) SetFolderTags(ctx context.Context, folderID int64, names []string) error {
	if _, err := t.tx.ExecContext(ctx, `DELETE FROM folder_tags WHERE folder_id = ?`, folderID); err != nil {
		return err
	}
	for _, name := range names {
		if err := t.AddFolderTag(ctx, folderID, name); err != nil {
			return err
		}
	}
	return nil
}

// tagMap runs a query that returns (id, tag name) rows, and groups the names by id.
func (s *Store) tagMap(ctx context.Context, query string, args ...any) (map[int64][]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := make(map[int64][]string)
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		tags[id] = append(tags[id], name)
	}
	return tags, rows.Err()
}

// MediaTags returns the tags of every media row in a folder, keyed by media id.
func (s *Store) MediaTags(ctx context.Context, folderID int64) (map[int64][]string, error) {
	return s.tagMap(ctx, `
		SELECT mt.media_id, t.name
		FROM media_tags mt
		JOIN tags t ON t.id = mt.tag_id
		JOIN media m ON m.id = mt.media_id
		WHERE m.folder_id = ?
		ORDER BY t.name COLLATE NOCASE`, folderID)
}

// FolderTags returns the tags of a folder and of the folders directly inside it,
// keyed by folder id.
func (s *Store) FolderTags(ctx context.Context, folderID int64) (map[int64][]string, error) {
	return s.tagMap(ctx, `
		SELECT ft.folder_id, t.name
		FROM folder_tags ft
		JOIN tags t ON t.id = ft.tag_id
		JOIN folders f ON f.id = ft.folder_id
		WHERE f.id = ? OR f.parent_id = ?
		ORDER BY t.name COLLATE NOCASE`, folderID, folderID)
}

// TagCount is one tag and how many photos and folders carry it.
type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// AllTags lists every tag that is in use, with its count, sorted by name.
func (s *Store) AllTags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, count FROM (
			SELECT t.name,
				(SELECT count(*) FROM media_tags WHERE tag_id = t.id) +
				(SELECT count(*) FROM folder_tags WHERE tag_id = t.id) AS count
			FROM tags t)
		WHERE count > 0
		ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []TagCount
	for rows.Next() {
		var tc TagCount
		if err := rows.Scan(&tc.Name, &tc.Count); err != nil {
			return nil, err
		}
		list = append(list, tc)
	}
	return list, rows.Err()
}
