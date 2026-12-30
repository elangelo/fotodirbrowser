# Phase 5 tutorial: search and timeline

A companion to [plan.md](plan.md), Phase 5; the API is in plan §3.4. It assumes you've finished [Phase 4](tutorial-phase-4.md).

> **Before you start: the keyboard fix.** Arrow keys in the lightbox used to skip 3 photos at a time, because three key handlers ran for every press. This phase assumes you've fixed that:
> 1. `web/js/keyboard.js`: in the constructor, delete the line `this.init();`. `main.js` already calls `init(this)`.
> 2. `web/js/modal.js`: in `init()`, delete the whole `// Keyboard navigation` block, the `document.addEventListener('keydown', …)` with its `switch`.
> 3. `web/js/keyboard.js`: change `this.addShortcut([' ', 'Space'], (e) => {` to `this.addShortcut(['Space'], (e) => {`.
>
> The third change is new. `addShortcut([' ', 'Space'], …)` registers the *combination* `" +space"`, which no key press ever matches, so Space only worked through the `modal.js` block from step 2. Without it, Space no longer plays or pauses a video.
>
> ✅ In the lightbox, ← and → move exactly one photo, Escape closes, and Space plays and pauses a video.

**By the end:**
- **A search box** in the top bar. Type words and press Enter: photos whose file name, folder or tags contain them show up, in the same gallery and lightbox as a folder. Matching folders come first.
- **Search words** for more precise searches:

  | Type | Finds |
  |---|---|
  | `beach kona` | photos with words starting with "beach" *and* "kona", in the name, folder path, tags or camera |
  | `tag:beach` | photos tagged "beach", or in a folder tagged "beach" |
  | `type:video` | only videos (or `type:image`) |
  | `camera:canon` | photos from a camera whose name starts with "canon" |
  | `after:2019-06` | taken on or after 1 June 2019 (also `after:2019`, `after:2019-06-15`) |
  | `before:2020` | taken before 1 January 2020 |
  | `is:favorite` | only photos with a heart |

- **More results.** Results come in pages of 200; a button loads the next page.
- **A Timeline** of every photo, newest first, grouped by day under a date header. A day's photos only load when it scrolls into view, so the timeline of a whole library opens instantly. The lightbox steps from one day into the next.
- **A Favorites** view: the timeline with only the photos that have a heart. Searching while you're in the timeline filters the timeline.
- **The URL remembers it all:** `?q=tag:kona`, `?view=timeline`, `?view=timeline&favorites=1`. You can bookmark a search, and the browser's Back button works.

Every round ends with a ✅ check. Commit after each one, so you can always go back to something that worked.

**Go ideas you'll meet:**
- SQLite's full-text index, FTS5: `MATCH`, prefix search with `*`, searching one column, and why every search word must be quoted;
- `INSERT … SELECT`, `group_concat`, `concat_ws`, and a table's hidden `rowid`;
- keeping a derived table in sync, from one place;
- a small parser: `strings.Fields`, `strings.Cut`, a `switch`, and dates with *some* parts missing;
- building a `WHERE` clause from a slice of conditions and a `[]any` of arguments;
- *keyset* pagination with a cursor, using SQL row values `(a, b) < (?, ?)`;
- passing a whole list as one SQL parameter with `json_each`;
- generics, again: one `orEmpty` for every kind of list;
- why the race detector slows the database down, and what that does to a timing test.

On the JavaScript side: `URLSearchParams`, `history.pushState` and the `popstate` event for a URL that follows the page, `IntersectionObserver` to load what scrolls into view, a default parameter value, `flatMap`, and `toLocaleDateString` with a time zone.

**No migration.** The `search` table has been in `001_init.sql` since Phase 1; nothing ever wrote to it. Your existing database gets filled automatically, once (step 5.1, round 4).

**New files:** `internal/store/index.go`, `internal/store/search.go` and `internal/api/search.go`, with a test file next to each.

## Step 5.1: The search index

A search for "kona" must find a photo whose file name, folder, tags or camera contain "kona". Checking every row with `LIKE '%kona%'` works for a hundred photos, but it reads the whole table for every search. A *full-text index* does what the index at the back of a book does: it lists every word once, with the rows it appears in.

SQLite's full-text index is called **FTS5**. The `search` table in `001_init.sql` is one:

```sql
CREATE VIRTUAL TABLE search USING fts5(
  kind UNINDEXED, ref UNINDEXED,            -- 'folder' | 'media', row id
  name, path, tags, camera,
  tokenize = 'unicode61 remove_diacritics 2'
);
```

- **`VIRTUAL TABLE … USING fts5`** looks like a table: you `INSERT`, `DELETE` and `SELECT` as usual. Behind it, FTS5 keeps its word index.
- **The tokenizer** cuts text into words ("tokens"). `unicode61` splits on everything that isn't a letter or digit, and lowercases. So `IMG_1234.jpg` becomes `img`, `1234`, `jpg`; the folder `/2020/2020-01-01` becomes `2020`, `2020`, `01`, `01`. `remove_diacritics` makes `café` match `cafe`.
- **`UNINDEXED` columns** are stored but never searched. `kind` and `ref` say what a row stands for.
- **Every FTS5 table has a hidden `rowid`,** an integer that identifies the row. Deleting by `rowid` is fast; deleting by any other column means reading the whole index.

**The plan for this step:**
- Every media row gets one search row, with **the same number as its `rowid`**: photo 812 is `rowid` 812. Every folder gets one too, with **minus its id**: folder 7 is `rowid` -7. The two can never collide, and either one can be found or replaced in no time.
- A photo's search row holds its name, its folder's path, its own tags *and its folder's tags* (so `tag:kona` finds every photo in a folder tagged "kona"), and its camera.
- Every store method that changes one of those things rewrites the search rows it affects. All of that lives in `internal/store`: the scanner and the API don't change at all.
- Hidden and missing photos simply keep their search rows: every search also checks the `media` table, so they're left out there.

### Round 1: what goes into the index

**Concepts:**
- **`INSERT INTO t (columns) SELECT …`** inserts one row for every row a `SELECT` returns. One statement fills the index for one photo or for a hundred thousand: only the `WHERE` differs.
- **`group_concat(t.name, ' ')`** is an *aggregate* function: it glues the values of many rows into one string, here `"beach family"`. Without any rows it gives `NULL`.
- **`concat_ws(' ', a, b)`** ("concat with separator") joins its arguments with spaces and skips the ones that are `NULL`.
- **`coalesce(x, '')`** gives `x`, or `''` when `x` is `NULL`.
- **A subquery in the `SELECT` list**, `(SELECT group_concat(…) FROM … WHERE mt.media_id = m.id)`, runs once per outer row and gives one value.

**Do:** create `internal/store/index.go`:

```go
package store

// The search table is SQLite's full-text index (FTS5). It has one row per
// media row and one per folder. Its rowid is the media id for media, and minus
// the folder id for folders, so the two never collide and one row can be found
// (and replaced) by its rowid in no time.

// mediaDoc selects the text the search index keeps for media rows: the file
// name, the folder path, the tags of the photo and of its folder, and the camera.
// shortcut: only the photo's own folder's tags count, not those of folders higher up.
const mediaDoc = `
	SELECT m.id, 'media', m.id, m.name, f.path,
		concat_ws(' ',
			(SELECT group_concat(t.name, ' ') FROM media_tags mt JOIN tags t ON t.id = mt.tag_id WHERE mt.media_id = m.id),
			(SELECT group_concat(t.name, ' ') FROM folder_tags ft JOIN tags t ON t.id = ft.tag_id WHERE ft.folder_id = m.folder_id)),
		coalesce(m.camera, '')
	FROM media m JOIN folders f ON f.id = m.folder_id`

// folderDoc selects the text the search index keeps for folders: name, path and tags.
const folderDoc = `
	SELECT -f.id, 'folder', f.id, f.name, f.path,
		coalesce((SELECT group_concat(t.name, ' ') FROM folder_tags ft JOIN tags t ON t.id = ft.tag_id WHERE ft.folder_id = f.id), ''),
		''
	FROM folders f`
```

The two constants are the "documents" the index stores: seven values in the order of the `search` columns, starting with the `rowid`.

✅ `go build ./...` works.

### Round 2: rewrite the search rows of some photos or folders

**Concepts:**
- **A condition as a parameter.** `indexMedia(ctx, "m.id = ?", 812)` rewrites one photo; `indexMedia(ctx, "m.folder_id = ?", 7)` every photo of folder 7; `indexMedia(ctx, "1")` every photo. The `where` text is always one of a few fixed strings written in this package, never something a user typed, so pasting it into the SQL is safe. The *values* still go in as `?` parameters.
- **Delete, then insert.** FTS5 has no "upsert". Removing the old rows first and inserting fresh ones handles new, changed and unchanged rows the same way.
- **`args ...any`** is a *variadic* parameter: the function takes any number of extra arguments, which arrive as a slice. `args...` passes that slice on as separate arguments again. It's C#'s `params object[] args`.

**Do:** add `import "context"` below `package store` in `index.go`, and:

```go
// indexMedia rewrites the search rows of the media rows that match where,
// a condition on "m", such as "m.id = ?".
func (t *Tx) indexMedia(ctx context.Context, where string, args ...any) error {
	_, err := t.tx.ExecContext(ctx,
		`DELETE FROM search WHERE rowid IN (SELECT m.id FROM media m WHERE `+where+`)`, args...)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO search (rowid, kind, ref, name, path, tags, camera) `+mediaDoc+` WHERE `+where, args...)
	return err
}

