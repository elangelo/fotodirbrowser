# Phase 3 tutorial: hide and restore

A companion to [plan.md](plan.md), Phase 3; the API is in plan §3.4. It assumes you've finished [Phase 2](tutorial-phase-2.md).

**By the end:**
- The **Delete** button works, from the side panel and with the Delete key in the lightbox. Like the old PHP version, "delete" only *hides* the photo in the database: the file on disk is never touched, and your photo folder stays read-only.
- A folder whose last visible photo is deleted disappears too, and so does its parent if that's now empty, as in the old `Dal::delete`.
- A **Show hidden** checkbox shows hidden photos and folders, greyed out, and the side panel offers **Restore** for them.
- Every delete and restore is written to the `events` table: an audit log.
- A hidden photo stays hidden when you rename or move the file. A *new* photo arriving in a hidden folder makes the folder visible again.

Every round ends with a ✅ check. Commit after each one, so you can always go back to something that worked.

**Go ideas you'll meet:** a SQLite `INTEGER` read into a Go `bool`, a `bool` as a SQL parameter, `RowsAffected`, walking up a tree with a loop and a pointer that may be `nil`, `RETURNING` (again), building one transaction out of small methods, `204 No Content`, `DELETE` and `POST` routes, writing a test *before* the fix and watching it fail.

**No new packages.** You add one file to `internal/store`, one to `internal/api`, a test file to `internal/scan`, and change the frontend.

The `hidden` columns have been in your schema since Phase 1 (`001_init.sql`), so there's no migration in this phase. Your `/api/dir` queries already leave out hidden rows; until now nothing ever set them.

## Step 3.1: The hidden flag in the store

### Round 1: read `hidden` into the structs

**Concepts:**
- **SQLite has no boolean type.** `hidden` is an `INTEGER` holding `0` or `1`. `database/sql` converts it for you when you `Scan` into a Go `bool`: `0` becomes `false`, `1` becomes `true`. The other way round works too: pass a `bool` as a `?` parameter and SQLite stores `0` or `1`.
- **The column list and the `Scan` call must match,** in number and order. That's why `folderColumns`/`mediaColumns` sit right next to `scanFolder`/`scanMedia`: change one, change the other.

**Do:**
1. In `internal/store/folders.go`, add a field to `Folder`, add the column to `folderColumns`, and read it in `scanFolder`:
   ```go
   	MissingSince *int64 // nil while the directory exists on disk
   	Hidden       bool   // true once nothing visible is left inside
   ```
   ```go
   const folderColumns = `id, parent_id, path, name, mtime, missing_since, hidden`

   func scanFolder(row interface{ Scan(...any) error }) (Folder, error) {
   	var f Folder
   	err := row.Scan(&f.ID, &f.ParentID, &f.Path, &f.Name, &f.MTime, &f.MissingSince, &f.Hidden)
   	return f, err
   }
   ```
2. In `internal/store/media.go`, the same for `Media`. Add the field after `MissingSince`:
   ```go
   	Hidden       bool   // "deleted" in the web page; the file itself stays
   ```
   then `m.hidden` in `mediaColumns`, just before `mediaPath` (it stays one long line), and `&m.Hidden` in `scanMedia`, just before `&m.Path`:
   ```go
   const mediaColumns = `m.id, m.folder_id, m.name, m.kind, m.size, m.mtime, m.fingerprint, m.width, m.height, m.orientation, m.taken_at, m.duration, m.camera, m.missing_since, m.hidden, ` + mediaPath

   func scanMedia(row interface{ Scan(...any) error }) (Media, error) {
   	var m Media
   	err := row.Scan(&m.ID, &m.FolderID, &m.Name, &m.Kind, &m.Size, &m.MTime, &m.Fingerprint,
   		&m.Width, &m.Height, &m.Orientation, &m.TakenAt, &m.Duration, &m.Camera, &m.MissingSince, &m.Hidden, &m.Path)
   	return m, err
   }
   ```

✅ `go build ./...` works and `go test ./internal/store` passes.

<details><summary>Errors you might hit</summary>

- **`sql: expected 16 destination arguments in Scan, not 15`**
  You added `m.hidden` to `mediaColumns` but not `&m.Hidden` to `scanMedia` (or the other way round). The query returns one column more than `Scan` has places for.
</details>

### Round 2: lists with or without hidden rows

`VisibleChildFolders` and `VisibleMedia` always leave hidden rows out. With **Show hidden** switched on, the page wants them too, marked so it can grey them out. Both functions get one more parameter, `withHidden`.

**Concepts:**
- **`(hidden = 0 OR ?)` with a `bool` parameter.** When `withHidden` is `false`, the `?` becomes `0` and the condition is just `hidden = 0`. When it's `true`, the `?` becomes `1`, so the `OR` is always true and hidden rows are included. One query instead of two.
- **Parameters of the same type can share their type:** `byName, withHidden bool` means both are `bool`. You've seen this before in `size, mtime int64`.

