# Phase 4 tutorial: tags and favorites

A companion to [plan.md](plan.md), Phase 4; the API is in plan §3.4. It assumes you've finished [Phase 3](tutorial-phase-3.md).

**By the end:**
- **Hearts.** Click the heart on a tile or in the lightbox, or press **f** in the lightbox, to mark a favorite. A **Favorites only** checkbox shows just those.
- **Tags on photos.** The lightbox and the side panel show a photo's tags as chips. Click × to remove one; type in the box (with suggestions of every tag you've used) and press Enter to add one.
- **Tags on folders.** A tag bar above the gallery shows the tags of the folder you're in, and the folder tiles show them too, as the old PHP version did.
- **Tagging many photos at once.** Ctrl-click (Cmd-click on a Mac) or Shift-click to select photos, then **Add tag** or **Remove tag** in the bar at the bottom.
- **The old tag files are imported.** The PHP version kept folder tags in a `tags` file (`beach;family`), the first Go version in `.tags` (one per line). The scanner reads both, once, the first time it indexes a folder.
- **Nothing gets lost.** Tags and hearts belong to the database row, and since Phase 1 the scanner keeps the row through rescans, renames and moves. A test proves it.

Every round ends with a ✅ check. Commit after each one, so you can always go back to something that worked.

**Go ideas you'll meet:**
- get-or-create in one statement: `INSERT … ON CONFLICT … DO UPDATE … RETURNING`;
- `COLLATE NOCASE`, `INSERT OR IGNORE`, a subquery inside a `DELETE`;
- a map of slices, `map[int64][]string`, and why `append` works on a missing key;
- `strings.FieldsFunc` with a function literal, `slices.ContainsFunc`, `strings.EqualFold`;
- reading a JSON request body: `json.Decoder`, `http.MaxBytesReader`, and why `Decode` needs a pointer;
- an anonymous struct for a one-off request body;
- `go vet`'s "unkeyed fields" warning;
- reopening the database inside a test, to prove data survives a restart.

On the JavaScript side: a small module of your own, `textContent` instead of `innerHTML`, `<datalist>` suggestions, a `Set`, the optional call `?.()`, `event.ctrlKey`/`shiftKey`, `stopPropagation`, and why CSS can make the `hidden` attribute stop working.

**No migration.** The `tags`, `media_tags` and `folder_tags` tables and the `favorite` column have been in `001_init.sql` since Phase 1.

**New files:** `internal/store/tags.go`, `internal/scan/tagfiles.go`, `internal/api/tags.go`, `web/js/tags.js`, and a `tags_test.go` next to each Go file.

## Step 4.1: Favorites in the store

A favorite is one more flag on a media row, just like `hidden` in Phase 3. This step is the same pattern again, as a warm-up.

### Round 1: read `favorite` into `Media`

**Do:** in `internal/store/media.go`:
1. Add a field to `Media`, after `Hidden`:
   ```go
   	Favorite     bool   // marked with the heart
   ```
2. Add `m.favorite` to `mediaColumns`, just before `mediaPath` (it stays one long line), and `&m.Favorite` to `scanMedia`, just before `&m.Path`:
   ```go
   const mediaColumns = `m.id, m.folder_id, m.name, m.kind, m.size, m.mtime, m.fingerprint, m.width, m.height, m.orientation, m.taken_at, m.duration, m.camera, m.missing_since, m.hidden, m.favorite, ` + mediaPath

   func scanMedia(row interface{ Scan(...any) error }) (Media, error) {
   	var m Media
   	err := row.Scan(&m.ID, &m.FolderID, &m.Name, &m.Kind, &m.Size, &m.MTime, &m.Fingerprint,
   		&m.Width, &m.Height, &m.Orientation, &m.TakenAt, &m.Duration, &m.Camera, &m.MissingSince, &m.Hidden, &m.Favorite, &m.Path)
   	return m, err
   }
   ```

✅ `go build ./...` works and `go test ./internal/store` passes.

<details><summary>Errors you might hit</summary>

- **`sql: expected 17 destination arguments in Scan, not 16`**
  `m.favorite` is in `mediaColumns`, but `&m.Favorite` isn't in `scanMedia` (or the other way round). The two lists must match, in number and in order.
</details>

### Round 2: `SetFavorite`

**Do:** create `internal/store/tags.go`, the file that will hold everything about tags and favorites, with a `SetFavorite` method:

```go
package store

import (
	"context"
	"fmt"
)

// SetFavorite marks one media row as a favorite (true) or not (false).
func (t *Tx) SetFavorite(ctx context.Context, mediaID int64, favorite bool) error {
	// your code
}
```

It works exactly like `SetMediaHidden` in `hide.go`: an `UPDATE` with a `bool` parameter, and `ErrNotFound` when no row changed. Write it yourself.

<details><summary>Spoiler: SetFavorite</summary>

```go
// SetFavorite marks one media row as a favorite (true) or not (false).
func (t *Tx) SetFavorite(ctx context.Context, mediaID int64, favorite bool) error {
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
```
</details>

✅ `go build ./...` works.

### Round 3: test it

**Do:** create `internal/store/tags_test.go`. The small helper `inTx` saves a few lines in every test that writes something:

```go
package store

import (
	"errors"
	"testing"
)

// inTx runs fn in a transaction and fails the test on an error.
func inTx(t *testing.T, st *Store, fn func(*Tx) error) {
	t.Helper()
	if err := st.WithTx(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func TestFavorite(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetFavorite(ctx, x, true) })
	m, err := st.MediaByID(ctx, x)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Favorite {
		t.Error("Favorite = false after SetFavorite(true)")
	}

	err = st.WithTx(ctx, func(tx *Tx) error { return tx.SetFavorite(ctx, 999, true) })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}
```

`addMedia` comes from Phase 3's `hide_test.go`: functions in a `_test.go` file are shared by every test in the package.

✅ `go test ./internal/store -run TestFavorite -v` passes.

## Step 4.2: Tags in the store

Three tables hold tags (they're in `001_init.sql`):

| Table | Holds |
|---|---|
| `tags` | one row per tag name: `id`, `name` |
| `media_tags` | which photo has which tag: `media_id`, `tag_id` |
| `folder_tags` | which folder has which tag: `folder_id`, `tag_id` |

A photo with the tags "beach" and "kona" has two rows in `media_tags`, pointing at two rows in `tags`. This is the classic many-to-many shape: one tag on many photos, many tags on one photo.

### Round 1: get or create a tag

Before you can put "beach" on a photo, you need the `id` of the "beach" row in `tags`, and the row may not exist yet.

**Concepts:**
- **`name TEXT NOT NULL UNIQUE COLLATE NOCASE`** (in `001_init.sql`) makes the name unique *ignoring case*: "Beach" and "beach" are the same tag, and a second one can't be inserted.
- **`INSERT … ON CONFLICT (name) DO UPDATE SET name = name RETURNING id`** is get-or-create in one statement:
  - if the name is new, the row is inserted and `RETURNING id` gives its id;
  - if it already exists, the insert turns into an `UPDATE` that changes nothing (`name = name`), and `RETURNING id` gives the id of the *existing* row.

  It must be `DO UPDATE`, not `DO NOTHING`: with `DO NOTHING` no row is touched, so `RETURNING` returns nothing and `Scan` fails with `sql: no rows in result set`.
- **Unexported method.** `tagID` starts with a lowercase letter: only code in package `store` can call it. The public methods below use it.

**Do:** add to `tags.go`:

```go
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
```

✅ `go build ./...` works.

### Round 2: tags on a photo

**Concepts:**
- **`INSERT OR IGNORE`** inserts the row, or silently does nothing if it breaks a `UNIQUE` or `PRIMARY KEY` rule. `media_tags` has `PRIMARY KEY (media_id, tag_id)`, so adding a tag a photo already has is simply ignored.
- **A subquery inside `DELETE`.** `tag_id = (SELECT id FROM tags WHERE name = ?)` finds the tag's id by name, inside the same statement. The comparison uses the column's `NOCASE` collation, so removing "BEACH" removes "beach".
- **Replace = delete all, then add.** `SetMediaTags` throws away the photo's tags and adds the new list. Inside one transaction, nobody ever sees the moment in between.

**Do:** add to `tags.go`:

```go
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
```

✅ `go build ./...` works.

### Round 3: tags on a folder

**Do:** write `AddFolderTag` and `SetFolderTags` yourself. They're `AddMediaTag` and `SetMediaTags` with `folder_tags` and `folder_id` instead of `media_tags` and `media_id`. (Folders don't need a "remove one tag" method: the web page always sends a folder's complete list.)

<details><summary>Spoiler: AddFolderTag and SetFolderTags</summary>

```go
// AddFolderTag puts one tag on one folder. Adding a tag twice does nothing.
func (t *Tx) AddFolderTag(ctx context.Context, folderID int64, name string) error {
	tagID, err := t.tagID(ctx, name)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO folder_tags (folder_id, tag_id) VALUES (?, ?)`, folderID, tagID)
	return err
}