// indexFolders rewrites the search rows of the folders that match where, a
// condition on "f". The root folder "/" is never in the index.
func (t *Tx) indexFolders(ctx context.Context, where string, args ...any) error {
	_, err := t.tx.ExecContext(ctx,
		`DELETE FROM search WHERE rowid IN (SELECT -f.id FROM folders f WHERE `+where+`)`, args...)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO search (rowid, kind, ref, name, path, tags, camera) `+folderDoc+
			` WHERE f.parent_id IS NOT NULL AND `+where, args...)
	return err
}
```

The root folder `/` has an empty name; there's no point finding it, so `indexFolders` leaves it out.

✅ `go build ./...` works.

### Round 3: keep the index in sync

Now every store method that changes something the index holds calls `indexMedia` or `indexFolders` at its end. All of them run inside a `Tx`, so the change and its search row are written together, or not at all.

| Method | Changes | So it rewrites |
|---|---|---|
| `InsertMedia` | a new photo | that photo |
| `UpdateMedia` | maybe the camera | that photo |
| `MoveMedia` | name, folder path, folder tags | that photo |
| `UpsertFolder` | a new folder | that folder |
| `AddMediaTag`, `RemoveMediaTag`, `SetMediaTags` | a photo's tags | that photo |
| `AddFolderTag`, `SetFolderTags` | a folder's tags | that folder *and every photo in it* |
| `DeleteMissing` | rows deleted for good | removes their search rows |

Hiding and restoring don't change the index: a hidden photo keeps its search row, and the search leaves it out by checking `media.hidden` (step 5.3).

**Do:**
1. In `internal/store/media.go`, `InsertMedia` keeps the error of the insert, then indexes:
   ```go
   // InsertMedia adds a new row and sets m.ID.
   func (t *Tx) InsertMedia(ctx context.Context, m *Media) error {
   	err := t.tx.QueryRowContext(ctx, `
   		INSERT INTO media (folder_id, name, kind, size, mtime, fingerprint,
   			width, height, orientation, taken_at, duration, camera)
   		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
   		RETURNING id`,
   		m.FolderID, m.Name, m.Kind, m.Size, m.MTime, m.Fingerprint,
   		m.Width, m.Height, m.Orientation, m.TakenAt, m.Duration, m.Camera).Scan(&m.ID)
   	if err != nil {
   		return err
   	}
   	return t.indexMedia(ctx, "m.id = ?", m.ID)
   }
   ```
2. `UpdateMedia` and `MoveMedia` end the same way. Replace their last line, `return err`, with:
   ```go
   		m.Width, m.Height, m.Orientation, m.TakenAt, m.Duration, m.Camera, m.ID)
   	if err != nil {
   		return err
   	}
   	return t.indexMedia(ctx, "m.id = ?", m.ID) // the camera may have changed
   }
   ```
   for `UpdateMedia` (the first line shown is the one that's already there), and for `MoveMedia`:
   ```go
   		folderId, name, mtime, id)
   	if err != nil {
   		return err
   	}
   	return t.indexMedia(ctx, "m.id = ?", id) // new name, new folder path, new folder tags
   }
   ```
3. In `DeleteMissing`, the rows about to be deleted must lose their search rows first, while we can still tell which rows they are. Insert a new statement at the top, and change the `:=` of the `INSERT INTO events` line to `=` (the variable `err` now exists already):
   ```go
   // DeleteMissing removes every media and folder row that is marked missing,
   // and logs one "removed" event per media row. It returns how many media rows went.
   func (t *Tx) DeleteMissing(ctx context.Context, now int64) (int64, error) {
   	// Their search rows go first, while we can still tell which rows they are.
   	_, err := t.tx.ExecContext(ctx, `
   		DELETE FROM search WHERE rowid IN (SELECT id FROM media WHERE missing_since IS NOT NULL)
   			OR rowid IN (SELECT -id FROM folders WHERE missing_since IS NOT NULL)`)
   	if err != nil {
   		return 0, err
   	}

   	_, err = t.tx.ExecContext(ctx, `
   		INSERT INTO events (at, op, path)
   		SELECT ?, 'removed', `+mediaPath+`
   		FROM media m JOIN folders f ON f.id = m.folder_id
   		WHERE m.missing_since IS NOT NULL`, now)
   ```
   Its `OR` covers both kinds: the photo rows (`rowid` = id) and the folder rows (`rowid` = minus the id). The rest of the function stays as it is.
4. In `internal/store/folders.go`, `UpsertFolder`:
   ```go
   func (t *Tx) UpsertFolder(ctx context.Context, f *Folder) error {
   	err := t.tx.QueryRowContext(ctx, `
   		INSERT INTO folders (parent_id, path, name, mtime) VALUES (?, ?, ?, ?)
   		ON CONFLICT (path) DO UPDATE SET missing_since = NULL
   		RETURNING id`,
   		f.ParentID, f.Path, f.Name, f.MTime).Scan(&f.ID)
   	if err != nil {
   		return err
   	}
   	return t.indexFolders(ctx, "f.id = ?", f.ID)
   }
   ```
5. In `internal/store/tags.go`, `AddMediaTag` and `RemoveMediaTag` end like this:
   ```go
   		`INSERT OR IGNORE INTO media_tags (media_id, tag_id) VALUES (?, ?)`, mediaID, tagID)
   	if err != nil {
   		return err
   	}
   	return t.indexMedia(ctx, "m.id = ?", mediaID)
   }
   ```
   (that's the end of `AddMediaTag`; `RemoveMediaTag` the same, after its `DELETE`).
6. `SetMediaTags` gets one more call at its end. `AddMediaTag` already indexes, but when `names` is empty the loop never runs, and the old tags would stay in the index:
   ```go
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
   	return t.indexMedia(ctx, "m.id = ?", mediaID) // also when names is empty
   }
   ```
7. Folder tags count for every photo in the folder, so they need a helper that does both:
   ```go
   // indexFolderAndMedia rewrites the search rows of a folder and of the media in it:
   // folder tags count as tags of every photo in the folder.
   func (t *Tx) indexFolderAndMedia(ctx context.Context, folderID int64) error {
   	if err := t.indexFolders(ctx, "f.id = ?", folderID); err != nil {
   		return err
   	}
   	return t.indexMedia(ctx, "m.folder_id = ?", folderID)
   }
   ```
   `AddFolderTag` ends with `return t.indexFolderAndMedia(ctx, folderID)` (after an `if err != nil { return err }`, like `AddMediaTag`), and `SetFolderTags` replaces its final `return nil` with:
   ```go
   	return t.indexFolderAndMedia(ctx, folderID) // also when names is empty
   ```

✅ `go build ./...` works and `go test ./internal/store` passes: everything you had still works, with the index kept up to date on the side.

<details><summary>Errors you might hit</summary>

- **`SQL logic error: 7 values for 6 columns (1)`**
  The `INSERT INTO search (…)` lists six columns, but `mediaDoc` selects seven values. `rowid` is missing from the column list: it's hidden, so `*` and the default column list leave it out, but you can name it.
- **`no new variables on left side of :=`**
  In `DeleteMissing`, the second statement still says `_, err := …`. After the first one, `err` exists: use `=`.
</details>

### Round 4: fill the index of an existing database, once

Your database from Phases 1–4 has thousands of photos and an empty `search` table. New writes keep it up to date from now on, but the old rows need indexing once.

**Concepts:**
- **`SELECT EXISTS (SELECT 1 FROM search)`** is a cheap yes/no question: is there at least one row? It stops at the first row it finds.
- **An empty index means "never built".** A brand-new database also has an empty index, but it has no photos either, so building it there costs nothing. That makes the check simple: empty → rebuild.
- **`DELETE FROM search` with no `WHERE`** empties the table.

**Do:**
1. Add to `index.go`:
   ```go
   // Reindex rebuilds the whole search index from the other tables.
   func (s *Store) Reindex(ctx context.Context) error {
   	return s.WithTx(ctx, func(tx *Tx) error {
   		if _, err := tx.tx.ExecContext(ctx, `DELETE FROM search`); err != nil {
   			return err
   		}
   		if err := tx.indexMedia(ctx, "1"); err != nil {
   			return err
   		}
   		return tx.indexFolders(ctx, "1")
   	})
   }

   // fillSearchIndex builds the search index once, for a database that was
   // created before the index was kept up to date. An empty index means "never built".
   func (s *Store) fillSearchIndex(ctx context.Context) error {
   	var built bool
   	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM search)`).Scan(&built); err != nil {
   		return err
   	}
   	if built {
   		return nil
   	}
   	return s.Reindex(ctx)
   }
   ```
2. In `internal/store/store.go`, `Open` calls it right after the migrations:
   ```go
   	if err := s.fillSearchIndex(ctx); err != nil {
   		db.Close()
   		return nil, fmt.Errorf("search index %s: %w", path, err)
   	}
   ```

✅ `go test ./internal/store` passes. Start the server on your own library once; then:
```bash
sqlite3 data/fotodirbrowser.db "select count(*) from search where kind = 'media'"
sqlite3 data/fotodirbrowser.db "select count(*) from media"
```
The two numbers are the same.

### Round 5: a timing test that no longer fits

Run all tests with the race detector:

```bash
go test -race ./...
```

`TestManyFilesAreProbedInParallel`, from step 1.7, may now fail:

```
scanner_test.go:259: scan took 1.864319662s, want well under 2s
```

Nothing is wrong with the scanner. That test scans 200 files with a fake probe that sleeps 10 ms each: one by one that's 2 s, eight at a time about 0.25 s, so it allowed 1.5 s. Now every new photo also writes a search row. Without `-race` that costs almost nothing (measured: 300 ms → 320 ms for all 200). With `-race`, though, every memory access of the pure-Go SQLite driver is checked, which makes the full-text insert several times slower: the same scan takes about 1.8 s.

A timing test has to leave room for slow machines and slow modes. Make the gap between "parallel" and "one by one" bigger, so the database time no longer decides the outcome:

**Do:** in `internal/scan/scanner_test.go`, at the end of `TestManyFilesAreProbedInParallel`:

```go
		time.Sleep(40 * time.Millisecond)
		return slow(ctx, path)
	}

	start := time.Now()
	ts.scan(t)

	// One by one this takes 200 × 40 ms = 8 s; 8 at a time about 1 s, plus the
	// database work, which the race detector makes a few times slower.
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("scan took %v, want well under 8s", took)
	}
}
```

The sleep goes from 10 to 40 ms and the limit from 1.5 to 4 seconds. One by one would now take 8 s; in parallel it takes about 2.5 s with `-race` and 1 s without.

✅ `go test -race ./...` passes.

## Step 5.2: Reading what people type

Before anything can be searched, the text from the search box has to be taken apart: `beach tag:kona after:2020` is one plain word, one tag and one date.

### Round 1: the parser

**Concepts:**
- **`strings.Fields(text)`** splits on any run of spaces and drops empty pieces: `"  beach   kona "` gives `["beach", "kona"]`.
- **`key, value, found := strings.Cut(field, ":")`** cuts at the first `:`. `tag:kona` gives `"tag"`, `"kona"`, `true`; `beach` gives `"beach"`, `""`, `false`.
- **A `switch` on a string** compares it with each `case` in turn; `case "after", "before":` matches either. A `switch` in Go never "falls through" to the next case, so there's no `break`.
- **Dates with parts missing.** `time.Parse` with the layout `"2006"` reads just a year, `"2006-01"` a year and month. The missing parts become the start: `2019-06` is 1 June 2019, 00:00. The result is UTC, which is exactly how `taken_at` is stored (wall-clock time, plan §3.1), so the numbers compare directly.
- **What's not understood stays a word.** `12:30` isn't a key we know, so it's searched as plain text. An unknown *value* for a key we do know, like `type:gif`, is an error, so the page can say what's wrong.
- **The zero value as "not set".** `After` stays `0` when nobody typed `after:`. (That makes `after:1970-01-01` impossible, which is fine for a photo library.)

**Do:** create `internal/store/search.go`:

```go
package store