**Do:**
1. In `folders.go`, replace `VisibleChildFolders`:
   ```go
   // VisibleChildFolders lists the subfolders the web page shows, sorted by name:
   // the ones on disk, and of those only the ones that aren't hidden unless withHidden is true.
   func (s *Store) VisibleChildFolders(ctx context.Context, parentID int64, withHidden bool) ([]Folder, error) {
   	return s.queryFolders(ctx,
   		`parent_id = ? AND missing_since IS NULL AND (hidden = 0 OR ?) ORDER BY name COLLATE NOCASE`,
   		parentID, withHidden)
   }
   ```
2. In `media.go`, replace `VisibleMedia`:
   ```go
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
   ```
3. Still in `media.go`, `MediaByID` must find hidden rows too. Otherwise the thumbnail of a hidden photo would be a 404 with **Show hidden** on, and **Restore** couldn't find the photo it should restore. Remove `AND m.hidden = 0` from its query, and update its comment:
   ```go
   // MediaByID finds one media row by its id: any file on disk, hidden or not,
   // so that hidden photos can still be shown and restored.
   func (s *Store) MediaByID(ctx context.Context, id int64) (Media, error) {
   	list, err := s.queryMedia(ctx, `m.id = ? AND m.missing_since IS NULL`, id)
   ```
4. `go build ./...` now fails in `internal/api/dir.go` (see the errors box): the three calls pass one argument too few. For now, add `false` as the last argument to each of them. Step 3.3 replaces those `false`s with the real setting.
   ```go
   siblings, err := a.store.VisibleChildFolders(r.Context(), *folder.ParentID, false)
   ```
   ```go
   children, err := a.store.VisibleChildFolders(r.Context(), folder.ID, false)
   ```
   ```go
   list, err := a.store.VisibleMedia(r.Context(), folder.ID, byName, false)
   ```

✅ `go build ./...` works, and `go test ./...` passes: nothing behaves differently yet.

<details><summary>Errors you might hit</summary>

- **`not enough arguments in call to a.store.VisibleChildFolders` … `have (context.Context, int64)` … `want (context.Context, int64, bool)`**
  Expected after changing the signature: Go makes you update every caller. That's item 4.
</details>

## Step 3.2: Hide and restore, in one transaction

A "delete" changes several rows: the photo, maybe its folder and the folders above it, plus a row in `events`. Either all of that happens, or none of it. That's a job for one transaction, `WithTx`, built from small `Tx` methods like the scanner's.

### Round 1: hide one row, and log it

**Concepts:**
- **`res.RowsAffected()`** says how many rows an `UPDATE` changed. Zero means there was no such row (or it's gone from disk): that becomes `ErrNotFound`, which your API already turns into a 404.
- **`events`** is the audit log table from Phase 1. The scanner writes `removed` rows into it; now you add `hidden` and `restored`.

**Do:** create `internal/store/hide.go`:

```go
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
```

and add `LogEvent` at the end of the same file:

```go
// LogEvent writes one row to the events table, the audit log.
func (t *Tx) LogEvent(ctx context.Context, at int64, op, path string) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO events (at, op, path) VALUES (?, ?, ?)`, at, op, path)
	return err
}
```

✅ `go build ./...` works.

### Round 2: hide folders that became empty

When the last visible photo in `/2020/2020-01-01` is hidden, that folder should disappear from `/2020`. And if `/2020` now shows nothing either, it should disappear from `/` too. The root is never hidden.

**Concepts:**
- **Walking up a tree with a loop.** `for { … }` without a condition loops until a `return`. Each round handles one folder, then moves on to its parent.
- **`parent_id` is `NULL` for the root,** so it's read into a `*int64`: `nil` means "this is the root, stop". Reading it into a plain `int64` fails at the root (see the errors box).
- **Subqueries.** `(SELECT count(*) FROM media WHERE folder_id = f.id AND …)` counts inside the outer query, for the folder `f` it's looking at. Two counts added up give "how much is still visible in here".

**Do:** add to `hide.go`:

```go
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
```

Read it once more as a sentence: *"Look at this folder. If it's the root, or something in it is still visible, stop. Otherwise hide it, and repeat for its parent."*

✅ `go build ./...` works.

<details><summary>Errors you might hit</summary>

- **`sql: Scan error on column index 0, name "parent_id": converting NULL to int64 is unsupported`**
  `parentID` is declared as `int64` instead of `*int64`. The root's `parent_id` is `NULL`, and only a pointer can hold "nothing".
</details>

### Round 3: unhide a folder and everything above it

Restoring a photo in a hidden folder must make the folder visible again, and its parent, all the way up. Otherwise you'd restore a photo nobody can find.

**Do:** write `UnhideFolders` yourself, in `hide.go`:

```go
// UnhideFolders shows folderID and every folder above it again.
func (t *Tx) UnhideFolders(ctx context.Context, folderID int64) error {
	// your code
}
```

**Hint:** it's the same loop as `HideEmptyFolders`, but simpler: there's nothing to count, every folder on the way up gets `hidden = 0`. `UPDATE … RETURNING parent_id` sets the flag *and* tells you the parent in one statement; you used `RETURNING id` the same way in `UpsertFolder`.

<details><summary>Spoiler: UnhideFolders</summary>

```go
// UnhideFolders shows folderID and every folder above it again.
func (t *Tx) UnhideFolders(ctx context.Context, folderID int64) error {
	for {
		var parentID *int64
		err := t.tx.QueryRowContext(ctx,
			`UPDATE folders SET hidden = 0 WHERE id = ? RETURNING parent_id`, folderID).Scan(&parentID)
		if err != nil {
			return err
		}
		if parentID == nil {
			return nil // that was the root
		}
		folderID = *parentID
	}
}
```
</details>

✅ `go build ./...` works.

### Round 4: `HideMedia` and `RestoreMedia`

Now put the pieces together, each in one transaction.

**Concepts:**
- **Read first, then write.** `MediaByID` runs *before* the transaction: it finds the photo's folder and path (for the log), and it's the place a wrong id turns into `ErrNotFound`. The transaction itself only writes.
- **All or nothing.** If `HideEmptyFolders` fails halfway, `WithTx` rolls back, and the photo isn't hidden and nothing is logged either. You never end up with a hidden photo in a folder that should have disappeared but didn't.
- **`now` as a parameter** instead of calling `time.Now()` inside: the caller decides the time, and tests can pass a fixed number. The scanner's `DeleteMissing` works the same way.

**Do:** add `HideMedia` to `hide.go`:

```go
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
```

Then write `RestoreMedia(ctx context.Context, id, now int64) error` yourself. It's the mirror image:
- `SetMediaHidden(…, false)`;
- an event `"restored"`;
- `UnhideFolders` on the photo's folder.

<details><summary>Spoiler: RestoreMedia</summary>

```go
// RestoreMedia undoes HideMedia: the photo, its folder and the folders above
// it are shown again.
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
```
</details>

✅ `go build ./...` works.

### Round 5: test it

The test builds a tiny tree by hand: `/2020` with two day folders, `a` and `b`, each holding one photo. Then it hides and restores, and checks what's visible after every step.

**Concepts:**
- **Test helpers return what you need next.** `addFolder` returns the new folder's id, so the next call can put something inside it.
- **`st.db` from a test.** The test file is in `package store`, so it can use the unexported `db` field to read the `events` table directly. Code outside the package can't.
- **`op || ' ' || path`** glues text together in SQL, like `+` on strings in Go.

**Do:** create `internal/store/hide_test.go`:

```go
package store