// SetFolderTags replaces all tags of one folder with names.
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
```
</details>

✅ `go build ./...` works.

### Round 4: reading the tags of a whole folder

`/api/dir` shows a folder with, say, 200 photos. Asking the database for each photo's tags separately would be 200 queries. Instead, one query fetches the tags of *every* photo in the folder, and Go groups them by photo.

**Concepts:**
- **A map of slices: `map[int64][]string`.** The key is a media id, the value is that photo's list of tags. It's like `Dictionary<long, List<string>>`.
- **`tags[id] = append(tags[id], name)` works even for a new key.** Reading a missing key gives the zero value, here a `nil` slice, and `append` on a `nil` slice creates a new one. No "if the key isn't there yet" check is needed, unlike in C#.
- **One helper, two queries.** `tagMap` runs any query that returns `(id, name)` rows. `MediaTags` and `FolderTags` only differ in their SQL.
- **`WHERE f.id = ? OR f.parent_id = ?`** gets the folder itself *and* its subfolders in one query: the page needs both, for the tag bar and for the tiles.

**Do:** add to `tags.go`:

```go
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
```

✅ `go build ./...` works.

### Round 5: every tag, with how often it's used

The suggestions under every tag input come from this list.

**Concepts:**
- **A subquery in `FROM`.** The inner `SELECT` computes a `count` per tag; the outer one can then filter on it with `WHERE count > 0`. A tag you removed from its last photo stays in the `tags` table, but no longer shows up here.
- **JSON tags on a store type.** `TagCount` gets `json:"…"` tags, so the API can send it as it is, without a separate JSON type.

**Do:** add to `tags.go`:

```go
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
```

✅ `go build ./...` works.

### Round 6: test it, including a restart

**Do:** in `tags_test.go`, add `"slices"` and `"path/filepath"` to the imports, and these tests.

The first one checks adding, case-insensitive repeats and removing:

```go
func TestMediaTags(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach", "Family"}) })
	// "Beach" is the same tag as "beach": nothing changes.
	inTx(t, st, func(tx *Tx) error { return tx.AddMediaTag(ctx, x, "Beach") })

	tags, err := st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"beach", "Family"}; !slices.Equal(tags[x], want) {
		t.Errorf("tags = %v, want %v", tags[x], want)
	}

	inTx(t, st, func(tx *Tx) error { return tx.RemoveMediaTag(ctx, x, "BEACH") })
	tags, err = st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Family"}; !slices.Equal(tags[x], want) {
		t.Errorf("after remove: tags = %v, want %v", tags[x], want)
	}
}
```

The next one proves the point of the whole phase: tags are in the database file, so they survive the server stopping and starting. The test opens a store, writes a tag, closes it, and opens the *same file* again:

```go
func TestTagsSurviveRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach"}) })
	st.Close() // the server stops

	st, err = Open(ctx, path) // and starts again
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tags, err := st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"beach"}; !slices.Equal(tags[x], want) {
		t.Errorf("after restart: tags = %v, want %v", tags[x], want)
	}
}
```

Now write `TestFolderTagsAndAllTags` yourself:
- create `/2020` and `/2020/a` with `addFolder`, and a photo in `/2020/a`;
- give the folders and the photo some tags; also give the photo a tag and then replace it, so one tag ends up unused;
- check `FolderTags(year)` returns the tags of both `/2020` and `/2020/a`;
- check `AllTags` gives the right counts and leaves out the unused tag.

<details><summary>Spoiler: TestFolderTagsAndAllTags</summary>

```go
func TestFolderTagsAndAllTags(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	year := addFolder(t, st, root.ID, "/2020", "2020")
	day := addFolder(t, st, year, "/2020/a", "a")
	x := addMedia(t, st, day, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetFolderTags(ctx, year, []string{"holiday"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetFolderTags(ctx, day, []string{"kona", "holiday"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach", "unused"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach"}) })

	// FolderTags(year) has the year itself and its child "a".
	tags, err := st.FolderTags(ctx, year)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"holiday"}; !slices.Equal(tags[year], want) {
		t.Errorf("year tags = %v, want %v", tags[year], want)
	}
	if want := []string{"holiday", "kona"}; !slices.Equal(tags[day], want) {
		t.Errorf("day tags = %v, want %v", tags[day], want)
	}

	all, err := st.AllTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []TagCount{{"beach", 1}, {"holiday", 2}, {"kona", 1}} // "unused" is no longer on anything
	if !slices.Equal(all, want) {
		t.Errorf("AllTags = %v, want %v", all, want)
	}
}
```
`TagCount{"beach", 1}` fills the fields in order. That's fine inside package `store`; step 4.5 shows why `go vet` objects to it in another package.
</details>

✅ `go test ./internal/store -v` passes, including `TestMediaTags`, `TestFolderTagsAndAllTags` and `TestTagsSurviveRestart`.

<details><summary>Errors you might hit</summary>

- **`tags_test.go:…: sql: no rows in result set`** in `TestMediaTags`
  `tagID` uses `ON CONFLICT (name) DO NOTHING`. When the tag already exists, no row is inserted *or* updated, so `RETURNING id` returns no row. Use `DO UPDATE SET name = name`.
- **`AllTags` lists the unused tag with count 0.**
  The `WHERE count > 0` filter is missing.
</details>

## Step 4.3: The old tag files

Folders that were tagged in the PHP version have a file called `tags` with `beach;family` in it. The first Go version wrote `.tags`, one tag per line. The scanner imports both, but only **once**: the first time it indexes a folder. After that the database is the boss. If you remove a tag in the web page, a later scan must not bring it back from the file.

### Round 1: parse a tag file

**Concepts:**
- **`strings.FieldsFunc(text, f)`** cuts `text` wherever `f` returns `true` for a character, and drops the empty pieces. With `f` true for `;`, `\n` and `\r`, it reads both formats, including Windows line ends.
- **A function literal as an argument.** `func(r rune) bool { return r == ';' || … }` is a function written inline, like a C# lambda `r => r == ';' || …`.
- **`rune`** is Go's type for one character (a Unicode code point), like C#'s `char`, but for all of Unicode.
- **Pure function, table test.** No disk, no database: easy to test with a table, like `breadcrumbs` in Phase 0.

**Do:** create `internal/scan/tagfiles.go`:

```go
package scan

import (
	"strings"
)

// parseTagFile reads the tag files of the old versions: "tags" held
// "beach;family" (PHP), ".tags" held one tag per line. Both work here.
func parseTagFile(text string) []string {
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return r == ';' || r == '\n' || r == '\r'
	})
	var tags []string
	for _, part := range parts {
		if tag := strings.TrimSpace(part); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}
```

and `internal/scan/tags_test.go`:

```go
package scan

import (
	"slices"
	"testing"
)