import (
	"fmt"
	"strings"
	"time"
)

// Query is what someone typed in the search box, taken apart.
type Query struct {
	Words      []string // plain words: each must match the start of a word
	Tags       []string // tag:beach
	Kind       string   // type:image or type:video
	Camera     string   // camera:canon
	After      int64    // after:2019-06 → taken on or after this moment (wall clock); 0 = not set
	Before     int64    // before:2020 → taken before this moment; 0 = not set
	Favorite   bool     // is:favorite
	WithHidden bool     // not typed: the caller sets it from the "Show hidden" checkbox
}

// ParseQuery takes a search like "beach tag:kona after:2020" apart.
// shortcut: no quotes, so a tag with a space in it can't be searched for as one tag.
func ParseQuery(text string) (Query, error) {
	var q Query
	for _, field := range strings.Fields(text) {
		key, value, found := strings.Cut(field, ":")
		if !found || value == "" {
			q.Words = append(q.Words, field)
			continue
		}
		switch strings.ToLower(key) {
		case "tag":
			q.Tags = append(q.Tags, value)
		case "type":
			if value != "image" && value != "video" {
				return Query{}, fmt.Errorf("type must be image or video, not %q", value)
			}
			q.Kind = value
		case "camera":
			q.Camera = value
		case "after", "before":
			t, err := parseDay(value)
			if err != nil {
				return Query{}, err
			}
			if strings.ToLower(key) == "after" {
				q.After = t
			} else {
				q.Before = t
			}
		case "is":
			if value != "favorite" {
				return Query{}, fmt.Errorf("is: only knows favorite, not %q", value)
			}
			q.Favorite = true
		default:
			q.Words = append(q.Words, field) // "12:30" is just a word
		}
	}
	return q, nil
}

// parseDay reads 2019, 2019-06 or 2019-06-15 as the first second of that
// year, month or day, in wall-clock time like taken_at.
func parseDay(s string) (int64, error) {
	for _, layout := range []string{"2006-01-02", "2006-01", "2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("%q is not a date like 2019, 2019-06 or 2019-06-15", s)
}
```

`WithHidden` isn't typed by anyone: the API fills it in from the "Show hidden" checkbox. It lives in `Query` because the SQL in the next step needs it too.

✅ `go build ./...` works.

### Round 2: test it

**Concepts:**
- **`reflect.DeepEqual(a, b)`** compares two values field by field, including the slices inside. `==` can't compare structs that contain slices.
- **Expected dates as numbers.** `after:2020` is 1 January 2020 00:00 UTC, which is `1577836800` seconds after 1970. You can check such a number with `date -u -d @1577836800`.

**Do:** create `internal/store/search_test.go` with a table-driven `TestParseQuery`. Cover: plain words, two `tag:`s, `type:video`, a bad type, `camera:`, `after:` a year, `before:` a month, `after:` a day, a bad date (`after:june`), `is:favorite`, an unknown `is:`, `12:30`, `tag:` with nothing after it, and everything together.

<details><summary>Spoiler: TestParseQuery</summary>

```go
package store

import (
	"reflect"
	"testing"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    Query
		wantErr bool
	}{
		{"words", "beach  Kona", Query{Words: []string{"beach", "Kona"}}, false},
		{"tags", "tag:beach tag:kona", Query{Tags: []string{"beach", "kona"}}, false},
		{"type", "type:video", Query{Kind: "video"}, false},
		{"bad type", "type:gif", Query{}, true},
		{"camera", "camera:canon", Query{Camera: "canon"}, false},
		{"after a year", "after:2020", Query{After: 1577836800}, false},        // 2020-01-01 00:00
		{"before a month", "before:2019-06", Query{Before: 1559347200}, false}, // 2019-06-01 00:00
		{"a day", "after:2019-06-15", Query{After: 1560556800}, false},
		{"bad date", "after:june", Query{}, true},
		{"favorite", "is:favorite", Query{Favorite: true}, false},
		{"unknown is", "is:blurry", Query{}, true},
		{"unknown key is a word", "12:30", Query{Words: []string{"12:30"}}, false},
		{"empty value is a word", "tag:", Query{Words: []string{"tag:"}}, false},
		{"everything", "beach tag:kona after:2020",
			Query{Words: []string{"beach"}, Tags: []string{"kona"}, After: 1577836800}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseQuery(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseQuery(%q) =\n %+v, want\n %+v", tc.in, got, tc.want)
			}
		})
	}
}
```
</details>

✅ `go test ./internal/store -run TestParseQuery -v` shows every case passing.

## Step 5.3: From a query to SQL

### Round 1: the `MATCH` text, safely quoted

**Concepts:**
- **`search MATCH 'text'`** asks FTS5 for the rows whose words match. Its little language:
  - `"kona"` is one word; `"kona"*` is every word that *starts with* "kona";
  - `tags : "beach"` searches only the `tags` column;
  - `A AND B` needs both.
- **Always quote.** Without quotes, characters in the search box are read as FTS5 syntax. `zee-strand` becomes "zee *minus* a column named strand", and the search fails with `no such column: strand`. Inside double quotes everything is text; a `"` typed by the user is doubled (`""`), the way SQL escapes quotes.
- **A method on a value.** `func (q Query) match() string` has a *value receiver*: it gets a copy of `q` and only reads it. That's fine for a small struct that's never changed (step 1.3 explained pointer receivers).

**Do:** add to `search.go`:

```go
// quote puts s between double quotes for an FTS5 query, so that characters
// like - * ( or " in the search box are searched for, not read as FTS5 syntax.
func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// match builds the FTS5 MATCH text for the parts of q that need the
// full-text index, or "" when there are none.
func (q Query) match() string {
	var parts []string
	for _, w := range q.Words {
		parts = append(parts, quote(w)+"*") // * = "starts with"
	}
	for _, tag := range q.Tags {
		parts = append(parts, "tags : "+quote(tag)) // only in the tags column
	}
	if q.Camera != "" {
		parts = append(parts, "camera : "+quote(q.Camera)+"*")
	}
	return strings.Join(parts, " AND ")
}
```

And a test in `search_test.go`, to see the quoting with your own eyes:

```go
func TestMatchQuotes(t *testing.T) {
	q := Query{Words: []string{`say "hi"`}, Tags: []string{"zee-strand"}}
	want := `"say ""hi"""* AND tags : "zee-strand"`
	if got := q.match(); got != want {
		t.Errorf("match() = %s, want %s", got, want)
	}
}
```

In a Go raw string (between backticks) a `"` is just a character, so the expected text reads exactly as FTS5 gets it.

✅ `go test ./internal/store -run TestMatchQuotes` passes.

### Round 2: the `WHERE` clause

The words go to the full-text index; everything else (`type:`, `after:`, `before:`, `is:favorite`, hidden or not) is a plain condition on the `media` table. `where()` builds both into one condition.

**Concepts:**
- **A slice of conditions, joined.** Start with the conditions that always apply, `append` one per filter, and `strings.Join(conds, " AND ")` at the end. The arguments go in a `[]any` in the same order as their `?`s.
- **`m.id IN (SELECT rowid FROM search WHERE search MATCH ? AND kind = 'media')`** connects the two: the subquery asks the index for matching photo rowids, which are photo ids.
- **Hidden and missing photos are left out here,** by `m.hidden = 0` and `m.missing_since IS NULL`. That's why hiding a photo never had to touch the index.

**Do:** add to `search.go`:

```go
// where turns q into a condition on media m, plus its arguments.
func (q Query) where() (string, []any) {
	conds := []string{"m.missing_since IS NULL"}
	var args []any
	if !q.WithHidden {
		conds = append(conds, "m.hidden = 0")
	}
	if text := q.match(); text != "" {
		conds = append(conds, "m.id IN (SELECT rowid FROM search WHERE search MATCH ? AND kind = 'media')")
		args = append(args, text)
	}
	if q.Kind != "" {
		conds = append(conds, "m.kind = ?")
		args = append(args, q.Kind)
	}
	if q.After != 0 {
		conds = append(conds, "m.taken_at >= ?")
		args = append(args, q.After)
	}
	if q.Before != 0 {
		conds = append(conds, "m.taken_at < ?")
		args = append(args, q.Before)
	}
	if q.Favorite {
		conds = append(conds, "m.favorite = 1")
	}
	return strings.Join(conds, " AND "), args
}
```

✅ `go build ./...` works.

### Round 3: search, one page at a time

**Concepts:**
- **Pages with a cursor ("keyset pagination").** Results are sorted newest first: `ORDER BY m.taken_at DESC, m.id DESC`. A page ends at some row; the next page starts *after* that row. The cursor is that last row's `taken_at` and `id`.
  - `LIMIT 200 OFFSET 400` would also work, but it gets slower page after page (SQLite still walks past the 400 rows), and photos added in the meantime shift every page.
  - The `id` breaks ties: two photos taken in the same second still have a fixed order.