import (
	"errors"
	"slices"
	"testing"
)

// addFolder creates a folder row below parentID and returns its id.
func addFolder(t *testing.T, st *Store, parentID int64, path, name string) int64 {
	t.Helper()
	f := Folder{ParentID: &parentID, Path: path, Name: name}
	err := st.WithTx(t.Context(), func(tx *Tx) error { return tx.UpsertFolder(t.Context(), &f) })
	if err != nil {
		t.Fatal(err)
	}
	return f.ID
}

// addMedia creates a media row in folderID and returns its id.
func addMedia(t *testing.T, st *Store, folderID int64, name string) int64 {
	t.Helper()
	m := Media{FolderID: folderID, Name: name, Kind: "image", Fingerprint: name}
	err := st.WithTx(t.Context(), func(tx *Tx) error { return tx.InsertMedia(t.Context(), &m) })
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// visibleNames lists the names of the visible subfolders of parentID.
func visibleNames(t *testing.T, st *Store, parentID int64) []string {
	t.Helper()
	folders, err := st.VisibleChildFolders(t.Context(), parentID, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range folders {
		names = append(names, f.Name)
	}
	return names
}

func TestHideAndRestore(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	year := addFolder(t, st, root.ID, "/2020", "2020")
	dayA := addFolder(t, st, year, "/2020/a", "a")
	dayB := addFolder(t, st, year, "/2020/b", "b")
	x := addMedia(t, st, dayA, "x.jpg")
	y := addMedia(t, st, dayB, "y.jpg")

	// Hiding the only photo in a hides a, but 2020 still shows b.
	if err := st.HideMedia(ctx, x, 100); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, year); !slices.Equal(got, []string{"b"}) {
		t.Errorf("after hiding x: folders in 2020 = %v, want [b]", got)
	}
	if got := visibleNames(t, st, root.ID); !slices.Equal(got, []string{"2020"}) {
		t.Errorf("after hiding x: folders in / = %v, want [2020]", got)
	}
	shown, err := st.VisibleMedia(ctx, dayA, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || !shown[0].Hidden {
		t.Errorf("with hidden: %+v, want x marked hidden", shown)
	}

	// Hiding y empties b, and then 2020. The root is never hidden.
	if err := st.HideMedia(ctx, y, 101); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, root.ID); len(got) != 0 {
		t.Errorf("after hiding y: folders in / = %v, want none", got)
	}

	// Restoring x brings back a and 2020, but not b.
	if err := st.RestoreMedia(ctx, x, 102); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, year); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after restoring x: folders in 2020 = %v, want [a]", got)
	}
	if got := visibleNames(t, st, root.ID); !slices.Equal(got, []string{"2020"}) {
		t.Errorf("after restoring x: folders in / = %v, want [2020]", got)
	}

	// Every change is in the audit log.
	var ops []string
	rows, err := st.db.QueryContext(ctx, `SELECT op || ' ' || path FROM events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var op string
		if err := rows.Scan(&op); err != nil {
			t.Fatal(err)
		}
		ops = append(ops, op)
	}
	want := []string{"hidden /2020/a/x.jpg", "hidden /2020/b/y.jpg", "restored /2020/a/x.jpg"}
	if !slices.Equal(ops, want) {
		t.Errorf("events = %v, want %v", ops, want)
	}

	if err := st.HideMedia(ctx, 999, 103); !errors.Is(err, ErrNotFound) {
		t.Errorf("hiding id 999: err = %v, want ErrNotFound", err)
	}
}
```

✅ `go test ./internal/store -run TestHideAndRestore -v` passes.

Then break something on purpose, to see that the test notices: in `HideEmptyFolders`, change `visible > 0` to `visible > 1`. The test fails with `after hiding x: folders in / = [], want [2020]`: `2020` was hidden while it still showed `b`. Undo the change.

## Step 3.3: The endpoints

### Round 1: share the id parsing

`file.go` already reads `{id}` from the URL in `mediaFromRequest`. The two new handlers need the same, but not the media lookup that follows. Split the parsing out so all three share it.

**Do:**
1. Create `internal/api/hide.go` with the helper:
   ```go
   package api

   import (
   	"net/http"
   	"strconv"
   )

   // idFromRequest reads {id} from the URL.
   func idFromRequest(r *http.Request) (int64, error) {
   	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
   	if err != nil {
   		return 0, badRequest("id must be a number")
   	}
   	return id, nil
   }
   ```
2. In `file.go`, let `mediaFromRequest` use it, and remove `"strconv"` from that file's imports:
   ```go
   // mediaFromRequest reads {id} from the URL and looks up that media row.
   func (a *API) mediaFromRequest(r *http.Request) (store.Media, error) {
   	id, err := idFromRequest(r)
   	if err != nil {
   		return store.Media{}, err
   	}
   	return a.store.MediaByID(r.Context(), id)
   }
   ```

✅ `go build ./...` works, and `go test ./internal/api` still passes: `/api/file/abc` is still a 400.

### Round 2: `DELETE` and `restore`

**Concepts:**
- **The HTTP method says what happens.** `DELETE /api/media/{id}` is "remove this", `POST /api/media/{id}/restore` is "do the restore action". Both change something, so neither is a `GET`: browsers and proxies may repeat or prefetch a `GET`, never a `DELETE` or `POST`.
- **`204 No Content`:** "done, and there's nothing to send back". `w.WriteHeader(http.StatusNoContent)` without any `Write`. The frontend only checks `response.ok`, which is true for every 2xx status.
- **Before you add the route,** a `DELETE` gets `405 Method Not Allowed` with `Allow: GET, HEAD`. Your frontend has been sending exactly that since Phase 2. Why 405 and not 404? The frontend route `GET /` matches *every* path, just only for `GET`, so the router knows the path exists but not with that method.

**Do:**
1. Add both handlers to `internal/api/hide.go`, and add `"time"` to its imports:
   ```go
   // hide handles DELETE /api/media/{id}: the web page's "delete".
   // Only the database changes; the file on disk stays where it is.
   func (a *API) hide(w http.ResponseWriter, r *http.Request) error {
   	id, err := idFromRequest(r)
   	if err != nil {
   		return err
   	}
   	if err := a.store.HideMedia(r.Context(), id, time.Now().Unix()); err != nil {
   		return err
   	}
   	w.WriteHeader(http.StatusNoContent) // 204: done, nothing to send back
   	return nil
   }

   // restore handles POST /api/media/{id}/restore: undo a delete.
   func (a *API) restore(w http.ResponseWriter, r *http.Request) error {
   	id, err := idFromRequest(r)
   	if err != nil {
   		return err
   	}
   	if err := a.store.RestoreMedia(r.Context(), id, time.Now().Unix()); err != nil {
   		return err
   	}
   	w.WriteHeader(http.StatusNoContent)
   	return nil
   }
   ```
2. In `api.go`, register them in `Routes`:
   ```go
   	mux.Handle("DELETE /api/media/{id}", handler(a.hide))
   	mux.Handle("POST /api/media/{id}/restore", handler(a.restore))
   ```

✅ With the server running (`MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser`), take a photo id from `curl -s 'localhost:3000/api/dir?path=/2020/2020-01-01' | jq '.media[].id'`, then:

```bash
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE localhost:3000/api/media/188           # 204
curl -s 'localhost:3000/api/dir?path=/2020/2020-01-01' | jq '.media | length'            # one less
curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:3000/api/media/188/restore    # 204
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE localhost:3000/api/media/999999        # 404
curl -s -o /dev/null -w '%{http_code}\n' -X DELETE localhost:3000/api/media/abc           # 400
```

Use your own id instead of `188`.

### Round 3: `?hidden=1` in `/api/dir`

**Concepts:**
- **`omitempty` on a `bool`** leaves the field out when it's `false`. Normal answers stay exactly as they were; only hidden items get `"hidden": true`.
- **The folder you're *in* is always shown,** even if it's hidden. If you delete the last photo of the folder you're looking at and press F5, you still see that (now empty) folder instead of a 404. Only the *lists* of subfolders and photos filter hidden items.

**Do:** in `internal/api/dir.go`:
1. Add a `Hidden` field to both JSON types:
   ```go
   type folderJSON struct {
   	Type   string   `json:"type"` // always "folder"
   	Name   string   `json:"name"`
   	Path   string   `json:"path"`
   	Tags   []string `json:"tags"`
   	Hidden bool     `json:"hidden,omitempty"` // only ever true with ?hidden=1
   }
   ```
   ```go
   	Hidden   bool    `json:"hidden,omitempty"`  // only ever true with ?hidden=1
   ```
   The second line goes at the end of `mediaJSON`. In `toMediaJSON`, add `Hidden: m.Hidden,` next to the other fields.
2. In `dir`, read the setting, right after the `sort` switch, and update the comment above the function to mention it:
   ```go
   	withHidden := r.URL.Query().Get("hidden") == "1" // "show hidden" is switched on
   ```
3. Replace the three temporary `false`s from step 3.1 with `withHidden`.
4. Where the subfolders are added to the answer, pass the flag along:
   ```go
   		resp.Folders = append(resp.Folders,
   			folderJSON{Type: "folder", Name: c.Name, Path: c.Path, Tags: []string{}, Hidden: c.Hidden})
   ```

✅ After a `DELETE` like in round 2:
```bash
curl -s 'localhost:3000/api/dir?path=/2020/2020-01-01&hidden=1' | jq '.media[] | {name, hidden}'
```
lists every photo again, the deleted one with `"hidden": true`. Without `&hidden=1` it's missing.

### Round 4: test the endpoints

**Concepts:**
- **A helper for any method.** `get` from Phase 2 only sends `GET`s; `send` takes the method as a parameter.
- **A table of status codes,** like the ones in `TestDir` and `TestFile`, but now each row also has its method.

**Do:** create `internal/api/hide_test.go`:

```go
package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// send sends a request with any method to mux and returns the status code.
func send(mux http.Handler, method, url string) int {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, url, nil))
	return rec.Code
}

func TestHideRestore(t *testing.T) {
	mux := newTestMux(t)
	day := "path=/2020/2020-01-01"
	media := getDir(t, mux, day).Media
	first := media[0]

	// Delete one: it disappears, but "show hidden" still lists it.
	if got := send(mux, "DELETE", fmt.Sprintf("/api/media/%d", first.ID)); got != http.StatusNoContent {
		t.Fatalf("DELETE: status %d, want 204", got)
	}
	if got := len(getDir(t, mux, day).Media); got != len(media)-1 {
		t.Errorf("after DELETE: %d media, want %d", got, len(media)-1)
	}
	withHidden := getDir(t, mux, day+"&hidden=1").Media
	if len(withHidden) != len(media) {
		t.Errorf("with hidden=1: %d media, want %d", len(withHidden), len(media))
	}
	// The file of a hidden photo can still be shown, so it can be restored.
	if got := send(mux, "GET", fmt.Sprintf("/api/file/%d", first.ID)); got != http.StatusOK {
		t.Errorf("file of a hidden photo: status %d, want 200", got)
	}

	// Delete the rest: the day folder is hidden, and so is 2020.
	for _, m := range media[1:] {
		if got := send(mux, "DELETE", fmt.Sprintf("/api/media/%d", m.ID)); got != http.StatusNoContent {
			t.Fatalf("DELETE %s: status %d", m.Name, got)
		}
	}
	if folders := getDir(t, mux, "path=/2020").Folders; len(folders) != 0 {
		t.Errorf("2020 still shows %v", folders)
	}
	for _, f := range getDir(t, mux, "path=/").Folders {
		if f.Name == "2020" {
			t.Errorf("2020 is still listed in /")
		}
	}
	if folders := getDir(t, mux, "path=/2020&hidden=1").Folders; len(folders) != 1 || !folders[0].Hidden {
		t.Errorf("with hidden=1: %+v, want the day folder, marked hidden", folders)
	}

	// Restore one: the day folder is back.
	if got := send(mux, "POST", fmt.Sprintf("/api/media/%d/restore", first.ID)); got != http.StatusNoContent {
		t.Fatalf("restore: status %d, want 204", got)
	}
	if folders := getDir(t, mux, "path=/2020").Folders; len(folders) != 1 {
		t.Errorf("after restore: 2020 shows %v, want the day folder", folders)
	}

	tests := []struct {
		method, url string
		want        int
	}{
		{"DELETE", "/api/media/abc", http.StatusBadRequest},
		{"DELETE", "/api/media/999999", http.StatusNotFound},
		{"POST", "/api/media/999999/restore", http.StatusNotFound},
		{"GET", fmt.Sprintf("/api/media/%d", first.ID), http.StatusMethodNotAllowed},
	}
	for _, tc := range tests {
		if got := send(mux, tc.method, tc.url); got != tc.want {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.url, got, tc.want)
		}
	}
}
```

It uses `newTestMux` and `getDir` from `api_test.go`: three photos and (if ffmpeg is installed) a video in `/2020/2020-01-01`, plus empty folders `2019` and `2021`.

✅ `go test ./internal/api -run TestHideRestore -v` passes.

## Step 3.4: Hidden photos and the scanner

The scanner runs every few hours and every time a folder is opened. It must not undo a delete, and it must not hide new photos.

### Round 1: a renamed photo stays hidden

When you rename `a.jpg` to `c.jpg` on disk, the scanner recognizes it by its fingerprint and re-points the old row with `MoveMedia` (Phase 1). `MoveMedia` only changes `folder_id`, `name` and `mtime`, so `hidden` stays as it was. Nothing to change; a test proves it and keeps it that way.

**Do:** create `internal/scan/hidden_test.go` with the first test:

```go
package scan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHiddenSurvivesRename(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.writeFile(t, "2020/b.jpg", "photo b")
	ts.scan(t)
	a := ts.media(t, "/2020")["a.jpg"]
	if err := ts.st.HideMedia(t.Context(), a.ID, 1); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/c.jpg")); err != nil {
		t.Fatal(err)
	}
	ts.scan(t)

	c := ts.media(t, "/2020")["c.jpg"]
	if c.ID != a.ID || !c.Hidden {
		t.Errorf("after rename: id %d hidden %v, want id %d still hidden", c.ID, c.Hidden, a.ID)
	}
}
```

✅ `go test ./internal/scan -run TestHiddenSurvivesRename -v` passes right away.

### Round 2: a new photo in a hidden folder (test first)

Suppose you deleted every photo of a day, so its folder is hidden, and later another photo of that day is copied in. It gets a normal, visible row, but nobody sees it: its folder is still hidden.

This time, write the test **first**, watch it fail, and only then fix the code. A test that has never failed might not test anything.

**Do:**
1. Add the second test to `hidden_test.go`:
   ```go
   func TestNewPhotoUnhidesFolder(t *testing.T) {
   	ts := newTestScanner(t)
   	ts.writeFile(t, "2020/2020-01-01/a.jpg", "photo a")
   	ts.scan(t)
   	a := ts.media(t, "/2020/2020-01-01")["a.jpg"]
   	if err := ts.st.HideMedia(t.Context(), a.ID, 1); err != nil {
   		t.Fatal(err)
   	}
   	if f, _ := ts.st.FolderByPath(t.Context(), "/2020"); !f.Hidden {
   		t.Fatal("2020 should be hidden after hiding its only photo")
   	}

   	ts.writeFile(t, "2020/2020-01-01/b.jpg", "photo b")
   	ts.scan(t)

   	for _, p := range []string{"/2020", "/2020/2020-01-01"} {
   		f, err := ts.st.FolderByPath(t.Context(), p)
   		if err != nil {
   			t.Fatal(err)
   		}
   		if f.Hidden {
   			t.Errorf("%s is still hidden after a new photo arrived", p)
   		}
   	}
   	if !ts.media(t, "/2020/2020-01-01")["a.jpg"].Hidden {
   		t.Error("a.jpg should stay hidden")
   	}
   }
   ```
2. Run `go test ./internal/scan -run TestNewPhotoUnhidesFolder -v`. It fails:
   ```
   hidden_test.go:51: /2020 is still hidden after a new photo arrived
   hidden_test.go:51: /2020/2020-01-01 is still hidden after a new photo arrived
   ```
3. Now the fix. In `internal/scan/scanner.go`, in `reconcile`, the transaction that writes the jobs: remember whether a visible photo arrived, and if so, unhide the folder and everything above it with the `UnhideFolders` you wrote in step 3.2. Replace the start of that transaction (the `WithTx` line and the loop over `jobs`) with:
   ```go
   	err = s.store.WithTx(ctx, func(tx *store.Tx) error {
   		newVisible := false // did a visible photo arrive here (new, or moved in)?
   		for _, j := range jobs {
   			if err := s.write(ctx, tx, folder.ID, j); err != nil {
   				return err
   			}
   			if j.row == nil && (j.moveFrom == nil || !j.moveFrom.Hidden) {
   				newVisible = true
   			}
   		}
   		if newVisible {
   			// A new photo in a hidden folder must show up: unhide the folder and the ones above it.
   			if err := tx.UnhideFolders(ctx, folder.ID); err != nil {
   				return err
   			}
   		}
   ```
   - **`j.row == nil`** means "no row for this name yet": a new file, or one moved in from elsewhere (`j.moveFrom != nil`).
   - **A moved-in photo that was hidden** stays hidden and doesn't unhide anything; that's the `!j.moveFrom.Hidden`.
   - **Once per folder, not once per photo:** the `newVisible` flag makes it one `UnhideFolders` call per reconcile, even when 300 new photos arrive at once.

✅ `go test ./internal/scan -v` passes, including `TestNewPhotoUnhidesFolder`. Then run everything with the race detector: `go test -race ./...`.

## Step 3.5: The frontend

### Round 1: `api.js`

**Do:** give `getDir` a third parameter:

```js
    /**
     * Get one folder: breadcrumbs, previous/next folder, subfolders and media.
     * @param {string} path - Folder path, e.g. "/2020"
     * @param {string} sort - "taken" (capture time) or "name"
     * @param {boolean} withHidden - also list hidden ("deleted") photos and folders
     * @returns {Promise<Object>} The /api/dir answer
     */
    async getDir(path = '/', sort = 'taken', withHidden = false) {
        let url = `/api/dir?path=${encodeURIComponent(path)}&sort=${sort}`;
        if (withHidden) {
            url += '&hidden=1';
        }
```

`url` changes from `const` to `let`: a `const` can never be assigned again, and the `+=` changes it. The rest of `getDir` stays as it is.

✅ Reload the page: it works as before (the new parameter is `false` unless something passes `true`).

### Round 2: the **Show hidden** checkbox

**Do:**
1. In `web/index.html`, add the checkbox at the start of `<div class="split">`, before the ◀ ▶ buttons:
   ```html
               <!-- Show hidden ("deleted") photos and folders -->
               <label class="show-hidden"><input type="checkbox" id="show-hidden"> Show hidden</label>
   ```
2. In `web/css/main.css`, add these two rules (above `.inactivenavigation` is a good spot):
   ```css
   .show-hidden {
       color: #ccc;
       display: flex;
       align-items: center;
       gap: 6px;
       cursor: pointer;
   }

   /* Hidden ("deleted") items, only shown with "Show hidden" on */
   .hidden-item {
       opacity: 0.4;
   }
   ```
3. In `web/js/main.js`:
   - In the constructor, after `this.currentDirectories = [];`:
     ```js
             this.showHidden = false; // the "Show hidden" checkbox
     ```
   - In `init`, right after `const params = new URLSearchParams(…)`, read the setting from the URL, so a reload or a bookmark keeps it:
     ```js
                 this.showHidden = params.get('hidden') === '1';
                 document.getElementById('show-hidden').checked = this.showHidden;
     ```
   - At the end of `setupEventListeners`, react to the checkbox. `history.replaceState` changes the URL without adding a Back-button entry:
     ```js
             // "Show hidden" checkbox: reload the folder with or without hidden items
             document.getElementById('show-hidden').addEventListener('change', (e) => {
                 this.showHidden = e.target.checked;
                 const url = new URL(window.location);
                 if (this.showHidden) {
                     url.searchParams.set('hidden', '1');
                 } else {
                     url.searchParams.delete('hidden');
                 }
                 history.replaceState(history.state, '', url);
                 this.loadDirectory(this.currentPath, false);
             });
     ```
   - In `loadDirectory`, pass the setting to `getDir`:
     ```js
                 const data = await this.api.getDir(path, 'taken', this.showHidden);
     ```
     `loadDirectory` builds the new URL from the current one, so `&hidden=1` stays in it when you open another folder.

✅ Tick **Show hidden**: the URL gets `&hidden=1`, the page reloads the folder, and if you deleted something with `curl` in step 3.3, it's back. It doesn't look different yet; that's the next round.

### Round 3: grey out hidden tiles

**Do:** in `web/js/gallery.js`, in `createItemElement`, just before `if (item.type === 'folder') {`:

```js
        if (item.hidden) {
            element.classList.add('hidden-item'); // only happens with "Show hidden" on
        }
```

✅ With **Show hidden** on, deleted photos and hidden folders are see-through.

### Round 4: delete and restore from the side panel

`deleteFile` in `main.js` already sends the `DELETE`. After a successful delete it removed the tile by hand, but that's no longer enough: the folder may now be hidden too, and with **Show hidden** on the tile should stay, greyed out. Simplest: reload the folder.

**Do:**
1. In `main.js`, in `deleteFile`, replace everything after the `if (!response.ok) { … }` block, up to the `catch`, with:
   ```js
               this.sidePanelManager.close();
               // Reload: the tile goes away (or turns grey with "Show hidden" on)
               await this.loadDirectory(this.currentPath, false);
   ```
2. Add a `restoreFile` method to the class, just before `showFileInfo(item)`:
   ```js
       async restoreFile(item) {
           try {
               const response = await fetch(`/api/media/${item.id}/restore`, {
                   method: 'POST'
               });
               if (!response.ok) {
                   throw new Error(`HTTP error! status: ${response.status}`);
               }
               this.sidePanelManager.close();
               await this.loadDirectory(this.currentPath, false);
           } catch (error) {
               console.error('Restore failed:', error);
               this.sidePanelManager.showError('Restore failed');
           }
       }
   ```
3. In `setupEventListeners`, after the `onInfo` handler, connect the side panel's Restore button to it:
   ```js
           this.sidePanelManager.onRestore = (item) => {
               this.restoreFile(item);
           };
   ```
4. In `web/index.html`, add the Restore button right after the Delete button (after its `</button>`). The `hidden` attribute hides it until the side panel decides otherwise:
   ```html
                       <button id="action-restore" class="action-btn" hidden>
                           Restore
                       </button>
   ```
5. In `web/css/sidebar.css`, add this rule after the `.action-btn { … }` block. `.action-btn` sets `display: flex`, and a CSS rule beats the browser's built-in "hidden means invisible"; this rule puts it back:
   ```css
   /* display: flex above would otherwise beat the hidden attribute */
   .action-btn[hidden] {
       display: none;
   }
   ```
6. In `web/js/sidebar.js`:
   - in the constructor, after `this.actionInfo = …`:
     ```js
             this.actionRestore = document.getElementById('action-restore');
     ```
     and after `this.onInfo = null;`:
     ```js
             this.onRestore = null;
     ```
   - in `init`, next to the other button listeners:
     ```js
             this.actionRestore.addEventListener('click', () => {
                 if (this.currentItem && this.onRestore) {
                     this.onRestore(this.currentItem);
                 }
             });
     ```
   - in `open(item)`, after `this.sidePanel.classList.add('open');`, show the right button:
     ```js
             // A hidden item gets Restore instead of Delete
             this.actionDelete.hidden = !!item.hidden;
             this.actionRestore.hidden = !item.hidden;
     ```
     `!!item.hidden` turns "maybe undefined" into a real `true`/`false`: visible items have no `hidden` field at all, thanks to `omitempty`.

✅ In the browser:
- Right-click a photo, **Delete**, confirm: the tile disappears.
- Tick **Show hidden**: it's back, greyed out. Right-click it: the panel shows **Restore** instead of **Delete**. Click it: the tile is normal again.

<details><summary>Errors you might hit</summary>

- **The side panel shows both Delete and Restore.** The `.action-btn[hidden]` rule from item 5 is missing, so `display: flex` wins over the `hidden` attribute.
- **Clicking Restore does nothing, and the console is empty.** `onRestore` isn't connected (item 3), so the side panel's click listener finds `this.onRestore` still `null` and does nothing.
</details>

### Round 5: the Delete key in the lightbox

**Do:** in `web/js/keyboard.js`, replace the `Delete` shortcut. In the lightbox it now deletes the photo you're looking at; with the side panel open it works as before:

```js
        this.addShortcut(['Delete'], (e) => {
            if (this.isModalOpen()) {
                // In the lightbox: delete the photo you're looking at
                e.preventDefault();
                const item = this.app?.modalManager?.getCurrentMedia();
                if (item) {
                    this.app.closeModal();
                    this.app.deleteFile(item);
                }
            } else if (this.isSidePanelOpen()) {
                e.preventDefault();
                this.deleteCurrentFile();
            }
        });
```

The lightbox closes first: its list of photos is about to change, and reopening it on a reloaded folder is a feature for another day.

✅ Open a photo in the lightbox, press **Delete**, confirm: the lightbox closes and the photo is gone from the folder.

## Step 3.6: The done-check

The plan's done-when: *delete works like the legacy version, plus undo.*

✅ On your own library (`MEDIA_DIR=/path/to/your/photos`):
1. Open a day folder with a few photos and delete them one by one: from the side panel, and with Delete in the lightbox.
2. After the last one, go up a level (breadcrumb): the day folder is gone. If it was the only day in that year, the year is gone from **Home** too.
3. Tick **Show hidden**: the day folder is back, greyed out. Open it, restore one photo: untick **Show hidden**, and the folder and year are back.
4. On disk, nothing changed: `ls` the day folder, every file is still there.
5. The audit log has every step:
   ```bash
   sqlite3 data/fotodirbrowser.db "select datetime(at, 'unixepoch'), op, path from events where op in ('hidden', 'restored')"
   ```
6. Rename one of the hidden files on disk, and open its folder with **Show hidden** on: it's still greyed out, under its new name.

## Wrap-up

Can you answer these without looking back?
1. Why does "delete" only set a flag, and where does that matter (think of your photo folder being mounted read-only)?
2. What does `(hidden = 0 OR ?)` do with `false`, and with `true`?
3. Why is `parentID` a `*int64` in `HideEmptyFolders`, and what would happen at the root with an `int64`?
4. `HideMedia` runs `MediaByID` *before* `WithTx`. What does that read give the transaction, and why is it fine that it's outside?
5. Why does a `DELETE` get `405`, not `404`, before its route exists?
6. Why does the scanner call `UnhideFolders` once per folder instead of once per new photo?
7. In step 3.4 you watched a test fail before writing the fix. What would you *not* know if you'd written the fix first?

Next: [Phase 4, tags and favorites](tutorial-phase-4.md).