func TestParseTagFile(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"semicolons (PHP)", "beach;family", []string{"beach", "family"}},
		{"one per line", "kona\n holiday \n", []string{"kona", "holiday"}},
		{"windows line ends", "a\r\nb\r\n", []string{"a", "b"}},
		{"empty parts", ";;beach;; ;", []string{"beach"}},
		{"empty file", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseTagFile(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("parseTagFile(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
```

`nil` as the `want` for the empty file: `parseTagFile` returns a `nil` slice when it finds nothing, and `slices.Equal` treats `nil` and an empty slice as equal anyway.

✅ `go test ./internal/scan -run TestParseTagFile -v` shows five passing sub-tests.

### Round 2: read the files of one folder

**Concepts:**
- **`s.root.ReadFile(name)`** reads a whole file through the `os.Root` from Phase 1, so it can't escape the media folder.
- **A missing file is normal.** Most folders have no tag file. An error just means "nothing to import here", so the loop `continue`s.
- **`append(tags, more...)`** appends every element of the slice `more`. Without the `...`, Go would try to append the slice itself as one element and refuse to compile.

**Do:** in `tagfiles.go`, add `"path"` to the imports, and:

```go
// legacyTags reads the "tags" and ".tags" files in folder p, if there are any.
func (s *Scanner) legacyTags(p string) []string {
	var tags []string
	for _, name := range []string{"tags", ".tags"} {
		data, err := s.root.ReadFile(rel(path.Join(p, name)))
		if err != nil {
			continue // no such file: nothing to import
		}
		tags = append(tags, parseTagFile(string(data))...)
	}
	return tags
}
```

✅ `go build ./...` works.

### Round 3: import them, once

**How does the scanner know it's the first time?** A folder row is created by its *parent's* reconcile, with `mtime` 0 (`UpsertFolder` doesn't set it). Only at the very end of its *own* first reconcile does `SetFolderMTime` store the real directory time. So in `reconcile`, `folder.MTime == 0` means: this folder has never been reconciled.

**Do:** in `internal/scan/scanner.go`, in `reconcile`:
1. Right after `s.probeAll(ctx, jobs)`, read the files. That's slow work (disk), so it happens before the transaction:
   ```go
   	// The first time we see this folder, import the tag files of the old versions.
   	var oldTags []string
   	if folder.MTime == 0 {
   		oldTags = s.legacyTags(p)
   	}
   ```
2. At the top of the `WithTx` function, before the loop over `jobs`, store them:
   ```go
   		for _, tag := range oldTags {
   			if err := tx.AddFolderTag(ctx, folder.ID, tag); err != nil {
   				return err
   			}
   		}
   ```
   `AddFolderTag` ignores tags the folder already has, so even a repeat would be harmless.

Then add the test to `internal/scan/tags_test.go` (add `"github.com/elangelo/fotodirbrowser/internal/store"` to the imports). It writes a `tags` and a `.tags` file, scans, removes a tag "in the web page", changes the folder on disk so it's reconciled again, and checks the tag stays gone:

```go
// folderTags returns the tags of folder p.
func (ts *testScanner) folderTags(t *testing.T, p string) []string {
	t.Helper()
	f, err := ts.st.FolderByPath(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := ts.st.FolderTags(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tags[f.ID]
}

func TestLegacyTagFilesAreImportedOnce(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/tags", "family;beach")
	ts.writeFile(t, "2020/a/.tags", "kona\nholiday\n")
	ts.writeFile(t, "2020/a/x.jpg", "photo x")
	ts.scan(t)

	if got, want := ts.folderTags(t, "/2020"), []string{"beach", "family"}; !slices.Equal(got, want) {
		t.Errorf("/2020 tags = %v, want %v", got, want)
	}
	if got, want := ts.folderTags(t, "/2020/a"), []string{"holiday", "kona"}; !slices.Equal(got, want) {
		t.Errorf("/2020/a tags = %v, want %v", got, want)
	}

	// You remove "family" in the web page. A later scan must not bring it back.
	f, err := ts.st.FolderByPath(t.Context(), "/2020")
	if err != nil {
		t.Fatal(err)
	}
	err = ts.st.WithTx(t.Context(), func(tx *store.Tx) error {
		return tx.SetFolderTags(t.Context(), f.ID, []string{"beach"})
	})
	if err != nil {
		t.Fatal(err)
	}
	ts.writeFile(t, "2020/new.jpg", "a new photo") // the folder changes on disk
	ts.scan(t)

	if got, want := ts.folderTags(t, "/2020"), []string{"beach"}; !slices.Equal(got, want) {
		t.Errorf("after rescan: /2020 tags = %v, want %v", got, want)
	}
}
```

✅ `go test ./internal/scan -run TestLegacy -v` passes.

**Break it on purpose:** change `if folder.MTime == 0 {` to `if true {` and run the test again. It fails: the second scan re-imports "family" from the file. Change it back.

**On your own library:** your `data/fotodirbrowser.db` has already reconciled every folder, so the import won't run there. Delete `data/fotodirbrowser.db` once (it only holds what the scanner can rebuild, plus the hidden flags from your Phase 3 testing), start the server, and the folders with an old `tags` file get their tags.

## Step 4.4: Tags and hearts in `/api/dir`

### Round 1: two new fields

**Do:** in `internal/api/dir.go`:
1. Add two fields at the end of `mediaJSON`. After saving, the struct looks like this:
   ```go
   type mediaJSON struct {
   	ID       int64    `json:"id"`
   	Type     string   `json:"type"` // "image" or "video"
   	Name     string   `json:"name"`
   	Path     string   `json:"path"`
   	Width    int      `json:"width"`
   	Height   int      `json:"height"`
   	TakenAt  int64    `json:"takenAt"` // wall-clock Unix seconds
   	Size     int64    `json:"size"`
   	Duration float64  `json:"duration,omitempty"` // left out for images
   	Thumb    string   `json:"thumb"`
   	Preview  string   `json:"preview,omitempty"` // images only
   	Hidden   bool     `json:"hidden,omitempty"`  // only ever true with ?hidden=1
   	Favorite bool     `json:"favorite"`
   	Tags     []string `json:"tags"`
   }
   ```
   `gofmt` moved the backtick tags of *every* field one column to the right, because `[]string` is longer than any type before it. That's normal: `gofmt` aligns a whole block at once, so one new field can change every line of a struct. The diff looks big; the change isn't.
2. In `toMediaJSON`, after `Hidden:   m.Hidden,`:
   ```go
   		Favorite: m.Favorite,
   ```

`Favorite` has no `omitempty`: the page needs to see `false` too, to draw an empty heart.

✅ `go build ./...` works.

### Round 2: fill them in

**Concepts:**
- **Two queries, then lookups.** `dir` calls `FolderTags` and `MediaTags` once each, and then looks each folder and photo up in the maps: `folderTags[c.ID]`.
- **A missing key gives `nil`,** which `encoding/json` writes as `null`. The page expects `[]`. A tiny helper, `orEmpty`, turns `nil` into an empty slice.
- **Filtering in Go.** "Favorites only" just skips the photos without a heart in the loop. That's simpler than yet another parameter on `VisibleMedia`, and a folder never holds so many photos that it matters.

**Do:** in `dir.go`:
1. Before `dir`, add the helper, and update the comment above `dir`:
   ```go
   // orEmpty returns list, or an empty list instead of nil, so JSON gets [] and not null.
   func orEmpty(list []string) []string {
   	if list == nil {
   		return []string{}
   	}
   	return list
   }

   // dir handles GET /api/dir?path=/2020/2020-01-01&sort=taken|name&hidden=1&favorites=1
   ```
2. After the `withHidden` line, read the new parameter:
   ```go
   	withHidden := r.URL.Query().Get("hidden") == "1"       // "show hidden" is switched on
   	onlyFavorites := r.URL.Query().Get("favorites") == "1" // "favorites only" is switched on
   ```
   (`gofmt` aligns the two comments.)
3. Right before `resp := dirResponse{`, load the tags:
   ```go
   	folderTags, err := a.store.FolderTags(r.Context(), folder.ID)
   	if err != nil {
   		return err
   	}
   	mediaTags, err := a.store.MediaTags(r.Context(), folder.ID)
   	if err != nil {
   		return err
   	}
   ```
4. In `resp`, replace `Tags: []string{},` with:
   ```go
   		Tags:        orEmpty(folderTags[folder.ID]),
   ```
5. In the loop over `children`, the folder tiles get their tags:
   ```go
   		resp.Folders = append(resp.Folders,
   			folderJSON{Type: "folder", Name: c.Name, Path: c.Path, Tags: orEmpty(folderTags[c.ID]), Hidden: c.Hidden})
   ```
6. Replace the loop over `list` (the media) with:
   ```go
   	for _, m := range list {
   		if onlyFavorites && !m.Favorite {
   			continue
   		}
   		j := toMediaJSON(m)
   		j.Tags = orEmpty(mediaTags[m.ID])
   		resp.Media = append(resp.Media, j)
   	}
   ```

✅ `go test ./internal/api` still passes. And by hand:
```bash
printf 'family;beach' > docs/example/2020/tags   # an "old" tag file
rm data/fotodirbrowser.db                         # so the scanner imports it
MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser serve
curl -s 'localhost:3000/api/dir?path=/' | jq '.folders[] | {name, tags}'
```
shows `"tags": ["beach", "family"]` for `2020`, and `[]` for the others. Every media item in `/api/dir?path=/2020/2020-01-01` now has `"favorite": false` and `"tags": []`. (Keep the `tags` file if you like: it's a nice example. Or delete it.)

## Step 4.5: Changing tags and hearts over HTTP

Five new endpoints (plan §3.4):

| Request | Body | Answer |
|---|---|---|
| `GET /api/tags` | | `[{"name": "beach", "count": 2}, …]` |
| `PUT /api/media/{id}/tags` | `["beach", "family"]` | the tags as stored |
| `PUT /api/folder/tags?path=/2020` | `["holiday"]` | the tags as stored |
| `POST /api/tags/apply` | `{"ids": [1, 2], "add": ["kona"], "remove": ["beach"]}` | `204 No Content` |
| `PUT /api/media/{id}/favorite` | `{"favorite": true}` | `204 No Content` |

`PUT` replaces something as a whole: you send the complete list of tags. `POST` to `/apply` is an *action* on many photos.

### Round 1: read a request body, and clean the tags

**Concepts:**
- **`json.NewDecoder(r.Body).Decode(&v)`** reads JSON from the request into `v`. Like `ReadFromJsonAsync<T>()` in ASP.NET, except that you give it the variable to fill.
- **`Decode` needs a pointer: `&names`, not `names`.** It has to change *your* variable. Pass `names` itself and you get `json: Unmarshal(non-pointer []string)`.
- **`http.MaxBytesReader`** limits how much of the body is read: 1 MB here. Without it, one huge request could fill the server's memory. Bodies from the network are a *trust boundary*: never read them without a limit.
- **Clean what users type.** `cleanTags` trims spaces, drops empty tags, drops repeats (`strings.EqualFold` compares ignoring case), and refuses tags over 50 characters. `slices.ContainsFunc(out, f)` asks "does any element of `out` make `f` return true?".

**Do:** create `internal/api/tags.go`:

```go
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// readJSON decodes the request body into v. Bodies over 1 MB are refused.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return badRequest("invalid JSON: " + err.Error())
	}
	return nil
}

// cleanTags trims every tag, drops empty ones and repeats (ignoring case),
// and refuses tags longer than 50 characters.
func cleanTags(in []string) ([]string, error) {
	out := []string{}
	for _, tag := range in {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 50 {
			return nil, badRequest(fmt.Sprintf("tag %q is longer than 50 characters", tag))
		}
		if slices.ContainsFunc(out, func(t string) bool { return strings.EqualFold(t, tag) }) {
			continue // "Beach" after "beach"
		}
		out = append(out, tag)
	}
	return out, nil
}
```

and `internal/api/tags_test.go`:

```go
package api

import (
	"slices"
	"strings"
	"testing"
)

func TestCleanTags(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    []string
		wantErr bool
	}{
		{"trims", []string{" beach ", "family"}, []string{"beach", "family"}, false},
		{"drops empty", []string{"", "  ", "kona"}, []string{"kona"}, false},
		{"drops repeats, ignoring case", []string{"beach", "Beach", "BEACH"}, []string{"beach"}, false},
		{"nothing", nil, []string{}, false},
		{"too long", []string{strings.Repeat("x", 51)}, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cleanTags(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("cleanTags(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
```

✅ `go test ./internal/api -run TestCleanTags -v` passes.

### Round 2: list the tags, and set a photo's tags

**Concepts:**
- **Check before you write.** `setMediaTags` first asks `MediaByID`: an unknown id gives `ErrNotFound`, which your Phase 2 adapter turns into a 404. Without that check, inserting into `media_tags` would break the foreign key, and the user would get a 500.
- **Answer with what was stored.** The page sends `[" beach", "Beach"]` and gets `["beach"]` back, so it can show exactly what the server kept.

**Do:** in `tags.go`, add `"github.com/elangelo/fotodirbrowser/internal/store"` to the imports, and:

```go
// allTags handles GET /api/tags: every tag in use, with how often it's used.
func (a *API) allTags(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.AllTags(r.Context())
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.TagCount{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// setMediaTags handles PUT /api/media/{id}/tags with a body like ["beach", "family"].
// It replaces all tags of the photo and answers with the tags as stored.
func (a *API) setMediaTags(w http.ResponseWriter, r *http.Request) error {
	id, err := idFromRequest(r)
	if err != nil {
		return err
	}
	var names []string
	if err := readJSON(w, r, &names); err != nil {
		return err
	}
	tags, err := cleanTags(names)
	if err != nil {
		return err
	}
	if _, err := a.store.MediaByID(r.Context(), id); err != nil {
		return err // 404 for an unknown id
	}
	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
		return tx.SetMediaTags(r.Context(), id, tags)
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tags)
	return nil
}
```

✅ `go build ./...` works.

### Round 3: folder tags, many photos at once, and hearts

**Concepts:**
- **A struct for a request body.** `applyRequest` mirrors the JSON `{"ids": …, "add": …, "remove": …}`, with JSON tags for the names.
- **An anonymous struct.** `setFavorite`'s body has one field. Instead of naming a type for it, declare it inline: ``var body struct { Favorite bool `json:"favorite"` }``. Handy for one-off shapes, like an anonymous type in C#.
- **All or nothing.** `applyTags` first checks *every* id, then changes everything in one transaction. One bad id changes nothing.

**Do:**
1. Write `setFolderTags` yourself: `setMediaTags`, but the folder comes from `?path=`. Check the path starts with `/`, `path.Clean` it, and get the row with `FolderByPath` (which returns `ErrNotFound` for an unknown folder). Add `"path"` to the imports.

   <details><summary>Spoiler: setFolderTags</summary>

   ```go
   // setFolderTags handles PUT /api/folder/tags?path=/2020 with a body like ["holiday"].
   func (a *API) setFolderTags(w http.ResponseWriter, r *http.Request) error {
   	p := r.URL.Query().Get("path")
   	if !strings.HasPrefix(p, "/") {
   		return badRequest("path must start with /")
   	}
   	var names []string
   	if err := readJSON(w, r, &names); err != nil {
   		return err
   	}
   	tags, err := cleanTags(names)
   	if err != nil {
   		return err
   	}
   	folder, err := a.store.FolderByPath(r.Context(), path.Clean(p))
   	if err != nil {
   		return err
   	}
   	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
   		return tx.SetFolderTags(r.Context(), folder.ID, tags)
   	})
   	if err != nil {
   		return err
   	}
   	writeJSON(w, http.StatusOK, tags)
   	return nil
   }
   ```
   </details>
2. Add the other two:
   ```go
   // applyRequest is the body of POST /api/tags/apply.
   type applyRequest struct {
   	IDs    []int64  `json:"ids"`
   	Add    []string `json:"add"`
   	Remove []string `json:"remove"`
   }

   // applyTags handles POST /api/tags/apply: add and remove tags on many photos at once.
   func (a *API) applyTags(w http.ResponseWriter, r *http.Request) error {
   	var req applyRequest
   	if err := readJSON(w, r, &req); err != nil {
   		return err
   	}
   	add, err := cleanTags(req.Add)
   	if err != nil {
   		return err
   	}
   	remove, err := cleanTags(req.Remove)
   	if err != nil {
   		return err
   	}
   	for _, id := range req.IDs {
   		if _, err := a.store.MediaByID(r.Context(), id); err != nil {
   			return err // 404 if any id is unknown; nothing is changed
   		}
   	}
   	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
   		for _, id := range req.IDs {
   			for _, tag := range add {
   				if err := tx.AddMediaTag(r.Context(), id, tag); err != nil {
   					return err
   				}
   			}
   			for _, tag := range remove {
   				if err := tx.RemoveMediaTag(r.Context(), id, tag); err != nil {
   					return err
   				}
   			}
   		}
   		return nil
   	})
   	if err != nil {
   		return err
   	}
   	w.WriteHeader(http.StatusNoContent)
   	return nil
   }

   // setFavorite handles PUT /api/media/{id}/favorite with a body like {"favorite": true}.
   func (a *API) setFavorite(w http.ResponseWriter, r *http.Request) error {
   	id, err := idFromRequest(r)
   	if err != nil {
   		return err
   	}
   	var body struct {
   		Favorite bool `json:"favorite"`
   	}
   	if err := readJSON(w, r, &body); err != nil {
   		return err
   	}
   	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
   		return tx.SetFavorite(r.Context(), id, body.Favorite)
   	})
   	if err != nil {
   		return err
   	}
   	w.WriteHeader(http.StatusNoContent)
   	return nil
   }
   ```

✅ `go build ./...` works.

### Round 4: the routes

**Do:** in `internal/api/api.go`, at the end of `Routes`:

```go
	mux.Handle("GET /api/tags", handler(a.allTags))
	mux.Handle("PUT /api/media/{id}/tags", handler(a.setMediaTags))
	mux.Handle("PUT /api/folder/tags", handler(a.setFolderTags))
	mux.Handle("POST /api/tags/apply", handler(a.applyTags))
	mux.Handle("PUT /api/media/{id}/favorite", handler(a.setFavorite))
```

✅ With the server running (`MEDIA_DIR=docs/example`), take an id from `/api/dir?path=/2020/2020-01-01`, say 188:
```bash
curl -s -X PUT -d '["beach", "Beach", " kona "]' localhost:3000/api/media/188/tags
# ["beach","kona"]
curl -s -X PUT -d '{"favorite": true}' -o /dev/null -w '%{http_code}\n' localhost:3000/api/media/188/favorite
# 204
curl -s -X POST -d '{"ids": [188, 189], "add": ["trip"]}' -o /dev/null -w '%{http_code}\n' localhost:3000/api/tags/apply
# 204
curl -s localhost:3000/api/tags
# [{"name":"beach","count":2},{"name":"family","count":1},{"name":"kona","count":1},{"name":"trip","count":2}]
curl -s 'localhost:3000/api/dir?path=/2020/2020-01-01&favorites=1' | jq '.media[] | {id, favorite, tags}'
# only 188, with "favorite": true and its three tags
```
("beach" counts 2: photo 188 and the `/2020` folder from your `tags` file.)

<details><summary>Errors you might hit</summary>

- **`{"error":"invalid JSON: json: Unmarshal(non-pointer []string)"}`**
  You wrote `readJSON(w, r, names)`. `Decode` can only fill a variable it can reach: pass `&names`.
- **`404 page not found`** (plain text, not JSON) for `PUT /api/media/188/tags`
  The route is missing in `Routes`. No pattern matches that path at all, so `ServeMux` answers with its own 404 before your adapter ever runs.
- **`{"error":"invalid JSON: http: request body too large"}`**
  The body was over 1 MB. That's `MaxBytesReader` doing its job.
</details>

### Round 5: test the endpoints

**Do:** in `tags_test.go`, add `"encoding/json"`, `"fmt"`, `"net/http"`, `"net/http/httptest"` and `"github.com/elangelo/fotodirbrowser/internal/store"` to the imports, and a helper that sends a request with a body:

```go
// sendJSON sends a request with a JSON body to mux.
func sendJSON(mux http.Handler, method, url, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
	return rec
}
```

Then a test that walks through all five endpoints: set tags on one photo, apply a tag to two, tag the folder, give one photo a heart, and check that `/api/dir` and `/api/tags` show all of it. End with a table of requests that must fail (bad JSON, too-long tag, unknown id or folder, path without `/`). Try writing it yourself; `newTestMux`, `getDir` and `get` from your earlier tests do most of the work.

<details><summary>Spoiler: TestTagsAndFavorites</summary>

```go
func TestTagsAndFavorites(t *testing.T) {
	mux := newTestMux(t)
	day := "path=/2020/2020-01-01"
	media := getDir(t, mux, day).Media
	a, b := media[0], media[1]

	// Tags on one photo
	rec := sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `[" beach", "Family", "beach"]`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `["beach","Family"]` {
		t.Fatalf("PUT tags: %d %s", rec.Code, rec.Body)
	}

	// Tags on many photos at once
	rec = sendJSON(mux, "POST", "/api/tags/apply",
		fmt.Sprintf(`{"ids": [%d, %d], "add": ["kona"], "remove": ["family"]}`, a.ID, b.ID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}

	// Tags on a folder
	rec = sendJSON(mux, "PUT", "/api/folder/tags?path=/2020/2020-01-01", `["holiday"]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT folder tags: %d %s", rec.Code, rec.Body)
	}

	// A heart on one photo
	rec = sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/favorite", b.ID), `{"favorite": true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT favorite: %d %s", rec.Code, rec.Body)
	}

	// /api/dir shows all of it.
	resp := getDir(t, mux, day)
	got := map[int64]mediaJSON{}
	for _, m := range resp.Media {
		got[m.ID] = m
	}
	if want := []string{"beach", "kona"}; !slices.Equal(got[a.ID].Tags, want) {
		t.Errorf("a tags = %v, want %v", got[a.ID].Tags, want)
	}
	if want := []string{"kona"}; !slices.Equal(got[b.ID].Tags, want) {
		t.Errorf("b tags = %v, want %v", got[b.ID].Tags, want)
	}
	if got[a.ID].Favorite || !got[b.ID].Favorite {
		t.Errorf("favorite: a %v b %v, want false true", got[a.ID].Favorite, got[b.ID].Favorite)
	}
	if want := []string{"holiday"}; !slices.Equal(resp.Tags, want) {
		t.Errorf("folder tags = %v, want %v", resp.Tags, want)
	}
	// ...and the parent shows the folder's tags on its tile.
	if folders := getDir(t, mux, "path=/2020").Folders; !slices.Equal(folders[0].Tags, []string{"holiday"}) {
		t.Errorf("tile tags = %v, want [holiday]", folders[0].Tags)
	}

	// Favorites only
	favs := getDir(t, mux, day+"&favorites=1").Media
	if len(favs) != 1 || favs[0].ID != b.ID {
		t.Errorf("favorites=1 gave %d photos, want only b", len(favs))
	}

	// Every tag, with its count
	rec = get(mux, "/api/tags")
	var all []store.TagCount
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil {
		t.Fatal(err)
	}
	want := []store.TagCount{{Name: "beach", Count: 1}, {Name: "holiday", Count: 1}, {Name: "kona", Count: 2}}
	if !slices.Equal(all, want) {
		t.Errorf("/api/tags = %v, want %v", all, want)
	}

	tests := []struct {
		method, url, body string
		want              int
	}{
		{"PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `not json`, http.StatusBadRequest},
		{"PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `["` + strings.Repeat("x", 51) + `"]`, http.StatusBadRequest},
		{"PUT", "/api/media/999999/tags", `["beach"]`, http.StatusNotFound},
		{"PUT", "/api/folder/tags?path=2020", `["beach"]`, http.StatusBadRequest},
		{"PUT", "/api/folder/tags?path=/nope", `["beach"]`, http.StatusNotFound},
		{"POST", "/api/tags/apply", `{"ids": [999999], "add": ["beach"]}`, http.StatusNotFound},
		{"PUT", "/api/media/999999/favorite", `{"favorite": true}`, http.StatusNotFound},
	}
	for _, tc := range tests {
		if got := sendJSON(mux, tc.method, tc.url, tc.body).Code; got != tc.want {
			t.Errorf("%s %s %s: status %d, want %d", tc.method, tc.url, tc.body, got, tc.want)
		}
	}
}
```
</details>

✅ `go vet ./...` is clean and `go test ./internal/api -v` passes.

<details><summary>Errors you might hit</summary>

- **`go vet`: `github.com/elangelo/fotodirbrowser/internal/store.TagCount struct literal uses unkeyed fields`**
  You wrote `store.TagCount{"beach", 1}`. Inside package `store` that's fine, but from another package `vet` wants the field names: `store.TagCount{Name: "beach", Count: 1}`. If someone ever adds a field to `TagCount`, or swaps two, the unkeyed version would silently mean something else.
</details>

## Step 4.6: Proof that tags survive

The plan's promise: tags and hearts survive rescans, renames, moves and edits. You don't need new code for that. Phase 1's scanner keeps the row (and its id) when a file is renamed or moved (`MoveMedia`), and `UpdateMedia` for an edited file never touches `favorite` or `media_tags`. But "it should work" isn't "it works": write the test.

**Concepts:**
- **A closure as a local helper.** `check := func(step, folder, name string) { … }` is a function stored in a variable *inside* the test. It can use `t`, `ts`, `ctx` and `a` from around it, so each check is one line.
- **`t.Helper()` works in a closure too:** a failure is reported at the line that called `check`, which tells you *which* step broke.

**Do:** in `internal/scan/tags_test.go`, add `"os"`, `"path/filepath"` and `"time"` to the imports, and:

```go
func TestTagsAndFavoriteSurvive(t *testing.T) {
	ts := newTestScanner(t)
	ctx := t.Context()
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	a := ts.media(t, "/2020")["a.jpg"]
	err := ts.st.WithTx(ctx, func(tx *store.Tx) error {
		if err := tx.SetMediaTags(ctx, a.ID, []string{"beach"}); err != nil {
			return err
		}
		return tx.SetFavorite(ctx, a.ID, true)
	})
	if err != nil {
		t.Fatal(err)
	}

	// check fails the test unless the photo at folder/name is still row a,
	// with its tag and its heart.
	check := func(step, folder, name string) {
		t.Helper()
		m := ts.media(t, folder)[name]
		f, err := ts.st.FolderByPath(ctx, folder)
		if err != nil {
			t.Fatal(err)
		}
		tags, err := ts.st.MediaTags(ctx, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != a.ID || !m.Favorite || !slices.Equal(tags[m.ID], []string{"beach"}) {
			t.Errorf("%s: id %d favorite %v tags %v, want id %d, favorite, [beach]",
				step, m.ID, m.Favorite, tags[m.ID], a.ID)
		}
	}

	ts.scan(t)
	check("rescan", "/2020", "a.jpg")

	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/b.jpg"))
	ts.scan(t)
	check("rename", "/2020", "b.jpg")

	os.MkdirAll(filepath.Join(ts.dir, "2021"), 0o755)
	os.Rename(filepath.Join(ts.dir, "2020/b.jpg"), filepath.Join(ts.dir, "2021/b.jpg"))
	ts.scan(t)
	check("move", "/2021", "b.jpg")

	ts.writeFile(t, "2021/b.jpg", "photo a, edited")
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(ts.dir, "2021/b.jpg"), later, later)
	ts.scan(t)
	check("edit", "/2021", "b.jpg")
}
```

✅ `go test -race ./...` passes: every package, every test.

## Step 4.7: The frontend: API calls and a tag editor

The backend is done. The next four steps build the web page side, one feature at a time. There's no build step: save, reload the browser (with `DEV=1`, no restart either), and check.

### Round 1: the new calls in `api.js`

Five new calls, all "send some JSON, maybe get some JSON back". Instead of five copies of `fetch` with error handling, one helper does it.

**Concepts:**
- **`JSON.stringify(body)`** turns a JS value into JSON text, the opposite of `response.json()`. The `Content-Type: application/json` header says what the body is.
- **`204 No Content` has no body,** so calling `response.json()` on it would throw. The helper returns `null` for it.
- **`body !== undefined`** tells "called without a body" (a `GET`) from "called with one". An optional parameter that wasn't passed is `undefined` in JavaScript.

**Do:** replace `web/js/api.js` with:

```js
// API module: talks to the Go server.
export class API {
    /**
     * Get one folder: breadcrumbs, previous/next folder, subfolders and media.
     * @param {string} path - Folder path, e.g. "/2020"
     * @param {string} sort - "taken" (capture time) or "name"
     * @param {boolean} withHidden - also list hidden ("deleted") photos and folders
     * @param {boolean} onlyFavorites - list only the photos with a heart
     * @returns {Promise<Object>} The /api/dir answer
     */
    async getDir(path = '/', sort = 'taken', withHidden = false, onlyFavorites = false) {
        let url = `/api/dir?path=${encodeURIComponent(path)}&sort=${sort}`;
        if (withHidden) {
            url += '&hidden=1';
        }
        if (onlyFavorites) {
            url += '&favorites=1';
        }
        return this.request('GET', url);
    }

    /** Every tag in use, as [{name, count}]. */
    async getTags() {
        return this.request('GET', '/api/tags');
    }

    /** Replace the tags of one photo; answers with the tags as the server stored them. */
    async setMediaTags(id, tags) {
        return this.request('PUT', `/api/media/${id}/tags`, tags);
    }

    /** Replace the tags of one folder; answers with the tags as stored. */
    async setFolderTags(path, tags) {
        return this.request('PUT', `/api/folder/tags?path=${encodeURIComponent(path)}`, tags);
    }

    /** Add and remove tags on many photos at once. */
    async applyTags(ids, add, remove) {
        return this.request('POST', '/api/tags/apply', { ids, add, remove });
    }

    /** Give a photo a heart (true) or take it away (false). */
    async setFavorite(id, favorite) {
        return this.request('PUT', `/api/media/${id}/favorite`, { favorite });
    }

    /**
     * Send a request, with body as JSON if there is one.
     * @returns {Promise<any>} the JSON answer, or null for "204 No Content"
     */
    async request(method, url, body) {
        const options = { method };
        if (body !== undefined) {
            options.headers = { 'Content-Type': 'application/json' };
            options.body = JSON.stringify(body);
        }
        const response = await fetch(url, options);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return response.status === 204 ? null : response.json();
    }
}
```

`getDir` got a fourth parameter, `onlyFavorites`; your existing calls with three arguments keep working, because a missing argument gets its default (`= false`).

✅ Reload the page: browsing still works. In the browser console (F12), try the new code directly:
```js
await window.photoBrowserApp.api.getTags()
```
It lists the tags you made with `curl` in step 4.5.

### Round 2: a tag editor of your own

The side panel, the lightbox and the folder bar all need the same thing: chips with an ×, and an input to add a tag. That's one small module, used three times.

**Concepts:**
- **Your own module.** `export function …` makes a function importable, like Go's capital letter. Other files get it with `import { renderTagEditor } from './tags.js';`.
- **`textContent`, not `innerHTML`.** `chip.textContent = tag` shows the tag as plain text. With `innerHTML`, a tag named `<img src=x onerror=alert(1)>` would run as code in your page. The old code uses `escapeHtml` for this; creating elements and setting `textContent` needs no escaping at all.
- **`<input list="tag-suggestions">`** connects the input to a `<datalist>` elsewhere in the page: the browser then suggests its options while you type. No library needed.
- **`e.stopPropagation()`.** A key pressed in the input normally also reaches `document`, where the keyboard shortcuts listen. Then typing an "f" in a tag would toggle a heart, and a space would pause a video. `stopPropagation` keeps the key inside the input.
- **The callback gets the whole new list.** The editor doesn't save anything itself: it calls `onChange([...tags, newTag])` or `onChange(tags.filter(…))`, and whoever uses it decides what to do. `[...tags, x]` is a new array with everything from `tags` plus `x`, like `tags.Append(x).ToList()`.

**Do:** create `web/js/tags.js`:

```js
// Tag editor: the tags as chips with an × to remove them, and an input to add one.

/**
 * Show tags as chips in container, followed by an input to add a tag.
 * After every change onChange(newTags) gets the complete new list.
 * @param {HTMLElement} container - where the editor goes; its old content is replaced
 * @param {string[]} tags - the current tags
 * @param {Function} onChange - called with the new list of tags
 */
export function renderTagEditor(container, tags, onChange) {
    container.innerHTML = '';

    for (const tag of tags) {
        const chip = document.createElement('span');
        chip.className = 'tag-chip';
        chip.textContent = tag; // textContent, not innerHTML: a tag can never inject HTML

        const remove = document.createElement('button');
        remove.textContent = '×';
        remove.title = `Remove ${tag}`;
        remove.addEventListener('click', (e) => {
            e.stopPropagation();
            onChange(tags.filter(t => t !== tag));
        });
        chip.appendChild(remove);
        container.appendChild(chip);
    }

    const input = document.createElement('input');
    input.className = 'tag-input';
    input.setAttribute('list', 'tag-suggestions'); // suggestions from the <datalist> in index.html
    input.placeholder = '+ tag';
    input.addEventListener('keydown', (e) => {
        e.stopPropagation(); // typing here must not trigger shortcuts such as f, Space or Delete
        if (e.key === 'Enter' && input.value.trim() !== '') {
            onChange([...tags, input.value.trim()]);
        }
    });
    container.appendChild(input);
}

/**
 * Fill the <datalist id="tag-suggestions"> with every tag in use.
 * @param {API} api - the API object from api.js
 */
export async function refreshSuggestions(api) {
    const list = document.getElementById('tag-suggestions');
    const tags = await api.getTags();
    list.innerHTML = '';
    for (const tag of tags) {
        const option = document.createElement('option');
        option.value = tag.name;
        list.appendChild(option);
    }
}
```

✅ Nothing uses it yet, but a typo would already show: reload and check the console is clean.

### Round 3: suggestions, and the styles

**Do:**
1. In `web/index.html`, just before `<!-- JavaScript bundle -->`, add the list the inputs take their suggestions from:
   ```html
       <!-- Tag suggestions for every tag input; filled from /api/tags -->
       <datalist id="tag-suggestions"></datalist>
   ```
2. At the end of `web/css/main.css`, add every style this phase needs, at once:
   ```css
   /* Phase 4: tags, hearts and selecting several photos */
   .tag-bar {
       display: flex;
       flex-wrap: wrap;
       gap: 6px;
       align-items: center;
   }

   .tag-chip {
       background-color: rgba(76, 175, 80, 0.8);
       color: white;
       padding: 2px 4px 2px 8px;
       border-radius: 12px;
       font-size: 13px;
   }

   .tag-chip button {
       background: none;
       border: none;
       color: white;
       cursor: pointer;
   }

   .tag-input {
       background-color: #222;
       color: #eee;
       border: 1px solid #444;
       border-radius: 12px;
       padding: 2px 8px;
       width: 8em;
   }

   .folder-tags-row {
       display: flex;
       gap: 10px;
       align-items: center;
       padding: 6px 20px;
       color: #ccc;
   }

   /* An element with display set in CSS ignores the hidden attribute, unless you say so. */
   .folder-tags-row[hidden],
   .selection-bar[hidden] {
       display: none;
   }

   .heart {
       position: absolute;
       top: 6px;
       right: 6px;
       z-index: 11;
       width: 28px;
       height: 28px;
       border: none;
       border-radius: 50%;
       background-color: rgba(0, 0, 0, 0.4);
       color: #bbb;
       font-size: 16px;
       cursor: pointer;
   }

   .heart.on {
       color: #e53935;
   }

   /* An overlay, not an outline: the hover zoom puts the photo on a layer above an outline */
   .thumb.selected::after {
       content: '✓';
       position: absolute;
       inset: 0;
       z-index: 5;
       border: 4px solid #4CAF50;
       background: rgba(76, 175, 80, 0.25);
       color: white;
       font: bold 18px/28px sans-serif;
       text-align: center;
       pointer-events: none; /* clicks still reach the tile */
   }

   .selection-bar {
       position: fixed;
       bottom: 0;
       left: 0;
       right: 0;
       z-index: 900;
       display: flex;
       gap: 10px;
       align-items: center;
       padding: 10px 20px;
       background-color: #222;
       color: #eee;
       border-top: 1px solid #444;
   }

   .modal-toolbar {
       position: absolute;
       top: 15px;
       left: 20px;
       z-index: 1002;
       display: flex;
       gap: 10px;
       align-items: center;
   }

   .modal-toolbar .heart {
       position: static;
   }

   #side-tags {
       margin-bottom: 20px;
   }
   ```
   Note the `[hidden]` rule. The browser hides an element with the `hidden` attribute by giving it `display: none`, but any CSS rule that sets `display` wins over that. `.selection-bar` sets `display: flex`, so without the extra rule the bar would never disappear. Phase 3's Restore button had the same problem.
3. In `web/js/main.js`, import the suggestion loader at the top, after the other imports:
   ```js
   import { refreshSuggestions } from './tags.js';
   ```
   and in `init`, after `document.getElementById('show-hidden').checked = this.showHidden;`:
   ```js
               refreshSuggestions(this.api).catch(error => console.error('Loading tags failed:', error));
   ```
   There's no `await`: the page doesn't need to wait for the suggestions before showing the folder. Without `await`, a failure wouldn't reach the `try … catch` around it, so `.catch(…)` logs it instead.

✅ Reload. In the developer tools, **Elements** tab, find `<datalist id="tag-suggestions">` at the bottom of `<body>`: it has one `<option>` per tag.

## Step 4.8: Hearts

### Round 1: a heart on every photo tile

**Do:** in `web/js/gallery.js`:
1. In the constructor, after `this.onItemRightClick = null;`:
   ```js
           this.onFavoriteClick = null;
   ```
2. In `createItemElement`, after `element.dataset.path = item.path;`, remember the id on the tile, so it can be found again later:
   ```js
           if (item.id) {
               element.dataset.id = item.id; // media only; folders have no id
           }
   ```
3. In `createMediaHTML`, put the heart inside `<div class="media-container">`, after `${videoOverlay}`:
   ```js
                   <button class="heart${media.favorite ? ' on' : ''}" title="Favorite">♥</button>
   ```
   `${media.favorite ? ' on' : ''}` adds the class `on` for a favorite; the CSS colours it red.
4. In `createItemElement`, in the `else` branch (media), after `element.classList.add(…)`, listen to the heart:
   ```js
               element.querySelector('.heart').addEventListener('click', (e) => {
                   e.stopPropagation(); // a click on the heart must not open the lightbox
                   if (this.onFavoriteClick) {
                       this.onFavoriteClick(item);
                   }
               });
   ```
   The heart sits *on* the tile, so a click on it is also a click on the tile, which opens the lightbox. `e.stopPropagation()` stops the click at the heart.
5. Add a method just before `calculateSizeClass`, to switch one heart on or off without redrawing the gallery:
   ```js
       /**
        * Show the heart of one photo as on or off.
        * @param {Object} item - Media item
        */
       updateFavorite(item) {
           const heart = this.gallery.querySelector(`.thumb[data-id="${item.id}"] .heart`);
           if (heart) {
               heart.classList.toggle('on', item.favorite);
           }
       }
   ```
   `` `.thumb[data-id="${item.id}"] .heart` `` is a CSS selector: "the `.heart` inside the tile whose `data-id` is this id".

✅ Reload: every photo has a grey heart in its top-right corner. Clicking it does nothing yet (and doesn't open the lightbox).

### Round 2: save the heart

**Do:** in `web/js/main.js`:
1. Add a method just before `showFileInfo(item) {`:
   ```js
       /**
        * Give a photo a heart, or take it away.
        * @param {Object} item - Media item
        */
       async toggleFavorite(item) {
           try {
               const favorite = !item.favorite;
               await this.api.setFavorite(item.id, favorite);
               item.favorite = favorite; // the same object the tiles, lightbox and side panel show
               this.galleryRenderer.updateFavorite(item);
           } catch (error) {
               console.error('Saving the heart failed:', error);
               alert('Saving the heart failed');
           }
       }
   ```
   `item` is the *same object* that's in `this.currentMedia` and in the lightbox's list: JavaScript objects are passed by reference, like C# classes. Changing `item.favorite` here changes it everywhere.
2. In `setupEventListeners`, just before `// Modal events`, connect the gallery's heart to it:
   ```js
           // Hearts and tags, wherever they are clicked or typed
           this.galleryRenderer.onFavoriteClick = (item) => this.toggleFavorite(item);
   ```

✅ Click a heart: it turns red. Reload the page: it's still red. Click it again: grey.

### Round 3: "Favorites only"

**Do:**
1. In `web/index.html`, after the **Show hidden** label:
   ```html
               <!-- Only photos with a heart -->
               <label class="show-hidden"><input type="checkbox" id="only-favorites"> Favorites only</label>
   ```
   It reuses the `show-hidden` class, for the same look.
2. In `web/js/main.js`, it works exactly like **Show hidden** from Phase 3:
   - in the constructor, after `this.showHidden = false;`:
     ```js
             this.onlyFavorites = false; // the "Favorites only" checkbox
     ```
   - in `init`, after `document.getElementById('show-hidden').checked = this.showHidden;`:
     ```js
                 this.onlyFavorites = params.get('favorites') === '1';
                 document.getElementById('only-favorites').checked = this.onlyFavorites;
     ```
   - at the end of `setupEventListeners`, after the **Show hidden** listener:
     ```js
             // "Favorites only" checkbox: the same, with ?favorites=1
             document.getElementById('only-favorites').addEventListener('change', (e) => {
                 this.onlyFavorites = e.target.checked;
                 const url = new URL(window.location);
                 if (this.onlyFavorites) {
                     url.searchParams.set('favorites', '1');
                 } else {
                     url.searchParams.delete('favorites');
                 }
                 history.replaceState(history.state, '', url);
                 this.loadDirectory(this.currentPath, false);
             });
     ```
   - in `loadDirectory`, pass it on:
     ```js
                 const data = await this.api.getDir(path, 'taken', this.showHidden, this.onlyFavorites);
     ```

✅ Tick **Favorites only**: only the red-hearted photos stay, and the URL gets `&favorites=1`. Reload: still ticked, still filtered. Untick: everything's back.

## Step 4.9: Tags and hearts in the lightbox and side panel

### Round 1: the lightbox

**Concepts:**
- **The optional call `?.()`.** `this.onFavorite?.(media)` calls `onFavorite` only if it's set, and does nothing if it's `null`. The same as C#'s `OnFavorite?.Invoke(media)`.
- **Redraw on every photo.** `updateToolbar` rebuilds the heart and the tags each time `showMedia` shows another photo. Building a few elements is cheap; keeping old ones in sync isn't worth the trouble.

**Do:**
1. In `web/index.html`, inside `<div class="modal-content">`, after the close button (`<span class="close" …>`):
   ```html
               <!-- Heart and tags of the photo being shown -->
               <div id="modal-toolbar" class="modal-toolbar"></div>
   ```
2. In `web/js/modal.js`:
   - at the top, after the first comment line:
     ```js
     import { renderTagEditor } from './tags.js';
     ```
   - in the constructor, after `this.modalThumbnails = …`, and after `this.onClose = null;`:
     ```js
             this.toolbar = document.getElementById('modal-toolbar');
     ```
     ```js
             this.onFavorite = null; // called with the photo when its heart is clicked
             this.onTags = null;     // called with the photo and its new tags
     ```
   - in `close`, after `this.modalThumbnails.innerHTML = '';`:
     ```js
             this.toolbar.innerHTML = '';
     ```
   - in `showMedia`, just before `// Keep the URL pointing at this photo…`:
     ```js
             this.updateToolbar();
     ```
   - and the method, just before `renderThumbnails`:
     ```js
         /**
          * Show the heart and the tags of the photo being shown.
          */
         updateToolbar() {
             if (!this.isOpen) return;
             const media = this.currentMedia[this.currentIndex];
             this.toolbar.innerHTML = '';

             const heart = document.createElement('button');
             heart.className = media.favorite ? 'heart on' : 'heart';
             heart.textContent = '♥';
             heart.title = 'Favorite (f)';
             heart.addEventListener('click', () => this.onFavorite?.(media));
             this.toolbar.appendChild(heart);

             const tags = document.createElement('div');
             tags.className = 'tag-bar';
             this.toolbar.appendChild(tags);
             renderTagEditor(tags, media.tags, (newTags) => this.onTags?.(media, newTags));
         }
     ```

✅ Open a photo in the lightbox: a heart and a "+ tag" box appear top-left, with the photo's tags. Clicking or typing doesn't save anything yet: `onFavorite` and `onTags` are still `null`, and `?.()` quietly does nothing.

### Round 2: the side panel

**Do:**
1. In `web/index.html`, in the side panel, just before `<div id="file-info" class="file-info">`:
   ```html
                   <div id="side-tags" class="tag-bar"></div>
   ```
2. In `web/js/sidebar.js`:
   - at the top, after the first comment line:
     ```js
     import { renderTagEditor } from './tags.js';
     ```
   - in the constructor, after `this.fileInfo = …`, and after `this.onRestore = null;`:
     ```js
             this.tagsBox = document.getElementById('side-tags');
     ```
     ```js
             this.onTags = null; // called with the item and its new tags
     ```
   - in `open(item)`, just before `// Show file preview and basic info`:
     ```js
             this.renderTags();
     ```
   - and the method, just before `close()` (with its comment):
     ```js
         /**
          * Show the tags of the open item, with an input to add more.
          */
         renderTags() {
             if (!this.currentItem) return;
             const item = this.currentItem;
             renderTagEditor(this.tagsBox, item.tags, (tags) => this.onTags?.(item, tags));
         }
     ```
     `const item = this.currentItem;` keeps the item the editor was drawn for. The callback may run later, when `this.currentItem` could already be another photo.

✅ Right-click a photo: its tags show as chips under the buttons.

### Round 3: save the tags, and the f key

**Do:**
1. In `web/js/main.js`, add a method just before `toggleFavorite`:
   ```js
       /**
        * Save new tags for one photo, then show them everywhere.
        * @param {Object} item - Media item
        * @param {string[]} tags - its new tags
        */
       async setTags(item, tags) {
           try {
               // The server answers with the tags as stored: trimmed, without repeats
               item.tags = await this.api.setMediaTags(item.id, tags);
               this.modalManager.updateToolbar();
               this.sidePanelManager.renderTags();
               refreshSuggestions(this.api);
           } catch (error) {
               console.error('Saving tags failed:', error);
               alert('Saving the tags failed');
           }
       }
   ```
2. In `toggleFavorite`, after `this.galleryRenderer.updateFavorite(item);`, redraw the lightbox's heart too:
   ```js
               this.modalManager.updateToolbar();
   ```
3. In `setupEventListeners`, after the `onFavoriteClick` line from step 4.8, connect the lightbox and the side panel:
   ```js
           this.modalManager.onFavorite = (item) => this.toggleFavorite(item);
           this.modalManager.onTags = (item, tags) => this.setTags(item, tags);
           this.sidePanelManager.onTags = (item, tags) => this.setTags(item, tags);
   ```
4. In `web/js/keyboard.js`, add a shortcut just before the `['i']` one:
   ```js
           this.addShortcut(['f'], (e) => {
               if (this.isModalOpen()) {
                   // In the lightbox: heart (or un-heart) the photo you're looking at
                   e.preventDefault();
                   const item = this.app?.modalManager?.getCurrentMedia();
                   if (item) {
                       this.app.toggleFavorite(item);
                   }
               }
           });
   ```

✅ In the lightbox:
- press **f**: the heart turns red; press it again: grey;
- type "beach" in the box and press Enter: a chip appears; arrow to the next photo and back: it's still there;
- type an "f" *in the tag box*: it becomes text, and the heart doesn't change. That's `stopPropagation` at work.

Then right-click the same photo: the side panel shows "beach" too. Click its ×: gone.

<details><summary>Errors you might hit</summary>

- **Typing "f" in a tag box toggles the heart,** or a space pauses the video.
  The `e.stopPropagation()` in `tags.js` is missing, so the key reaches the shortcuts on `document`.
- **The new tag doesn't show up until you reload.**
  `setTags` must store the answer in `item.tags` (`item.tags = await …`) before redrawing.
</details>

## Step 4.10: Folder tags, and tagging many photos at once

### Round 1: the folder's tag bar

**Do:**
1. In `web/index.html`, right after `<div style="clear:both"></div>`:
   ```html
       <!-- Tags of the folder you're in -->
       <div id="folder-tags-row" class="folder-tags-row" hidden>
           Folder tags:
           <div id="folder-tags" class="tag-bar"></div>
       </div>
   ```
2. In `web/js/main.js`:
   - change the import from `tags.js` to:
     ```js
     import { renderTagEditor, refreshSuggestions } from './tags.js';
     ```
   - add a method just before `setTags`:
     ```js
         /**
          * Show the tags of the folder you're in, with an input to add more.
          * The root folder "/" has no tag bar.
          * @param {Object} data - the /api/dir answer
          */
         renderFolderTags(data) {
             const row = document.getElementById('folder-tags-row');
             row.hidden = data.path === '/';
             renderTagEditor(document.getElementById('folder-tags'), data.tags, async (tags) => {
                 try {
                     data.tags = await this.api.setFolderTags(data.path, tags);
                     this.renderFolderTags(data);
                     refreshSuggestions(this.api);
                 } catch (error) {
                     console.error('Saving folder tags failed:', error);
                     alert('Saving the folder tags failed');
                 }
             });
         }
     ```
     The callback calls `renderFolderTags` again with the saved tags: a function that redraws itself. `row.hidden = data.path === '/'` hides the bar at the top level.
   - in `loadDirectory`, after the `this.breadcrumbManager.update(…)` line:
     ```js
                 this.renderFolderTags(data);
     ```

**Do (CSS):** the chips in a folder tile's tag cloud are only 4 px tall, and the letters stick out of them. `.justified-gallery` sets `line-height: 0` (it removes the gaps between images), and the chips inherit it, so they're only as tall as their padding. In `web/css/main.css`, add a line height to `.thumbtag`:
```css
.thumbtag {
    line-height: 1.4; /* .justified-gallery sets line-height: 0 for the images */
```
(keep the rest of the rule as it is).

✅ Open a folder: "Folder tags:" shows above the gallery, with any tags from an old `tags` file. Add one: go up a level, and the folder's tile shows it in its tag cloud, with the chip fully around the text. At **Home** the bar is gone.

### Round 2: select photos, and tag them all

**Concepts:**
- **`Set`** is a collection without repeats, like C#'s `HashSet<T>`: `add`, `delete`, `has`, `clear`, `size`. `[...set]` turns it into an array.
- **`event.ctrlKey`, `event.metaKey`, `event.shiftKey`** tell whether Ctrl, Cmd (on a Mac) or Shift was held during a click. Ctrl-click toggles one photo; Shift-click selects everything between the last click and this one.
- **The tile index.** The gallery already passes each tile's position. `this.galleryItems` keeps the list in the same order, so a range of indexes can be turned back into photos.

**Do:**
1. In `web/index.html`, just before `<!-- Tag suggestions for every tag input -->`:
   ```html
       <!-- Shown when photos are selected with Ctrl-click or Shift-click -->
       <div id="selection-bar" class="selection-bar" hidden>
           <span id="selection-count"></span>
           <input id="selection-tag" class="tag-input" list="tag-suggestions" placeholder="tag">
           <button id="selection-add" class="action-btn">Add tag</button>
           <button id="selection-remove" class="action-btn">Remove tag</button>
           <button id="selection-clear" class="action-btn">Clear selection</button>
       </div>
   ```
2. In `web/js/gallery.js`:
   - in `createItemElement`'s click listener, pass the event on:
     ```js
                     this.onItemClick(item, index, e); // e tells whether Ctrl or Shift was held
     ```
   - after `updateFavorite`, add:
     ```js
         /**
          * Outline the tiles whose id is in ids.
          * @param {Set<number>} ids - ids of the selected photos
          */
         markSelected(ids) {
             this.gallery.querySelectorAll('.thumb').forEach(element => {
                 element.classList.toggle('selected', ids.has(Number(element.dataset.id)));
             });
         }
     ```
     `Number(element.dataset.id)` because `dataset` values are always strings. A folder tile has no `data-id`: `Number(undefined)` is `NaN`, which is never in the set.
3. In `web/js/main.js`:
   - in the constructor, after `this.onlyFavorites = false;`:
     ```js
             this.galleryItems = []; // folders and media, in the order of the tiles
             this.selected = new Set(); // ids of the photos selected with Ctrl-click or Shift-click
             this.lastClicked = -1; // tile index of the last Ctrl- or Shift-click
     ```
   - in `setupEventListeners`, the gallery click handler now selects instead of opening when a key is held. Replace its first lines, up to `if (item.type === 'folder') {`, with:
     ```js
             this.galleryRenderer.onItemClick = (item, index, event) => {
                 if (item.type !== 'folder' && (event.ctrlKey || event.metaKey || event.shiftKey)) {
                     this.toggleSelection(item, index, event);
                 } else if (item.type === 'folder') {
     ```
   - at the end of `setupEventListeners`, after the **Favorites only** listener, the buttons and the input of the selection bar:
     ```js
             // The selection bar
             document.getElementById('selection-add').addEventListener('click', () => this.tagSelection(true));
             document.getElementById('selection-remove').addEventListener('click', () => this.tagSelection(false));
             document.getElementById('selection-clear').addEventListener('click', () => {
                 this.selected.clear();
                 this.updateSelection();
             });
             document.getElementById('selection-tag').addEventListener('keydown', (e) => {
                 e.stopPropagation(); // typing a tag must not trigger keyboard shortcuts
                 if (e.key === 'Enter') {
                     this.tagSelection(true);
                 }
             });
     ```
   - in `loadDirectory`, right before `// Update current path`:
     ```js
                 // Opening another folder forgets the selection
                 if (path !== this.currentPath) {
                     this.selected.clear();
                     this.lastClicked = -1;
                 }
     ```
     and around `this.galleryRenderer.render(allItems);`:
     ```js
                 this.galleryItems = allItems;
                 this.galleryRenderer.render(allItems);
                 this.updateSelection();
     ```
     `updateSelection` after `render` draws the outlines again on the new tiles, for example after tagging, which reloads the folder.
   - three methods, just before `showFileInfo(item) {`:
     ```js
         /**
          * Ctrl-click (Cmd-click on a Mac) adds or removes one photo from the selection;
          * Shift-click selects every photo from the last clicked one up to this one.
          * @param {Object} item - the clicked media item
          * @param {number} index - its tile index
          * @param {MouseEvent} event - the click
          */
         toggleSelection(item, index, event) {
             if (event.shiftKey && this.lastClicked >= 0) {
                 const from = Math.min(this.lastClicked, index);
                 const to = Math.max(this.lastClicked, index);
                 for (let i = from; i <= to; i++) {
                     const tile = this.galleryItems[i];
                     if (tile.type !== 'folder') {
                         this.selected.add(tile.id);
                     }
                 }
             } else if (this.selected.has(item.id)) {
                 this.selected.delete(item.id);
             } else {
                 this.selected.add(item.id);
             }
             this.lastClicked = index;
             this.updateSelection();
         }

         /**
          * Outline the selected tiles, and show the selection bar while anything is selected.
          */
         updateSelection() {
             this.galleryRenderer.markSelected(this.selected);
             document.getElementById('selection-bar').hidden = this.selected.size === 0;
             document.getElementById('selection-count').textContent = `${this.selected.size} selected`;
         }

         /**
          * Add (add = true) or remove the tag typed in the selection bar, on every selected photo.
          * @param {boolean} add - true for "Add tag", false for "Remove tag"
          */
         async tagSelection(add) {
             const input = document.getElementById('selection-tag');
             const tag = input.value.trim();
             if (tag === '' || this.selected.size === 0) {
                 return;
             }
             try {
                 await this.api.applyTags([...this.selected], add ? [tag] : [], add ? [] : [tag]);
                 input.value = '';
                 await this.loadDirectory(this.currentPath, false); // shows the new tags; keeps the selection
                 refreshSuggestions(this.api);
             } catch (error) {
                 console.error('Tagging the selection failed:', error);
                 alert('Tagging the selection failed');
             }
         }
     ```

✅ In a folder with several photos:
- Ctrl-click one photo: it gets a green outline, and the bar at the bottom says "1 selected". The lightbox doesn't open.
- Shift-click another: everything in between is selected too.
- Type "kona" in the bar (suggestions appear) and click **Add tag**: open any of them in the lightbox, and "kona" is there. The selection stays, so you can add another tag right away.
- Type "kona" again and click **Remove tag**: gone from all of them.
- **Clear selection**: outlines and bar disappear.

<details><summary>Errors you might hit</summary>

- **The selection bar is always visible, even with nothing selected.**
  The `.selection-bar[hidden]` rule from step 4.7 is missing, so `display: flex` beats the `hidden` attribute.
- **Clicking a photo does nothing at all, with or without Ctrl.**
  `gallery.js` still calls `this.onItemClick(item, index)` without `e`, so `event` is `undefined` in `main.js`, and `event.ctrlKey` throws before anything happens. The console says `TypeError: Cannot read properties of undefined (reading 'ctrlKey')`.
</details>

## Step 4.11: The done-check

The plan's done-when: *a whole day's folder can be tagged in a few clicks, and tags and favorites survive a full rescan, a file rename and a server restart.*

✅ On your own library (`MEDIA_DIR=/path/to/your/photos`):
1. Open a day folder. Click the first photo with Ctrl, the last with Shift, type a tag, **Add tag**. That's the whole folder, in four clicks.
2. Give two photos a heart; tick **Favorites only**: just those two.
3. Give the folder a tag in the "Folder tags" bar; go up: the tile shows it.
4. Rename one of the tagged files on disk, and reload the folder: same tags, same heart, new name.
5. Stop the server (Ctrl-C), run `go run ./cmd/fotodirbrowser scan` for a full rescan, and start it again: everything is still there.
6. Look at it in the database:
   ```bash
   sqlite3 data/fotodirbrowser.db "select t.name, count(*) from media_tags mt join tags t on t.id = mt.tag_id group by t.name"
   sqlite3 data/fotodirbrowser.db "select name from media where favorite = 1"
   ```

## Wrap-up

Can you answer these without looking back?
1. Why does `tagID` use `ON CONFLICT … DO UPDATE SET name = name` instead of `DO NOTHING`?
2. `tags[id] = append(tags[id], name)` works even when `id` isn't in the map yet. Why?
3. Why does `readJSON` need `&names` and not `names`?
4. What could happen without `http.MaxBytesReader`?
5. How does the scanner know a folder has never been reconciled, and why does that make the tag file import happen only once?
6. Tags survive a rename without a single new line of scanner code. Which Phase 1 decision makes that work?
7. Why does `tags.js` set `textContent` instead of `innerHTML`?
8. Why can a CSS rule make the `hidden` attribute stop working, and how do you fix it?

Next: [Phase 5, search and timeline](tutorial-phase-5.md).