- **Row values.** `(m.taken_at, m.id) < (?, ?)` compares two pairs like words in a dictionary: first `taken_at`; only when that's equal, `id`. It's short for `m.taken_at < ? OR (m.taken_at = ? AND m.id < ?)`.
- **A pointer for "maybe".** `after *Cursor` is `nil` for the first page. Same idea as `*int64` for a column that may be NULL.
- **Folders** are searched separately, with the same `MATCH` text, on the folder rows of the index (`kind = 'folder'`, `-rowid` = the folder id). Filters like `type:` or `after:` are about photos, so with any of those there are no folder results.

**Do:** change the imports of `search.go` to:

```go
import (
	"context"
	"fmt"
	"strings"
	"time"
)
```

and add:

```go
// Cursor marks where a page of search results ended: the last row's taken_at and id.
type Cursor struct {
	TakenAt int64
	ID      int64
}

// Search returns up to limit media rows matching q, newest first.
// With a cursor, it continues after that row; with nil it starts at the top.
func (s *Store) Search(ctx context.Context, q Query, after *Cursor, limit int) ([]Media, error) {
	where, args := q.where()
	if after != nil {
		// Row values compare like words in a dictionary: first taken_at, then id.
		where += " AND (m.taken_at, m.id) < (?, ?)"
		args = append(args, after.TakenAt, after.ID)
	}
	args = append(args, limit)
	return s.queryMedia(ctx, where+" ORDER BY m.taken_at DESC, m.id DESC LIMIT ?", args...)
}

// SearchFolders returns the folders whose name, path or tags match q. Only
// plain words and tags can match a folder, so other filters give no folders.
func (s *Store) SearchFolders(ctx context.Context, q Query) ([]Folder, error) {
	text := q.match()
	if text == "" || q.Kind != "" || q.Camera != "" || q.After != 0 || q.Before != 0 || q.Favorite {
		return nil, nil
	}
	return s.queryFolders(ctx, `id IN (SELECT -rowid FROM search WHERE search MATCH ? AND kind = 'folder')
		AND missing_since IS NULL AND (hidden = 0 OR ?) ORDER BY path`, text, q.WithHidden)
}
```

✅ `go build ./...` works.

### Round 4: tags for any list of photos

`/api/dir` gets the tags of one folder's photos with `MediaTags(folderID)`. Search results come from many folders, so the API needs "the tags of *these* photos".

**Concepts:**
- **A list as one parameter.** SQL has no "list" parameter: `WHERE id IN (?)` with a Go slice fails with `unsupported type []int64, a slice of int64`. One way out is building `IN (?, ?, ?)` with as many `?`s as there are ids. Shorter: send the list as **one JSON string**, `"[3,8,12]"`, and let SQLite turn it into rows with **`json_each`**: `IN (SELECT value FROM json_each(?))`.
- **`json.Marshal(ids)`** turns a Go slice into JSON bytes; `string(…)` makes them the text parameter.

**Do:** add `"encoding/json"` to the imports of `search.go`, and:

```go
// TagsOf returns the tags of the given media rows, keyed by media id.
func (s *Store) TagsOf(ctx context.Context, ids []int64) (map[int64][]string, error) {
	list, err := json.Marshal(ids) // [1,2,3]: json_each turns it into rows
	if err != nil {
		return nil, err
	}
	return s.tagMap(ctx, `
		SELECT mt.media_id, t.name
		FROM media_tags mt
		JOIN tags t ON t.id = mt.tag_id
		WHERE mt.media_id IN (SELECT value FROM json_each(?))
		ORDER BY t.name COLLATE NOCASE`, string(list))
}
```

It reuses `tagMap` from Phase 4.

✅ `go build ./...` works.

### Round 5: test the index and the search

Now the index and the search can be tested together. Each step of the test changes something and checks that the search follows.

**Do:**
1. Create `internal/store/index_test.go`:
   ```go
   package store

   import (
   	"path/filepath"
   	"slices"
   	"testing"
   )

   // searchNames runs a search and returns the names of the media it finds.
   func searchNames(t *testing.T, st *Store, text string, withHidden bool) []string {
   	t.Helper()
   	q, err := ParseQuery(text)
   	if err != nil {
   		t.Fatal(err)
   	}
   	q.WithHidden = withHidden
   	list, err := st.Search(t.Context(), q, nil, 100)
   	if err != nil {
   		t.Fatal(err)
   	}
   	var names []string
   	for _, m := range list {
   		names = append(names, m.Name)
   	}
   	return names
   }

   // rootID returns the id of the root folder "/".
   func rootID(t *testing.T, st *Store) int64 {
   	t.Helper()
   	root, err := st.FolderByPath(t.Context(), "/")
   	if err != nil {
   		t.Fatal(err)
   	}
   	return root.ID
   }

   func TestSearchIndexFollowsChanges(t *testing.T) {
   	st := openTest(t)
   	ctx := t.Context()
   	y2020 := addFolder(t, st, rootID(t, st), "/2020", "2020")
   	y2021 := addFolder(t, st, rootID(t, st), "/2021", "2021")
   	x := addMedia(t, st, y2020, "IMG_1234.jpg")
   	want := []string{"IMG_1234.jpg"}

   	// The file name and the folder path are in the index from the start.
   	if got := searchNames(t, st, "img", false); !slices.Equal(got, want) {
   		t.Errorf("search img = %v, want %v", got, want)
   	}
   	if got := searchNames(t, st, "2020", false); !slices.Equal(got, want) {
   		t.Errorf("search 2020 = %v, want %v", got, want)
   	}

   	// Tags on the photo
   	inTx(t, st, func(tx *Tx) error { return tx.AddMediaTag(ctx, x, "beach") })
   	if got := searchNames(t, st, "tag:beach", false); !slices.Equal(got, want) {
   		t.Errorf("after AddMediaTag: %v, want %v", got, want)
   	}
   	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, nil) })
   	if got := searchNames(t, st, "tag:beach", false); got != nil {
   		t.Errorf("after SetMediaTags(nil): %v, want nothing", got)
   	}

   	// Tags on its folder count for the photo, and find the folder itself.
   	inTx(t, st, func(tx *Tx) error { return tx.SetFolderTags(ctx, y2020, []string{"kona"}) })
   	if got := searchNames(t, st, "tag:kona", false); !slices.Equal(got, want) {
   		t.Errorf("after SetFolderTags: %v, want %v", got, want)
   	}
   	folders, err := st.SearchFolders(ctx, Query{Tags: []string{"kona"}})
   	if err != nil {
   		t.Fatal(err)
   	}
   	if len(folders) != 1 || folders[0].Path != "/2020" {
   		t.Errorf("SearchFolders tag:kona = %v, want /2020", folders)
   	}

   	// Moved to another folder: new path, and the old folder's tags no longer count.
   	inTx(t, st, func(tx *Tx) error { return tx.MoveMedia(ctx, x, y2021, "IMG_1234.jpg", 0) })
   	if got := searchNames(t, st, "2021", false); !slices.Equal(got, want) {
   		t.Errorf("after move, search 2021 = %v, want %v", got, want)
   	}
   	if got := searchNames(t, st, "tag:kona", false); got != nil {
   		t.Errorf("after move, tag:kona = %v, want nothing", got)
   	}

   	// Hidden photos are only found with "Show hidden" on.
   	if err := st.HideMedia(ctx, x, 1); err != nil {
   		t.Fatal(err)
   	}
   	if got := searchNames(t, st, "img", false); got != nil {
   		t.Errorf("hidden: %v, want nothing", got)
   	}
   	if got := searchNames(t, st, "img", true); !slices.Equal(got, want) {
   		t.Errorf("hidden, with hidden: %v, want %v", got, want)
   	}

   	// Gone from disk and cleaned up: its search row goes too.
   	inTx(t, st, func(tx *Tx) error {
   		if err := tx.SetMissing(ctx, "media", []int64{x}, 1); err != nil {
   			return err
   		}
   		_, err := tx.DeleteMissing(ctx, 2)
   		return err
   	})
   	var rows int
   	if err := st.db.QueryRowContext(ctx, `SELECT count(*) FROM search WHERE rowid = ?`, x).Scan(&rows); err != nil {
   		t.Fatal(err)
   	}
   	if rows != 0 {
   		t.Errorf("%d search rows left for a deleted photo", rows)
   	}
   }

   func TestFillSearchIndex(t *testing.T) {
   	path := filepath.Join(t.TempDir(), "test.db")
   	st, err := Open(t.Context(), path)
   	if err != nil {
   		t.Fatal(err)
   	}
   	addMedia(t, st, rootID(t, st), "kona.jpg")
   	// Pretend this database was made before the index was kept up to date.
   	if _, err := st.db.ExecContext(t.Context(), `DELETE FROM search`); err != nil {
   		t.Fatal(err)
   	}
   	st.Close()

   	st, err = Open(t.Context(), path) // Open fills the empty index
   	if err != nil {
   		t.Fatal(err)
   	}
   	defer st.Close()
   	if got := searchNames(t, st, "kona", false); !slices.Equal(got, []string{"kona.jpg"}) {
   		t.Errorf("after reopening: %v, want [kona.jpg]", got)
   	}
   }
   ```
   - `rootID` and `searchNames` are small helpers; `addFolder`, `addMedia` and `inTx` come from your Phase 3 and 4 tests.
   - `TestFillSearchIndex` empties the index by hand, closes the database and opens it again, just like your existing database the first time you run this phase.
2. In `search_test.go`, add `"slices"` to the imports, and a paging test. Five photos, two of them taken in the same second, read two at a time:
   ```go
   // addTaken adds a media row taken at the given wall-clock time.
   func addTaken(t *testing.T, st *Store, folderID int64, name string, takenAt int64) int64 {
   	t.Helper()
   	m := Media{FolderID: folderID, Name: name, Kind: "image", Fingerprint: name, TakenAt: takenAt}
   	inTx(t, st, func(tx *Tx) error { return tx.InsertMedia(t.Context(), &m) })
   	return m.ID
   }

   func TestSearchPages(t *testing.T) {
   	st := openTest(t)
   	ctx := t.Context()
   	folder := addFolder(t, st, rootID(t, st), "/2020", "2020")
   	// Five photos; b and c were taken in the same second.
   	for i, name := range []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg"} {
   		taken := int64(1000 + i*10)
   		if name == "c.jpg" {
   			taken = 1010
   		}
   		addTaken(t, st, folder, name, taken)
   	}

   	var got []string
   	var after *Cursor
   	for page := 0; page < 10; page++ {
   		list, err := st.Search(ctx, Query{}, after, 2)
   		if err != nil {
   			t.Fatal(err)
   		}
   		for _, m := range list {
   			got = append(got, m.Name)
   		}
   		if len(list) < 2 {
   			break
   		}
   		last := list[len(list)-1]
   		after = &Cursor{TakenAt: last.TakenAt, ID: last.ID}
   	}
   	// Newest first; b and c share a time, so the higher id (c) comes first.
   	want := []string{"e.jpg", "d.jpg", "c.jpg", "b.jpg", "a.jpg"}
   	if !slices.Equal(got, want) {
   		t.Errorf("pages = %v, want %v", got, want)
   	}
   }
   ```

✅ `go test -race ./internal/store` passes.

<details><summary>Errors you might hit</summary>

- **`SQL logic error: no such column: strand (1)`** (or another word from your search)
  A search word reached FTS5 without quotes, so `zee-strand` was read as syntax. Check that every value goes through `quote()` in `match()`.
- **`SQL logic error: no such column: tag (1)`**
  A typo in a column filter: the column is `tags`, so it's `tags : "kona"`.
- **`SQL logic error: row value misused (1)`**
  The cursor condition compares a pair with one value, like `(m.taken_at, m.id) < ?`. Both sides need two: `(?, ?)`.
- **`sql: converting argument $1 type: unsupported type []int64, a slice of int64`**
  `TagsOf` passed `ids` itself. SQL parameters are single values: pass `string(list)`, the JSON text.
</details>

## Step 5.4: Timeline queries

The timeline asks two things: which days have photos, and how many each (to draw the day headers and placeholders), and then, for the days on screen, the photos themselves.

**Concepts:**
- **`date(m.taken_at, 'unixepoch')`** turns seconds since 1970 into `"2020-01-01"`. `taken_at` is wall-clock time stored as if it were UTC (plan §3.1), and `date()` works in UTC, so a photo taken at 23:59 on New Year's Eve stays on the 31st.
- **`GROUP BY day`** makes one result row per day, and `count(*)` counts the rows in each group.
- **The same filters.** Both use `q.where()`, so a search or "favorites only" filters the timeline too.
- **`json_each` again,** this time with a list of day strings.

**Do:** add to `search.go`:

```go
// DayCount is one day of the timeline and how many photos were taken on it.
type DayCount struct {
	Day   string `json:"day"` // "2020-01-01"
	Count int    `json:"count"`
}

// Days lists the days with media matching q, newest first.
func (s *Store) Days(ctx context.Context, q Query) ([]DayCount, error) {
	where, args := q.where()
	rows, err := s.db.QueryContext(ctx, `
		SELECT date(m.taken_at, 'unixepoch') AS day, count(*)
		FROM media m
		WHERE `+where+`
		GROUP BY day
		ORDER BY day DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var days []DayCount
	for rows.Next() {
		var d DayCount
		if err := rows.Scan(&d.Day, &d.Count); err != nil {
			return nil, err
		}
		days = append(days, d)
	}
	return days, rows.Err()
}

// MediaOnDays lists the media matching q that were taken on one of days
// ("2020-01-01"), newest first.
// shortcut: date() can't use the taken_at index, so this reads every matching row; add a taken_at range if it gets slow.
func (s *Store) MediaOnDays(ctx context.Context, q Query, days []string) ([]Media, error) {
	list, err := json.Marshal(days)
	if err != nil {
		return nil, err
	}
	where, args := q.where()
	args = append(args, string(list))
	return s.queryMedia(ctx, where+` AND date(m.taken_at, 'unixepoch') IN (SELECT value FROM json_each(?))
		ORDER BY m.taken_at DESC, m.id DESC`, args...)
}
```

The `json:"…"` tags on `DayCount` are there because the API will send these structs as they are.

And a test in `search_test.go`, with a photo one second before midnight to check the day boundary:

```go
func TestDays(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	folder := addFolder(t, st, rootID(t, st), "/2020", "2020")
	addTaken(t, st, folder, "morning.jpg", 1577869200)  // 2020-01-01 09:00
	addTaken(t, st, folder, "midnight.jpg", 1577923199) // 2020-01-01 23:59:59
	addTaken(t, st, folder, "next.jpg", 1577923200)     // 2020-01-02 00:00

	days, err := st.Days(ctx, Query{})
	if err != nil {
		t.Fatal(err)
	}
	want := []DayCount{{"2020-01-02", 1}, {"2020-01-01", 2}}
	if !slices.Equal(days, want) {
		t.Errorf("Days = %v, want %v", days, want)
	}

	list, err := st.MediaOnDays(ctx, Query{}, []string{"2020-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "midnight.jpg" || list[1].Name != "morning.jpg" {
		t.Errorf("MediaOnDays = %v, want midnight.jpg then morning.jpg", list)
	}
}
```

✅ `go test -race ./internal/store` passes.

## Step 5.5: The endpoints

Three new endpoints, all reading the same filters from the URL (`?q=`, `?hidden=1`, `?favorites=1`):

| Endpoint | Returns |
|---|---|
| `GET /api/search?q=…&cursor=…` | `{folders, media, next}`: one page; `next` is the cursor of the next page, left out on the last |
| `GET /api/timeline/days?q=…` | `[{day, count}]`, newest first |
| `GET /api/timeline?days=2020-01-01,2019-12-24&q=…` | `[{day, media}]`, the photos of those days |

### Round 1: one `orEmpty` for every list

`orEmpty` from Phase 2 turns a `nil` `[]string` into `[]string{}`, so JSON gets `[]` and not `null`. The new handlers need the same for a list of days and a list of media.

**Concepts:**
- **A generic function.** `func orEmpty[T any](list []T) []T` works for a slice of *any* type `T`: `[]string`, `[]mediaJSON`, `[]store.DayCount`. Go works out `T` from the argument, so the calls don't change. You met type parameters in step 1.6 (`flight.Group[K comparable]`); `any` means "no requirements".

**Do:** in `internal/api/dir.go`, replace `orEmpty` with:

```go
// orEmpty returns list, or an empty list instead of nil, so JSON gets [] and not null.
// [T any] makes it work for a list of anything: tags, media, days.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}
```

✅ `go test ./internal/api` passes: the existing calls work unchanged.

<details><summary>Errors you might hit (later in this step)</summary>

- **`cannot use days (variable of type []store.DayCount) as []string value in argument to orEmpty`**
  `orEmpty` is still the old `[]string` version.
</details>

### Round 2: shared helpers

**Concepts:**
- **One place reads the filters.** `queryFromRequest` turns `?q=`, `?hidden=1` and `?favorites=1` into a `store.Query`. A parse error, like `type:gif`, becomes a 400 with the parser's message.
- **The cursor as text.** The browser gets `"1577880000_812"` and sends it back unchanged; `parseCursor` takes it apart with `strings.Cut` and `strconv.ParseInt`. Anything else is a 400: the cursor comes from the URL, so it's untrusted.
- **`make([]int64, len(list))`** creates a slice of the right length up front; `ids[i] = m.ID` fills it.

**Do:** create `internal/api/search.go`:

```go
package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// pageSize is how many photos one page of search results holds.
const pageSize = 200

// searchResponse is what GET /api/search returns.
type searchResponse struct {
	Folders []folderJSON `json:"folders"` // only on the first page
	Media   []mediaJSON  `json:"media"`
	Next    string       `json:"next,omitempty"` // cursor for the next page; left out on the last page
}

// queryFromRequest reads ?q=, ?hidden=1 and ?favorites=1 into a store.Query.
func queryFromRequest(r *http.Request) (store.Query, error) {
	q, err := store.ParseQuery(r.URL.Query().Get("q"))
	if err != nil {
		return store.Query{}, badRequest(err.Error())
	}
	q.WithHidden = r.URL.Query().Get("hidden") == "1"
	if r.URL.Query().Get("favorites") == "1" {
		q.Favorite = true
	}
	return q, nil
}

// mediaListJSON turns media rows into JSON, with their tags.
func (a *API) mediaListJSON(ctx context.Context, list []store.Media) ([]mediaJSON, error) {
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	tags, err := a.store.TagsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]mediaJSON, 0, len(list))
	for _, m := range list {
		j := toMediaJSON(m)
		j.Tags = orEmpty(tags[m.ID])
		out = append(out, j)
	}
	return out, nil
}

// parseCursor reads a cursor like "1577880000_812": taken_at, then id.
func parseCursor(s string) (store.Cursor, error) {
	taken, id, found := strings.Cut(s, "_")
	t, err1 := strconv.ParseInt(taken, 10, 64)
	n, err2 := strconv.ParseInt(id, 10, 64)
	if !found || err1 != nil || err2 != nil {
		return store.Cursor{}, badRequest("bad cursor")
	}
	return store.Cursor{TakenAt: t, ID: n}, nil
}
```

✅ `go build ./...` works.

### Round 3: `GET /api/search`

**Do:** add `"fmt"` to the imports of `search.go`, and:

```go
// search handles GET /api/search?q=beach+tag:kona&cursor=…&hidden=1&favorites=1
func (a *API) search(w http.ResponseWriter, r *http.Request) error {
	q, err := queryFromRequest(r)
	if err != nil {
		return err
	}
	var after *store.Cursor
	if c := r.URL.Query().Get("cursor"); c != "" {
		cursor, err := parseCursor(c)
		if err != nil {
			return err
		}
		after = &cursor
	}

	list, err := a.store.Search(r.Context(), q, after, pageSize)
	if err != nil {
		return err
	}
	resp := searchResponse{Folders: []folderJSON{}}
	if after == nil {
		folders, err := a.store.SearchFolders(r.Context(), q)
		if err != nil {
			return err
		}
		for _, f := range folders {
			resp.Folders = append(resp.Folders,
				folderJSON{Type: "folder", Name: f.Name, Path: f.Path, Tags: []string{}, Hidden: f.Hidden})
		}
	}
	resp.Media, err = a.mediaListJSON(r.Context(), list)
	if err != nil {
		return err
	}
	if len(list) == pageSize {
		last := list[len(list)-1]
		resp.Next = fmt.Sprintf("%d_%d", last.TakenAt, last.ID)
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}
```

- Folders only come on the first page (`after == nil`).
- A full page (`len(list) == pageSize`) means there may be more, so it gets a `Next` cursor. Exactly 200 results give one empty extra page; that's the price of not counting first.
- Folder tiles in search results don't show their tag cloud: `Tags` is always empty there.

✅ `go build ./...` works.

### Round 4: the two timeline endpoints

**Concepts:**
- **Check everything that comes from the URL.** Each day must parse as `2006-01-02`, and at most 31 days per request, so nobody can ask for ten years in one go.
- **Grouping in Go.** The store returns one sorted list; a `map[string][]mediaJSON` sorts the photos into their days, and the answer lists the days in the order they were asked.
- **Wall-clock time, again.** `time.Unix(m.TakenAt, 0).UTC().Format("2006-01-02")` gives the same day as SQLite's `date(…, 'unixepoch')`, because both read the number as UTC.

**Do:** add `"time"` to the imports, and:

```go
// timelineDays handles GET /api/timeline/days?q=…: [{day, count}], newest first.
func (a *API) timelineDays(w http.ResponseWriter, r *http.Request) error {
	q, err := queryFromRequest(r)
	if err != nil {
		return err
	}
	days, err := a.store.Days(r.Context(), q)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, orEmpty(days))
	return nil
}

// dayJSON is one day of GET /api/timeline.
type dayJSON struct {
	Day   string      `json:"day"`
	Media []mediaJSON `json:"media"`
}

// maxDays is how many days one /api/timeline request may ask for.
const maxDays = 31

// timeline handles GET /api/timeline?days=2020-01-01,2019-12-24&q=…:
// the photos of those days, in the order asked.
func (a *API) timeline(w http.ResponseWriter, r *http.Request) error {
	q, err := queryFromRequest(r)
	if err != nil {
		return err
	}
	days := strings.Split(r.URL.Query().Get("days"), ",")
	if len(days) > maxDays {
		return badRequest(fmt.Sprintf("at most %d days at a time", maxDays))
	}
	for _, d := range days {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return badRequest(fmt.Sprintf("%q is not a day like 2020-01-01", d))
		}
	}

	list, err := a.store.MediaOnDays(r.Context(), q, days)
	if err != nil {
		return err
	}
	media, err := a.mediaListJSON(r.Context(), list)
	if err != nil {
		return err
	}
	byDay := make(map[string][]mediaJSON)
	for _, m := range media {
		day := time.Unix(m.TakenAt, 0).UTC().Format("2006-01-02") // wall clock: read it as UTC
		byDay[day] = append(byDay[day], m)
	}
	resp := make([]dayJSON, 0, len(days))
	for _, d := range days {
		resp = append(resp, dayJSON{Day: d, Media: orEmpty(byDay[d])})
	}
	writeJSON(w, http.StatusOK, resp)
	return nil
}
```

✅ `go build ./...` works.

### Round 5: the routes

**Do:** in `internal/api/api.go`, at the end of `Routes`:

```go
	mux.Handle("GET /api/search", handler(a.search))
	mux.Handle("GET /api/timeline/days", handler(a.timelineDays))
	mux.Handle("GET /api/timeline", handler(a.timeline))
```

`GET /api/timeline` and `GET /api/timeline/days` are two different paths; neither pattern ends in `/`, so neither one swallows the other.

✅ With the server running (`MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser`):

```bash
curl -s 'localhost:3000/api/search?q=img_17' | jq '.media | length'
curl -s 'localhost:3000/api/search?q=2008' | jq '[.folders[].path]'
curl -s 'localhost:3000/api/search?q=camera:canon' | jq '.media | length'
curl -s 'localhost:3000/api/timeline/days' | jq '.[:3]'
curl -s 'localhost:3000/api/search?q=type:gif'   # {"error":"type must be image or video, not \"gif\""}
```

### Round 6: test the endpoints

**Do:** create `internal/api/search_test.go`. It uses `newTestMux`, `get`, `getDir` and `sendJSON` from your earlier API tests:

```go
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// decode reads a JSON answer into v, and fails the test on any other status than 200.
func decode(t *testing.T, mux http.Handler, url string, v any) {
	t.Helper()
	rec := get(mux, url)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d: %s", url, rec.Code, rec.Body)
	}
	if err := json.NewDecoder(rec.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func TestSearch(t *testing.T) {
	mux := newTestMux(t)

	var resp searchResponse
	decode(t, mux, "/api/search?q=sedan", &resp)
	if len(resp.Media) != 1 || !strings.Contains(resp.Media[0].Name, "sedan") {
		t.Errorf("q=sedan found %v", resp.Media)
	}
	if resp.Next != "" {
		t.Errorf("Next = %q on the only page", resp.Next)
	}

	// Folders match their path; media-only filters switch that off.
	decode(t, mux, "/api/search?q=2020", &resp)
	if len(resp.Folders) != 2 {
		t.Errorf("q=2020 found folders %v, want /2020 and /2020/2020-01-01", resp.Folders)
	}
	decode(t, mux, "/api/search?q=2020+type:image", &resp)
	if len(resp.Folders) != 0 || len(resp.Media) == 0 {
		t.Errorf("q=2020 type:image: %d folders, %d media", len(resp.Folders), len(resp.Media))
	}

	// A tag set through the API is found right away.
	a := resp.Media[0]
	if rec := sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `["zee-strand"]`); rec.Code != http.StatusOK {
		t.Fatalf("PUT tags: %d %s", rec.Code, rec.Body)
	}
	decode(t, mux, "/api/search?q="+url.QueryEscape("tag:zee-strand"), &resp)
	if len(resp.Media) != 1 || resp.Media[0].ID != a.ID || len(resp.Media[0].Tags) != 1 {
		t.Errorf("tag:zee-strand found %+v", resp.Media)
	}

	for _, bad := range []string{"q=type:gif", "q=after:june", "cursor=nope"} {
		if rec := get(mux, "/api/search?"+bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, rec.Code)
		}
	}
}

func TestTimeline(t *testing.T) {
	mux := newTestMux(t)
	all := getDir(t, mux, "path=/2020/2020-01-01").Media

	var days []store.DayCount
	decode(t, mux, "/api/timeline/days", &days)
	total := 0
	for _, d := range days {
		total += d.Count
	}
	if total != len(all) {
		t.Errorf("days %v add up to %d, want %d", days, total, len(all))
	}

	var resp []dayJSON
	decode(t, mux, "/api/timeline?days="+days[0].Day, &resp)
	if len(resp) != 1 || resp[0].Day != days[0].Day || len(resp[0].Media) != days[0].Count {
		t.Errorf("timeline for %s = %+v", days[0].Day, resp)
	}

	// Favorites only
	if rec := sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/favorite", all[0].ID), `{"favorite": true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT favorite: %d", rec.Code)
	}
	decode(t, mux, "/api/timeline/days?favorites=1", &days)
	if len(days) != 1 || days[0].Count != 1 {
		t.Errorf("favorite days = %v, want one day with one photo", days)
	}

	tooMany := strings.TrimSuffix(strings.Repeat("2020-01-01,", maxDays+1), ",")
	for _, bad := range []string{"days=", "days=yesterday", "days=" + tooMany} {
		if rec := get(mux, "/api/timeline?"+bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad[:min(len(bad), 30)], rec.Code)
		}
	}
}
```

- `url.QueryEscape("tag:zee-strand")` encodes the `:` for a URL.
- `strings.Repeat` builds 32 days to check the limit.
- `min(…)` is built into Go since 1.21.

✅ `go test -race ./internal/api` passes.

## Step 5.6: The frontend: the search box

The page now has three views:

| View | URL | Shows |
|---|---|---|
| folder | `?path=/2020` | one folder, as before |
| search | `?q=tag:kona` | search results, in the same gallery |
| timeline | `?view=timeline` (`&q=…`, `&favorites=1`) | every day with photos, newest first |

The URL decides which one you see. One function, `route()`, reads it and loads the right view: when the page opens, when you search, and when you press Back.

### Round 1: the API calls

**Concepts:**
- **`URLSearchParams`** builds the `?a=1&b=2` part of a URL and encodes every value for you (`tag:kona` becomes `tag%3Akona`). `new URLSearchParams({ q })` starts from an object; `{ q }` is short for `{ q: q }`.
- **A default value**, `cursor = ''`, is used when the caller leaves that argument out.

**Do:** in `web/js/api.js`, add above `getTags`:

```js
    /**
     * One page of search results.
     * @param {string} q - what was typed in the search box
     * @param {string} cursor - the "next" of the previous page, or '' for the first page
     * @returns {Promise<Object>} {folders, media, next}
     */
    async search(q, cursor, withHidden, onlyFavorites) {
        let url = '/api/search?' + this.filterParams(q, withHidden, onlyFavorites);
        if (cursor) {
            url += `&cursor=${encodeURIComponent(cursor)}`;
        }
        return this.request('GET', url);
    }

    /** The days that have photos, newest first, as [{day, count}]. */
    async getTimelineDays(q, withHidden, onlyFavorites) {
        return this.request('GET', '/api/timeline/days?' + this.filterParams(q, withHidden, onlyFavorites));
    }

    /** The photos of some days ("2020-01-01"), as [{day, media}]. */
    async getTimeline(days, q, withHidden, onlyFavorites) {
        return this.request('GET', `/api/timeline?days=${days.join(',')}&` + this.filterParams(q, withHidden, onlyFavorites));
    }

    /** The ?q=…&hidden=1&favorites=1 part that search and timeline share. */
    filterParams(q, withHidden, onlyFavorites) {
        const params = new URLSearchParams({ q });
        if (withHidden) {
            params.set('hidden', '1');
        }
        if (onlyFavorites) {
            params.set('favorites', '1');
        }
        return params.toString();
    }
```

✅ `node --check web/js/api.js` prints nothing.

### Round 2: the page

**Do:**
1. In `web/index.html`, at the start of `<div class="split">`, before the "Show hidden" checkbox:
   ```html
               <!-- Search; in the timeline it filters the timeline -->
               <form id="search-form" class="search-form">
                   <input type="search" id="search-input" placeholder="beach tag:kona after:2020">
               </form>
               <a href="/?view=timeline">Timeline</a>
               <a href="/?view=timeline&amp;favorites=1">Favorites</a>
   ```
   Timeline and Favorites are plain links: they load the page again with a new URL, and `route()` does the rest. In HTML, `&` inside an attribute is written `&amp;`.
2. Below the `#gallery` div:
   ```html
       <!-- Search results come in pages; this loads the next one -->
       <button id="more-results" class="action-btn more-results" hidden>More results</button>

       <!-- The timeline: one section per day, filled in as you scroll -->
       <div id="timeline" class="timeline" hidden></div>
   ```
3. At the end of `web/css/main.css`:
   ```css
   .search-form input {
       background-color: #222;
       color: #eee;
       border: 1px solid #444;
       border-radius: 4px;
       padding: 7px 10px;
       width: 16em;
   }

   /* The justified layout puts display: block on the gallery itself, which beats
      the hidden attribute; !important beats that again. */
   #gallery[hidden],
   .more-results[hidden] {
       display: none !important;
   }

   .more-results {
       margin: 10px auto 30px;
   }

   .timeline-header {
       padding: 20px 20px 0;
       font-weight: 500;
       color: #ccc;
   }

   .timeline-empty {
       padding: 40px 20px;
       color: #999;
   }
   ```
   The `!important` is the same story as Phase 4's tag bar: the justified layout sets `display: block` on the gallery *as an inline style*, which beats the `hidden` attribute. `!important` beats the inline style.

✅ Reload: the search box and the two links are in the top bar. They don't do anything yet.

### Round 3: `route()` and switching views

**Concepts:**
- **`history.pushState(state, '', url)`** changes the URL in the address bar *without* loading a page, and adds a step to the Back history. Back fires a **`popstate`** event instead of loading a page; the app answers it by calling `route()` again.
- **One source of truth.** Every way of getting somewhere (typing a search, clicking a folder, pressing Back, opening a bookmark) ends in the same URL, and `route()` reads only the URL. There's no second place that could disagree.
- **`hidden`** on an element hides it. `showView` hides the gallery or the timeline, and stops the timeline's observer (next step) when you leave it.

**Do:** in `web/js/main.js`:
1. Four new fields, at the end of the constructor (before `this.init();`):
   ```js
           this.view = 'folder'; // 'folder', 'search' or 'timeline'
           this.searchQuery = ''; // what the search or the timeline shows, as typed
           this.nextCursor = ''; // where the next page of search results starts
           this.days = []; // timeline: [{day, count, media}], media only once loaded
           this.observer = null; // timeline: tells which days scrolled into view
   ```
2. Add `route()` and `showView()`, right after `setupEventListeners()`:
   ```js
       /**
        * Show what the URL asks for: the timeline (?view=timeline), search
        * results (?q=…), or a folder (?path=…).
        */
       async route() {
           const params = new URLSearchParams(window.location.search);
           const q = params.get('q') || '';
           document.getElementById('search-input').value = q;
           if (params.get('view') === 'timeline') {
               await this.loadTimeline(q);
           } else if (q) {
               await this.loadSearch(q);
           } else {
               await this.loadDirectory(params.get('path') || '/', false);
           }
       }

       /**
        * Switch between the folder view, search results and the timeline.
        * @param {string} view - 'folder', 'search' or 'timeline'
        * @param {string} label - the breadcrumb next to Home; not used for folders
        */
       showView(view, label) {
           if (view !== this.view) {
               this.selected.clear();
               this.lastClicked = -1;
               this.updateSelection();
           }
           this.view = view;
           document.getElementById('gallery').hidden = view === 'timeline';
           document.getElementById('timeline').hidden = view !== 'timeline';
           document.getElementById('more-results').hidden = true;
           if (view !== 'timeline' && this.observer) {
               this.observer.disconnect(); // stop loading days nobody will see
               this.observer = null;
           }
           if (view === 'folder') {
               document.getElementById('search-input').value = ''; // a folder isn't a search
           } else {
               document.getElementById('folder-tags-row').hidden = true;
               this.breadcrumbManager.update([{ name: 'Home', path: '/' }, { name: label, path: '' }], {});
           }
       }
   ```
3. In `init()`, replace `await this.loadDirectory(params.get('path') || '/', false);` with `await this.route();`.
4. The `popstate` listener (Back and Forward) becomes:
   ```js
           window.addEventListener('popstate', () => {
               this.route(); // the URL says which view and which folder or search
           });
   ```
5. In the two checkbox listeners ("Show hidden" and "Favorites only"), and in `deleteFile`, `restoreFile` and `tagSelection`, replace `this.loadDirectory(this.currentPath, false)` with `this.route()` (keep the `await` where there is one). They now reload whatever view you're in.
6. In `loadDirectory`, forget the search and the timeline when you open a folder. Where it builds the new URL:
   ```js
                   url.searchParams.set('path', path);
                   url.searchParams.delete('media');
                   url.searchParams.delete('q'); // a folder is neither search results
                   url.searchParams.delete('view'); // nor the timeline
   ```
   and right after `this.currentPath = path;`:
   ```js
               this.showView('folder');
   ```

✅ Folders work exactly as before, including Back.

### Round 4: search results

**Concepts:**
- **`event.preventDefault()`** on a form's `submit` stops the browser from loading a new page; the app handles it.
- **`stopPropagation()`** on the input's `keydown` keeps the keyboard shortcuts (like **f** for a heart) from reacting while you type, as Phase 4 did for tag inputs.
- **Spread, `[...a, ...b]`,** makes a new list with everything from `a` followed by everything from `b`. "More results" appends the next page that way.
- **`indexOf` instead of arithmetic.** The click handler used to compute the lightbox position as `index - this.currentDirectories.length`. That only works when the tiles are the folders followed by `currentMedia`, in one gallery. The timeline breaks that rule, so look the photo up instead: `this.currentMedia.indexOf(item)` works anywhere, because the tile's `item` is the very object in `currentMedia`.

**Do:** in `main.js`:
1. Add `loadSearch()` after `showView()`:
   ```js
       /**
        * Show search results, in the same gallery as a folder.
        * @param {string} q - what was typed
        * @param {string} cursor - '' for the first page; the "next" of the last page to add the next one
        */
       async loadSearch(q, cursor = '') {
           try {
               this.loadingManager.show();
               this.showView('search', `Search: ${q}`);
               this.searchQuery = q;

               const data = await this.api.search(q, cursor, this.showHidden, this.onlyFavorites);
               if (cursor) {
                   this.currentMedia = [...this.currentMedia, ...data.media]; // one more page
               } else {
                   this.currentDirectories = data.folders;
                   this.currentMedia = data.media;
               }
               this.nextCursor = data.next || '';

               const allItems = [...this.currentDirectories, ...this.currentMedia];
               this.galleryItems = allItems;
               this.galleryRenderer.render(allItems);
               this.updateSelection();
               document.getElementById('more-results').hidden = !this.nextCursor;

               setTimeout(() => {
                   this.mosaicLayout.apply();
               }, 100);
           } catch (error) {
               console.error('Search failed:', error);
               this.showError(`Search failed: ${q}`);
           } finally {
               this.loadingManager.hide();
           }
       }
   ```
2. At the end of `setupEventListeners()`, after the selection-bar listeners:
   ```js
           // The search box: Enter puts ?q= in the URL and shows the results
           const searchInput = document.getElementById('search-input');
           searchInput.addEventListener('keydown', (e) => e.stopPropagation());
           document.getElementById('search-form').addEventListener('submit', (e) => {
               e.preventDefault(); // don't let the browser reload the page
               const q = searchInput.value.trim();
               const url = new URL(window.location);
               url.searchParams.delete('path');
               url.searchParams.delete('media');
               if (q) {
                   url.searchParams.set('q', q);
               } else {
                   url.searchParams.delete('q');
               }
               history.pushState({}, '', url);
               this.route();
           });

           document.getElementById('more-results').addEventListener('click', () => {
               this.loadSearch(this.searchQuery, this.nextCursor);
           });
   ```
3. Replace the gallery's click handler:
   ```js
           this.galleryRenderer.onItemClick = (item, index, event) => {
               const selecting = event.ctrlKey || event.metaKey || event.shiftKey;
               if (item.type !== 'folder' && selecting && this.view !== 'timeline') {
                   this.toggleSelection(item, index, event);
               } else if (item.type === 'folder') {
                   this.loadDirectory(item.path);
               } else {
                   // currentMedia holds the same objects as the tiles, in the same order
                   this.modalManager.open(this.currentMedia, this.currentMedia.indexOf(item));
               }
           };
   ```
   (Selecting with Ctrl or Shift is switched off in the timeline: the tile numbers there aren't one list.)

✅ Type `img_17` in the search box and press Enter:
- the URL becomes `?q=img_17`, the breadcrumb says **Home › Search: img_17**, and the matching photos fill the gallery;
- clicking one opens it in the lightbox;
- typing **f** in the search box doesn't heart anything.

Then search `2008-05`: the folders whose path contains `2008` and `05` come first. Click one, then press Back: you're on the search again. Search `jpg` on a library of more than 200 photos: **More results** appears and adds the rest.

## Step 5.7: The timeline

The timeline draws every day at once, but only as a header and an empty placeholder. Photos are fetched only for days that scroll into view.

### Round 1: lay out one day at a time

The justified layout from Phase 0 always works on `#gallery`. In the timeline every day has its own container.

**Do:** in `web/js/justified.js`:
1. `apply()` gets the container as a parameter, defaulting to the gallery, so existing calls keep working:
   ```js
       /**
        * Apply justified layout to the tiles in container: the gallery, or one day of the timeline
        * @param {HTMLElement} container - the element holding the .thumb tiles
        */
       apply(container = this.gallery) {
           const items = Array.from(container.querySelectorAll('.thumb'));
   ```
   and further down in `apply()`, replace `this.gallery` with `container` in the three lines that set the style and read the width:
   ```js
           container.style.display = 'block';
           container.style.padding = `${this.containerPadding}px`;
           
           // Get container width
           const containerWidth = container.clientWidth - (this.containerPadding * 2);
   ```
   and pass it on: `this.applyRowLayout(rows, container);`.
2. `applyRowLayout(rows)` becomes `applyRowLayout(rows, container)` (add `@param {HTMLElement} container - where the rows go` to its comment), and its last lines become:
   ```js
           // Replace the container's content
           container.innerHTML = '';
           container.appendChild(justifiedContainer);
   ```

✅ Folders and search results still lay out as before.

### Round 2: days with placeholders

**Concepts:**
- **`IntersectionObserver`** watches elements and calls you when they come into view (or leave it). No scroll events, no maths. `rootMargin: '600px'` makes the viewport count as 600 px taller, so a day starts loading just *before* you reach it.
- **A placeholder with roughly the right height** keeps the scrollbar honest: a day with 40 photos takes up about as much room before it loads as after.
- **`toLocaleDateString(undefined, {…, timeZone: 'UTC'})`** writes a date in the browser's language. The day is wall-clock time, like `takenAt` in Phase 2, so it's shown as UTC and never shifted by the browser's time zone.
- **The optional call `?.`**: `this.observer?.disconnect()` does nothing when there's no observer yet.

**Do:** in `main.js`:
1. Add `loadTimeline()` after `loadSearch()`:
   ```js
       /**
        * Show the timeline: one section per day, newest first. Each day starts as
        * an empty placeholder; its photos load when it scrolls into view.
        * @param {string} q - an optional search that filters the timeline
        */
       async loadTimeline(q) {
           try {
               this.loadingManager.show();
               this.showView('timeline', q ? `Timeline: ${q}` : 'Timeline');
               this.searchQuery = q;
               this.currentDirectories = [];
               this.currentMedia = [];

               this.days = await this.api.getTimelineDays(q, this.showHidden, this.onlyFavorites);

               const timeline = document.getElementById('timeline');
               timeline.innerHTML = '';
               if (this.days.length === 0) {
                   timeline.innerHTML = '<p class="timeline-empty">No photos.</p>';
                   return;
               }

               this.observer?.disconnect();
               // rootMargin: start loading a day a bit before it scrolls into view
               this.observer = new IntersectionObserver((entries) => this.loadVisibleDays(entries), { rootMargin: '600px' });
               for (const d of this.days) {
                   const section = document.createElement('section');
                   section.className = 'timeline-day';
                   section.dataset.day = d.day;
                   section.innerHTML = `
                       <h3 class="timeline-header">${formatDay(d.day)} · ${d.count}</h3>
                       <div class="timeline-tiles" style="min-height: ${placeholderHeight(d.count)}px"></div>`;
                   timeline.appendChild(section);
                   this.observer.observe(section);
               }
           } catch (error) {
               console.error('Loading the timeline failed:', error);
               this.showError('Loading the timeline failed');
           } finally {
               this.loadingManager.hide();
           }
       }
   ```
2. And two small helper functions near the bottom of the file, just above the comment `// Initialize app when DOM is loaded`. They're plain functions, not methods, because they don't need the app:
   ```js
   /**
    * "2020-01-01" → "Wednesday, January 1, 2020", in the browser's language.
    * The day is wall-clock time, so it's read and shown as UTC and never shifted.
    */
   function formatDay(day) {
       return new Date(day + 'T00:00:00Z').toLocaleDateString(undefined,
           { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric', timeZone: 'UTC' });
   }

   /** A rough height for a day that hasn't loaded yet, so the scrollbar is about right. */
   function placeholderHeight(count) {
       return Math.ceil(count / 5) * 250;
   }
   ```

✅ Click **Timeline**: one header per day, newest first, with the number of photos, and empty space below each. (It stays empty until the next round.)

### Round 3: load the days you see

**Concepts:**
- **Unobserve what you've started loading,** so a day is fetched once, however often you scroll past it.
- **Batches of 31.** The server takes at most 31 days per request; a loop with `i += 31` and `slice(i, i + 31)` sends them in groups.
- **Stale answers.** While a request is on its way, you may open another view or another search. `const observer = this.observer` at the start, and `observer !== this.observer` after the `await`, tell whether the answer still belongs to the timeline on screen.
- **`flatMap`** maps every day to its list of photos and flattens the lists into one: `this.currentMedia` holds every loaded photo in timeline order, so the lightbox steps from one day into the next.

**Do:** in `main.js`:
1. Add `loadVisibleDays()` and `renderDay()` after `loadTimeline()`:
   ```js
       /**
        * IntersectionObserver callback: load the photos of the days that came into view.
        * @param {IntersectionObserverEntry[]} entries - the sections that came into or left view
        */
       async loadVisibleDays(entries) {
           const observer = this.observer;
           const sections = entries.filter(e => e.isIntersecting).map(e => e.target);
           sections.forEach(section => observer.unobserve(section)); // load each day only once

           // The server takes at most 31 days per request.
           for (let i = 0; i < sections.length; i += 31) {
               const batch = sections.slice(i, i + 31);
               try {
                   const result = await this.api.getTimeline(batch.map(s => s.dataset.day),
                       this.searchQuery, this.showHidden, this.onlyFavorites);
                   if (observer !== this.observer) {
                       return; // the timeline was replaced while we waited
                   }
                   for (const { day, media } of result) {
                       this.renderDay(day, media);
                   }
               } catch (error) {
                   console.error('Loading days failed:', error);
                   batch.forEach(section => observer.observe(section)); // try again when they scroll into view
               }
           }
       }

       /**
        * Put the photos of one day in its section, and lay them out.
        * @param {string} day - "2020-01-01"
        * @param {Object[]} media - its photos, newest first
        */
       renderDay(day, media) {
           const entry = this.days.find(d => d.day === day);
           const tiles = document.querySelector(`.timeline-day[data-day="${day}"] .timeline-tiles`);
           if (!entry || !tiles) {
               return;
           }
           entry.media = media;
           tiles.innerHTML = '';
           tiles.style.minHeight = '';
           media.forEach((item, i) => tiles.appendChild(this.galleryRenderer.createItemElement(item, i)));
           this.mosaicLayout.apply(tiles);

           // The lightbox goes through every loaded day, in timeline order.
           this.currentMedia = this.days.flatMap(d => d.media || []);
       }
   ```
   `renderDay` reuses the gallery's `createItemElement`, so a timeline tile is the same tile as in a folder: heart, right-click side panel, hidden look and all.
2. The window's `resize` listener also lays out the timeline's days again, once resizing stops:
   ```js
           window.addEventListener('resize', () => {
               this.mosaicLayout.refresh();
               // The timeline lays out each day by itself; wait until resizing stops.
               clearTimeout(this.resizeTimer);
               this.resizeTimer = setTimeout(() => {
                   document.querySelectorAll('.timeline-tiles').forEach(tiles => this.mosaicLayout.apply(tiles));
               }, 100);
           });
   ```

✅ Click **Timeline** again:
- the first days fill with photos; scroll down and the next days fill as they come into view;
- open the last photo of a day in the lightbox and press →: you're in the next day;
- type a search in the box while you're in the timeline: the URL keeps `view=timeline`, and only the matching days are left;
- click **Favorites**: just the days with hearted photos, and the "Favorites only" checkbox is ticked;
- click **Home**: back to the folders.

## Step 5.8: The done-check

The plan's done-when: *`tag:kona after:2020` quickly returns the right photos from the full library, and scrolling the timeline from today back to the oldest photo stays smooth.*

✅ On your own library (`MEDIA_DIR=/path/to/your/photos`):
1. Start the server once: your existing database gets its index (step 5.1, round 4). Compare the two counts from that round.
2. Give a folder the tag "kona" (Phase 4), then search `tag:kona after:2020`: every photo in that folder taken in 2020 or later, and nothing else. Try `type:video`, `camera:` with your camera's brand, and `is:favorite`.
3. Search for part of a file name, like `IMG_20`. Search for a folder name.
4. Rename a tagged file on disk, open its folder, then search for the new name: it's found, with its tags.
5. Open the timeline and drag the scrollbar to the bottom: the oldest days load, without loading everything in between. Then scroll back up slowly.
6. Delete a photo found by a search (it disappears from the results); tick **Show hidden** and it's back, greyed out.
7. With `-race`, everything still passes: `go test -race ./...`.

Known limits, fine for now:
- Deleting or restoring in the timeline reloads it from the top.
- A tag on a folder counts for the photos directly in it, not for photos in its subfolders.
- A tag with a space in it can't be searched as one tag (`tag:new york` searches the tag "new" and the word "york").

## Wrap-up

Can you answer these without looking back?
1. Why does every photo's search row have the photo's id as its `rowid`, and every folder's *minus* its id?
2. Why does hiding a photo never touch the search index?
3. Why does `SetMediaTags` call `indexMedia` itself, when every `AddMediaTag` it calls already does?
4. What happens to `zee-strand` in a `MATCH` without quotes, and how does `quote()` prevent it?
5. Why is a cursor `(taken_at, id)` better than `OFFSET` for "More results", and why does it need the `id`?
6. How does a Go slice end up as one SQL parameter in `TagsOf`?
7. Why did the scanner's timing test start failing under `-race`, and why is a bigger gap the right fix rather than a bigger limit?
8. What makes Back work after a search, without the app keeping a history of its own?
9. Why does the click handler use `indexOf` now?

**Where next:** [plan.md](plan.md), Phase 6: the info panel, with camera settings, dimensions and video details from `GET /api/media/{id}`. There's no tutorial for it yet. It's a good phase to do on your own: a store query, a handler, a JSON type, and the side panel.
