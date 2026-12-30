# Phase 1 tutorial: the index and the scanner

A companion to [plan.md](plan.md), Phase 1; the design is in plan §3.1 and §3.2. It assumes you've finished [Phase 0](tutorial-phase-0.md).

**By the end:**
- `fotodirbrowser scan` reads every photo and video under `MEDIA_DIR` into a SQLite database, and a second run changes nothing.
- Renamed and moved files keep their id. That's what will make tags and favorites (Phase 4) survive a reorganisation.
- `fotodirbrowser serve` keeps the database up to date in the background, and shows live progress at `/api/events`.

This is the biggest phase. Every round ends with a ✅ check; commit after each one, so you can always go back to something that worked.

**Go ideas you'll meet:** `database/sql`, pointers and `nil`, methods, `defer`, maps, embedding files, sentinel errors, small interfaces such as `io.ReaderAt`, hashing, running other programs and reading their JSON, date layouts, generics, goroutines, channels, `select`, `sync.WaitGroup`, `sync.Mutex`, atomic counters, testing helpers and fakes, the race detector, server-sent events.

**New packages in this phase:**

```
internal/store/   the SQLite database: open, migrations, queries    steps 1.1–1.3
internal/media/   read size, date and camera from a photo or video   step 1.4
internal/flight/  "do this only once at a time per key" (generics)   step 1.6
internal/scan/    compare the disk with the database, fix the diff   steps 1.5–1.7
```

Dependencies point one way: `scan` uses `store`, `media` and `flight`; `store` and `media` know nothing about each other. Go refuses to compile a loop of imports, so the compiler keeps this tidy for you.

**Tools for this phase:**
- `sudo apt install sqlite3`: a command-line tool to look inside the database while you work.
- One or two photos from your own phone, at least one taken in portrait (upright). The photos in `docs/example` have no EXIF data at all, so they can't test date or rotation reading.
- `ffmpeg`, which you already have, to make a test video.

## Step 1.1: Opening SQLite

### Round 1: two new settings

The database needs a place to live, and the scanner needs to know how often to run. Both are settings, so they go in `Config`, with the patterns from the end of step 0.4.

**Do:** in `internal/config/config.go`:
1. Add two fields to `Config`:
   ```go
   DataDir      string        // where the database lives, e.g. "data"
   ScanInterval time.Duration // time between full scans; 0 = only at startup
   ```
   `time.Duration` is Go's type for "an amount of time", like C#'s `TimeSpan`. `6 * time.Hour` is a `Duration`.
2. Give them defaults where `cfg` is created: `DataDir: "data"` and `ScanInterval: 6 * time.Hour`.
3. Read `DATA_DIR` the same way as `ADDR`, and `SCAN_INTERVAL` with `time.ParseDuration`, which understands `"30m"`, `"6h"`, `"0"` and returns an error for anything else.
4. Add a test `TestLoadScanInterval`: `30m` gives `30*time.Minute`, and `soon` gives an error.

Your editor adds `"time"` to the imports when you save; if it doesn't, add it yourself.

<details><summary>Spoiler: reading SCAN_INTERVAL</summary>

```go
	if interval := getenv("SCAN_INTERVAL"); interval != "" {
		d, err := time.ParseDuration(interval)
		if err != nil {
			return Config{}, fmt.Errorf("SCAN_INTERVAL: %w", err)
		}
		cfg.ScanInterval = d
	}
```
</details>

<details><summary>Spoiler: TestLoadScanInterval</summary>

```go
func TestLoadScanInterval(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"MEDIA_DIR": dir, "SCAN_INTERVAL": "30m"}

	cfg, err := Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ScanInterval != 30*time.Minute {
		t.Errorf("ScanInterval = %v, want 30m", cfg.ScanInterval)
	}

	env["SCAN_INTERVAL"] = "soon"
	if _, err := Load(func(name string) string { return env[name] }); err == nil {
		t.Error("expected an error for SCAN_INTERVAL=soon")
	}
}
```
A map works as a fake environment: a missing key gives `""`, just like an unset variable. `env["SCAN_INTERVAL"] = "soon"` changes one entry for the second half of the test.
</details>

✅ `go test ./internal/config -v` passes. `SCAN_INTERVAL=soon MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser` prints `error: SCAN_INTERVAL: time: invalid duration "soon"`.

### Round 2: the `store` package and `Open`

**Concepts first:**
- **`database/sql`** is Go's ADO.NET: one API for every database, with a *driver* per database.
  - You add the SQLite driver with a *blank import*: `import _ "modernc.org/sqlite"`. You never call the package yourself; importing it runs its setup code, which registers the name `"sqlite"`. The `_` tells Go "import it only for that side effect".
  - `sql.Open("sqlite", …)` then finds the driver by that name.
- **`*sql.DB` is a pool of connections**, not one connection. Create one at startup, share it, close it at shutdown. Each query borrows a connection and gives it back.
- **That's why SQLite settings go into the connection string.** Settings like `foreign_keys` are per connection. If you set them with one `Exec`, only the connection that ran it has them. Put in the string, every connection the pool opens gets them. The modernc driver reads them from `_pragma=name(value)` parameters:
  - `busy_timeout(5000)`: when the database is busy, wait up to 5 seconds instead of failing.
  - `journal_mode(WAL)`: readers and the writer don't block each other, so the web server can read while the scanner writes.
  - `foreign_keys(1)`: SQLite only checks `REFERENCES` when this is on.
  - `synchronous(NORMAL)`: a safe, faster setting for WAL.
  - `_txlock=immediate`: every transaction takes the write lock when it starts. Then two writers wait for each other instead of failing with "database is locked" halfway through.
- **Pointers.** `*Store` means "a pointer to a Store", and `&Store{…}` creates one and gives you its address. Like a C# class reference: everyone holding the pointer sees the same `Store`. A pointer that points at nothing is `nil`.
- **Methods.** `func (s *Store) Close() error` is a method on `*Store`; `s` plays the role of C#'s `this`. You call it as `st.Close()`.

**Do:**
1. Add the driver: `go get modernc.org/sqlite@latest`.
2. Create `internal/store/store.go` with the `Store` type, `Open` and `Close`:

```go
// Package store keeps the index of folders and media in SQLite.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Store is the database. Create one with Open and share it.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the database file at path.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	dsn := "file:" + path +
		"?_pragma=busy_timeout(5000)" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}
```

Things to notice:
- **`os.MkdirAll`** creates the `data/` directory if it isn't there; `0o755` are the usual Unix permissions, written as an octal number.
- **`sql.Open` doesn't connect yet.** It only prepares the pool. `db.PingContext` makes a real connection, so a wrong path fails *here* instead of at the first query.
- **`ctx context.Context`** is the cancellation token from step 0.7. Every database call takes one.
- **`db` with a lowercase `d`** is private: code outside `store` can't touch the pool directly, only through `Store`'s methods.
3. Run `go mod tidy`. It moves `modernc.org/sqlite` from "indirect" to a direct requirement in `go.mod`, now that your code imports it.

✅ `go build ./...` works.

### Round 3: open the store from `run`

**Do:** in `cmd/fotodirbrowser/main.go`, right after `config.Load`:

```go
	st, err := store.Open(context.Background(), filepath.Join(cfg.DataDir, "fotodirbrowser.db"))
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
```

- **`defer st.Close()`** schedules `Close` to run when `run` returns, however it returns: like a C# `using` block. That's why `run` returns errors instead of calling `log.Fatal` (step 0.4): `log.Fatal` would skip this.
- `context.Background()` is an empty context that's never cancelled. Step 1.8 replaces it with the Ctrl-C context.

✅ `MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser`, stop it, and `ls data/` shows `fotodirbrowser.db` (plus `-wal` and `-shm` files: those belong to WAL mode). Add `data/` to `.gitignore` if it isn't there yet.

### Round 4: test that every connection has foreign keys on

**Concepts:**
- **A test helper** is a normal function that takes `t *testing.T` and calls `t.Helper()` first. When it fails, Go then reports the line in the *test* that called it, not a line inside the helper.
- **`t.Cleanup(func() { … })`** registers something to run when the test finishes: like `defer`, but for the test.
- **`t.Context()`** is a context that ends when the test ends.
- **Tests in the same package can see private names,** like `st.db`. That's why the test file starts with `package store`.

**Do:** create `internal/store/store_test.go`:

```go
package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// openTest opens a fresh database in a temporary directory.
func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// foreignKeys asks one connection whether foreign keys are switched on.
func foreignKeys(t *testing.T, c *sql.Conn) int {
	t.Helper()
	var on int
	if err := c.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&on); err != nil {
		t.Fatal(err)
	}
	return on
}

func TestForeignKeysOnEveryConnection(t *testing.T) {
	st := openTest(t)

	// Take two connections out of the pool at the same time.
	c1, err := st.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := st.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()

	if on := foreignKeys(t, c1); on != 1 {
		t.Errorf("connection 1: foreign_keys = %d, want 1", on)
	}
	if on := foreignKeys(t, c2); on != 1 {
		t.Errorf("connection 2: foreign_keys = %d, want 1", on)
	}
}
```

✅ `go test ./internal/store -v` shows `PASS`.

<details><summary>Errors you might hit</summary>

- **`sql: unknown driver "sqlite" (forgotten import?)`**: the `_ "modernc.org/sqlite"` import is missing from `store.go`.
- **`"…" imported and not used`**: Go refuses to build with an unused import. Remove it, or let the editor do it on save.
</details>

## Step 1.2: Migrations

A *migration* is a SQL script that changes the database's structure. Migration 1 creates all the tables. Later phases add migration 2, 3, … The store runs the ones a database hasn't had yet, every time it opens.

### Round 1: the first migration file

**Do:**
1. Create `internal/store/migrations/001_init.sql`.
2. Paste in the whole SQL block from plan §3.1: the `folders`, `media`, `tags`, `media_tags`, `folder_tags`, `events` and `search` tables and the indexes.
3. Add the root folder at the end. It always exists, so the scanner has somewhere to start:
   ```sql
   -- the root folder always exists
   INSERT INTO folders (path, name, mtime) VALUES ('/', '', 0);
   ```

✅ `sqlite3 :memory: < internal/store/migrations/001_init.sql` prints nothing: the SQL is valid. (`:memory:` is a throwaway database that lives only while `sqlite3` runs.)

### Round 2: run the migrations from `Open`

**Concepts:**
- **Embedding again.** `//go:embed migrations/*.sql` puts the SQL files inside the binary, exactly like `web/web.go` did with the frontend in step 0.5. The pattern is relative to `store.go`'s folder.
- **`PRAGMA user_version`** is a number SQLite keeps in the database file for you, starting at 0. After migration *n* ran, the store sets it to *n*. Next time, migrations up to *n* are skipped. No migrations table, no library.
- **`fs.ReadDir`** lists the embedded files sorted by name. That's why the file names start with `001_`, `002_`.
- **Pragmas can't use `?` parameters,** so the number is formatted into the text with `fmt.Sprintf`. That's safe here because `n` is an `int` the code computed, never text from a user.
- **A transaction per migration.** The migration and its `user_version` update either both happen, or neither does. The pattern:
  ```go
  tx, err := s.db.BeginTx(ctx, nil)
  if err != nil {
  	return err
  }
  defer tx.Rollback() // does nothing if Commit already happened

  // … tx.ExecContext(…) as often as needed; on error, just return it
  return tx.Commit()
  ```
  Any early `return err` leaves through the deferred `Rollback`, which undoes everything. After a successful `Commit`, `Rollback` does nothing.

**Do:**
1. In `store.go`, add `"embed"`, `"errors"` and `"io/fs"` to the imports, and put this above the `Store` type (`ErrNotFound` is used from step 1.3 on; it might as well live here):

```go
// ErrNotFound is returned when a folder or media row doesn't exist.
var ErrNotFound = errors.New("not found")

//go:embed migrations/*.sql
var migrations embed.FS
```

2. Add the two methods:

```go
// migrate runs every migration file whose number is above PRAGMA user_version.
func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	for i, entry := range entries {
		n := i + 1 // 001_init.sql is migration 1
		if n <= version {
			continue
		}
		if err := s.runMigration(ctx, entry.Name(), n); err != nil {
			return fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func (s *Store) runMigration(ctx context.Context, name string, n int) error {
	sqlText, err := migrations.ReadFile("migrations/" + name)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // does nothing after a successful Commit

	if _, err := tx.ExecContext(ctx, string(sqlText)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", n)); err != nil {
		return err
	}
	return tx.Commit()
}
```
3. Call it at the end of `Open`, replacing `return &Store{db: db}, nil`:
   ```go
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
   ```

`for i, entry := range entries` loops over a slice and gives you the position `i` (starting at 0) and the element. `continue` skips to the next round of the loop, as in C#.

### Round 3: test it

**Do:** add two tests to `store_test.go`:
- **`TestOpenTwice`:** open the same file twice (close it in between), and check `user_version` is 1 both times.
- **`TestForeignKeyIsEnforced`:** insert a `media` row with `folder_id` 999, which doesn't exist. The insert must fail; that proves foreign keys are really on.

<details><summary>Spoiler: both tests</summary>

```go
func TestOpenTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	for i := 0; i < 2; i++ {
		st, err := Open(t.Context(), path)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		var version int
		st.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version)
		if version != 1 {
			t.Errorf("open %d: user_version = %d, want 1", i+1, version)
		}
		st.Close()
	}
}

func TestForeignKeyIsEnforced(t *testing.T) {
	st := openTest(t)
	_, err := st.db.ExecContext(t.Context(),
		`INSERT INTO media (folder_id, name, kind, size, mtime, fingerprint) VALUES (999, 'a.jpg', 'image', 1, 1, 'x')`)
	if err == nil {
		t.Fatal("expected a FOREIGN KEY error for folder_id 999, got nil")
	}
	t.Log("got the expected error:", err)
}
```
`t.Log` prints only when the test fails or with `-v`; it's handy to see the actual error.
</details>

✅ `go test ./internal/store -v` passes, and with `-v` you see `FOREIGN KEY constraint failed`. Then run the app once and look inside:
```bash
sqlite3 data/fotodirbrowser.db '.tables' 'PRAGMA user_version' 'select * from folders'
```
lists the tables, prints `1`, and shows the root folder row.

<details><summary>Errors you might hit</summary>

- **`pattern migration/*.sql: no matching files found`**: the `//go:embed` pattern doesn't match a file. Check the folder name and that `store.go` sits next to `migrations/`.
- **`migration 001_init.sql: … syntax error`**: a typo in the SQL. The wrapped error tells you which file; test it with `sqlite3 :memory: < file.sql`.
- **The test passes but `user_version` stays 0**: the `PRAGMA user_version` statement isn't inside the transaction you commit.
</details>

## Step 1.3: Queries

Now the store gets methods to read and write folders and media. Write one round at a time; each ends with something you can test.

### Round 1: reading one folder

**Concepts:**
- **A struct per table row.** `Folder` mirrors the `folders` table.
- **NULL needs a pointer.** `parent_id` is NULL for the root folder, and `missing_since` is NULL while a folder exists. An `int64` can't be "nothing", but a `*int64` can: `nil` means NULL. (C# would use `long?`.) Scanning a NULL into a plain `int64` fails; see the errors box.
- **`QueryRowContext(…).Scan(&a, &b)`** runs a query that returns one row and copies the columns into the variables you point at, in order. `&f.ID` is "the address of `f.ID`", so `Scan` can write into it.
- **No row is an error:** `sql.ErrNoRows`. The store translates it into its own `ErrNotFound`, so code outside `store` never needs to know about `database/sql`. Callers check it with `errors.Is(err, store.ErrNotFound)`, which also works through the `fmt.Errorf("…%w", …)` wrapping.
- **A tiny interface.** One-row results (`*sql.Row`) and many-row results (`*sql.Rows`) both have a `Scan` method. `scanFolder` accepts anything with that method: `interface{ Scan(...any) error }`. Neither type declares it implements this interface; having the method is enough, as with `http.Handler` in step 0.3.
- **Always use `?` placeholders** for values, never build SQL by gluing strings. Besides SQL injection, a folder called `L'Escala` would simply break the query.

**Do:** create `internal/store/folders.go`:

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Folder is one row of the folders table.
type Folder struct {
	ID           int64
	ParentID     *int64 // nil for the root folder "/"
	Path         string // "/", "/2020", "/2020/2020-01-01"
	Name         string
	MTime        int64  // directory mtime (Unix seconds) at the last reconcile
	MissingSince *int64 // nil while the directory exists on disk
}

const folderColumns = `id, parent_id, path, name, mtime, missing_since`

// scanFolder copies one result row into a Folder.
func scanFolder(row interface{ Scan(...any) error }) (Folder, error) {
	var f Folder
	err := row.Scan(&f.ID, &f.ParentID, &f.Path, &f.Name, &f.MTime, &f.MissingSince)
	return f, err
}

// FolderByPath finds a folder by its path, e.g. "/2020".
func (s *Store) FolderByPath(ctx context.Context, path string) (Folder, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+folderColumns+` FROM folders WHERE path = ?`, path)
	f, err := scanFolder(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Folder{}, fmt.Errorf("folder %q: %w", path, ErrNotFound)
	}
	return f, err
}
```

`folderColumns` is a constant so every query lists the columns in the same order as `scanFolder` reads them.

✅ `go build ./...` works. (The test comes in round 3, once you can also write.)

### Round 2: many rows

**Concepts:**
- **`QueryContext`** returns `*sql.Rows`. Loop with `for rows.Next()`, scan each row, and check `rows.Err()` after the loop: an error halfway through ends the loop silently, and only `rows.Err()` tells you.
- **`defer rows.Close()`**: forgetting it keeps a pooled connection busy forever.
- **Slices and `append`.** `var folders []Folder` starts as an empty (nil) slice, Go's `List<T>`. `folders = append(folders, f)` adds one; always assign the result back.
- **`for rows.Next() { … }`** is Go's `while` loop: `for` with just a condition.

**Do:** add to `folders.go`:

```go
// ChildFolders lists the folders directly inside parentID, sorted by name,
// including ones that are marked missing.
func (s *Store) ChildFolders(ctx context.Context, parentID int64) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+folderColumns+` FROM folders WHERE parent_id = ? ORDER BY name`, parentID)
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
```

✅ `go build ./...` works.

### Round 3: writing, inside a transaction

**Concepts:**
- **Every write goes through a transaction.** The scanner writes all changes of one folder together, so a crash never leaves a folder half-updated. `WithTx` keeps the begin/rollback/commit pattern in one place:
  - It takes a *function* as its parameter, `fn func(*Tx) error`: "here's the work to do inside the transaction".
  - You call it with an inline function: `st.WithTx(ctx, func(tx *store.Tx) error { … })`. Like passing a lambda in C#.
- **`Tx`** wraps `*sql.Tx` so that write methods (`tx.UpsertFolder(…)`) only exist inside a transaction. Read methods stay on `Store`.
- **Upsert with RETURNING.** `INSERT … ON CONFLICT (path) DO UPDATE … RETURNING id` inserts a new folder, or, if one with that path already exists, updates it instead; either way it returns the row's id. One statement, no "check, then insert".
- **A pointer parameter to fill in a result.** `UpsertFolder(ctx, f *Folder)` writes the new id into `f.ID`, so the caller's `Folder` has it afterwards.

**Do:**
1. In `store.go`, add:

```go
// Tx is a write transaction. Get one through WithTx.
type Tx struct {
	tx *sql.Tx
}

// WithTx runs fn inside one transaction. If fn returns an error, nothing it
// wrote is kept; otherwise everything is committed together.
func (s *Store) WithTx(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := fn(&Tx{tx: tx}); err != nil {
		return err
	}
	return tx.Commit()
}
```
2. In `folders.go`, add:

```go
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
```
3. Create `internal/store/queries_test.go` with this test:

```go
package store

import (
	"reflect"
	"testing"
)

func TestUpsertFolderTwice(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()

	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}

	var ids []int64
	for i := 0; i < 2; i++ {
		f := Folder{ParentID: &root.ID, Path: "/2020", Name: "2020"}
		err := st.WithTx(ctx, func(tx *Tx) error {
			return tx.UpsertFolder(ctx, &f)
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, f.ID)
	}
	if ids[0] != ids[1] {
		t.Errorf("ids = %v, want the same id twice", ids)
	}
}
```

`&root.ID` is a pointer to the root's id: exactly what `ParentID *int64` wants.

✅ `go test ./internal/store -v` passes.

### Round 4: media rows

**Concepts:**
- **`Media` mirrors the `media` table,** plus one field that isn't a column: `Path`. Queries fill it by joining the `folders` table, because the scanner needs a file's full path to check whether it still exists.
- **SQL text in constants.** `mediaPath` builds `/2020/a.jpg` from the folder path and the name; `rtrim(f.path, '/')` stops the root from producing `//a.jpg`. `mediaColumns` lists the columns in the order `scanMedia` reads them.
- **`args ...any`** makes a *variadic* parameter, C#'s `params object[]`. `queryMedia(ctx, where, args...)` passes them on to `QueryContext`, so both list methods share one loop.

**Do:** create `internal/store/media.go`:

```go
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

	Path string // not a column: folder path + "/" + name, filled in by queries
}

// mediaPath builds "/2020/a.jpg" from the folder path and the name.
// rtrim keeps the root from producing "//a.jpg".
const mediaPath = `rtrim(f.path, '/') || '/' || m.name`

const mediaColumns = `m.id, m.folder_id, m.name, m.kind, m.size, m.mtime, m.fingerprint,
	m.width, m.height, m.orientation, m.taken_at, m.duration, m.camera, m.missing_since, ` + mediaPath

func scanMedia(row interface{ Scan(...any) error }) (Media, error) {
	var m Media
	err := row.Scan(&m.ID, &m.FolderID, &m.Name, &m.Kind, &m.Size, &m.MTime, &m.Fingerprint,
		&m.Width, &m.Height, &m.Orientation, &m.TakenAt, &m.Duration, &m.Camera, &m.MissingSince, &m.Path)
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
```

✅ `go build ./...` works.

### Round 5: writing media rows

**Do:** add these `Tx` methods to `media.go`. The first one is given; write the other two yourself, following the same shape.

```go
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
```

- **`UpdateMedia(ctx, m *Media) error`** writes every field of `m` back to the row with `id = m.ID`, and sets `missing_since = NULL`.
- **`MoveMedia(ctx, id, folderID int64, name string, mtime int64) error`** points an existing row at a new folder and name, keeps its id, and clears `missing_since`.

<details><summary>Spoiler: UpdateMedia and MoveMedia</summary>

```go
// UpdateMedia writes every field of m back to its row, and clears missing_since.
func (t *Tx) UpdateMedia(ctx context.Context, m *Media) error {
	_, err := t.tx.ExecContext(ctx, `
		UPDATE media SET kind = ?, size = ?, mtime = ?, fingerprint = ?,
			width = ?, height = ?, orientation = ?, taken_at = ?, duration = ?, camera = ?,
			missing_since = NULL
		WHERE id = ?`,
		m.Kind, m.Size, m.MTime, m.Fingerprint,
		m.Width, m.Height, m.Orientation, m.TakenAt, m.Duration, m.Camera, m.ID)
	return err
}

// MoveMedia points an existing row at a new folder and name. The row keeps its id.
func (t *Tx) MoveMedia(ctx context.Context, id, folderID int64, name string, mtime int64) error {
	_, err := t.tx.ExecContext(ctx,
		`UPDATE media SET folder_id = ?, name = ?, mtime = ?, missing_since = NULL WHERE id = ?`,
		folderID, name, mtime, id)
	return err
}
```
</details>

Then two methods for files that disappeared. Copy these:

```go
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
```

- **`SetMissing`** takes the table name, which can't be a `?` parameter. So it only accepts `"media"` or `"folders"` and refuses anything else: never put unchecked text into SQL. `AND missing_since IS NULL` keeps the *first* time something went missing.
- **`DeleteMissing`** is what the full scan runs at the very end (step 1.6). It writes one `events` row per removed file (the audit log from the plan), deletes the media rows, then the folder rows. SQLite checks foreign keys at the end of each statement, so a missing folder and its missing subfolders can go in one `DELETE`.
- **`res.RowsAffected()`** tells how many rows a statement changed.

### Round 6: test reading back what you wrote

**Do:** add a test `TestInsertAndReadMedia` to `queries_test.go`: insert a `Media` in the root folder, read it back with `MediaInFolder`, and check it's equal to what you inserted.

- **`reflect.DeepEqual(a, b)`** compares two structs field by field, including what pointers point to.
- **`%+v`** prints a struct with its field names, which makes failure messages readable.

<details><summary>Spoiler: TestInsertAndReadMedia</summary>

```go
func TestInsertAndReadMedia(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, _ := st.FolderByPath(ctx, "/")

	in := Media{
		FolderID: root.ID, Name: "a.jpg", Kind: "image", Size: 10, MTime: 20,
		Fingerprint: "fp", Width: 4000, Height: 3000, Orientation: 1, TakenAt: 30, Camera: "Pixel 8",
	}
	err := st.WithTx(ctx, func(tx *Tx) error { return tx.InsertMedia(ctx, &in) })
	if err != nil {
		t.Fatal(err)
	}

	list, err := st.MediaInFolder(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	in.Path = "/a.jpg" // filled in by the query, not stored
	if len(list) != 1 || !reflect.DeepEqual(list[0], in) {
		t.Errorf("got %+v\nwant %+v", list, in)
	}
}
```
</details>

✅ `go test ./internal/store -v` passes.

<details><summary>Errors you might hit</summary>

- **`sql: Scan error on column index 1, name "parent_id": converting NULL to int64 is unsupported`**: a nullable column is scanned into a plain `int64`. Make the field a `*int64`.
- **`cannot use &root.ID (value of type *int64) as int64 value in struct literal`**: the other way round: the field is `int64` but you give it a pointer.
- **`sql: expected 15 destination arguments in Scan, not 14`**: the column list and the `Scan` call don't match. Count both.
- **`constraint failed: UNIQUE constraint failed: media.folder_id, media.name`**: you inserted the same file twice. The scanner in step 1.6 avoids that.
</details>

## Step 1.4: Reading metadata (`internal/media`)

The `media` package answers one question: "what's in this file?" Its size as shown on screen, when it was taken, and with which camera. It knows nothing about the database.

### Round 1: the package, `Info` and `Kind`

**Do:** create `internal/media/media.go`:

```go
// Package media reads dimensions, dates and camera names from photos and videos.
package media

import (
	"path/filepath"
	"strings"
	"time"
)

// Info is what Probe found out about one file.
type Info struct {
	Kind        string // "image" or "video"
	Width       int    // display size: orientation already applied
	Height      int
	Orientation int       // EXIF 1–8; 1 if unknown
	TakenAt     time.Time // wall-clock time stored as UTC; zero if unknown
	Duration    float64   // seconds; videos only
	Camera      string    // "Make Model"; empty if unknown
}

// Kind tells by the file extension whether name is an image, a video, or neither ("").
func Kind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image"
	case ".mp4", ".m4v", ".mov":
		return "video"
	}
	return ""
}
```

- **`switch` without `break`.** Go's `case` doesn't fall through to the next one, so no `break` is needed. One `case` can list several values.
- **`time.Time`'s zero value** (`time.Time{}`) means "unknown" here; test for it with `t.IsZero()`.
- The extensions are the ones the plan starts with (§3.2): JPEG photos, and the video formats browsers can play.

Then a table-driven test, like the breadcrumb test in step 0.6. Write `TestKind` in `internal/media/media_test.go` with these cases: `a.jpg` → image, `B.JPEG` → image, `clip.mp4` → video, `clip.MOV` → video, `notes.txt` → `""`, `no-extension` → `""`.

<details><summary>Spoiler: TestKind</summary>

```go
func TestKind(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"a.jpg", "image"},
		{"B.JPEG", "image"},
		{"clip.mp4", "video"},
		{"clip.MOV", "video"},
		{"notes.txt", ""},
		{"no-extension", ""},
	}
	for _, tc := range tests {
		if got := Kind(tc.name); got != tc.want {
			t.Errorf("Kind(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
```
</details>

✅ `go test ./internal/media -v` passes.

### Round 2: a photo's size

**Concepts:**
- **`image.DecodeConfig`** reads only the header of an image: its width and height, without decoding millions of pixels. It needs to know the format, which you register with another blank import: `_ "image/jpeg"`. Your old `directory.go` already did this.
- **`defer f.Close()`** right after a successful `os.Open`: the file is closed whatever happens next.

**Do:** create `internal/media/image.go` with a first version of `probeImage`, and add `Probe` to `media.go`. For now `Probe` only handles images:

```go
package media

import (
	"fmt"
	"image"
	_ "image/jpeg" // teaches image.DecodeConfig to read JPEG headers
	"os"
)

func probeImage(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return Info{}, fmt.Errorf("%s: %w", path, err)
	}
	info := Info{Kind: "image", Width: cfg.Width, Height: cfg.Height, Orientation: 1}
	return info, nil
}
```

```go
// in media.go (add "context" to the imports)
func Probe(ctx context.Context, path string, loc *time.Location) (Info, error) {
	return probeImage(path)
}
```

`ctx` and `loc` aren't used yet; videos need them in round 4. Go allows unused *parameters*, only unused *variables* and *imports* are errors.

Add a test for a photo from `docs/example`. Tests run inside their package folder, so the path goes up two levels:

```go
func TestProbeImageWithoutExif(t *testing.T) {
	// The photos in docs/example have no EXIF data at all.
	path := "../../docs/example/2020/2020-01-01/black-sedan-parked-under-tree-1841120.jpg"

	info, err := Probe(t.Context(), path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if info.Kind != "image" || info.Width != 2448 || info.Height != 3264 {
		t.Errorf("got %+v, want a 2448x3264 image", info)
	}
	if !info.TakenAt.IsZero() {
		t.Errorf("TakenAt = %v, want zero (no EXIF)", info.TakenAt)
	}
}
```

✅ `go test ./internal/media -v` passes.

### Round 3: EXIF: rotation, date and camera

**Concepts:**
- **EXIF** is a block of facts a camera writes into a JPEG: when, which camera, and how the phone was held. The `goexif` library you already have reads it.
- **Rotation.** Phones store a portrait photo sideways, plus an EXIF *orientation* tag (1–8) that says how to turn it. Values 5–8 mean "turned by 90°", so the width and height you show are swapped.
- **Rewinding a file.** `DecodeConfig` has read the start of the file; `exif.Decode` must start at the beginning again. `f.Seek(0, io.SeekStart)` moves back to byte 0, so you don't have to open the file twice.
- **Dates are parsed by example.** Go doesn't use `yyyy-MM-dd`; you write how the *reference time* `Mon Jan 2 15:04:05 2006` would look. EXIF writes `2020:01:01 23:30:00`, so the layout is `"2006:01:02 15:04:05"`. Its parts count 1 (month), 2 (day), 3 (hour, as 15), 4 (minute), 5 (second), 6 (year).
- **Wall-clock time.** EXIF dates have no time zone. `time.Parse` then returns the time as UTC, which is exactly what the plan wants (§3.1, "Time zones"): "23:30 on the camera's clock", never shifted.
- **`if tag, err := x.Get(…); err == nil { … }`** is the `if` with a short statement from step 0.4, here used the other way round: do something only when there was *no* error.
- **`a, b = b, a`** swaps two variables in one go.

**Do:** replace `image.go` with the full version:

```go
package media

import (
	"fmt"
	"image"
	_ "image/jpeg" // teaches image.DecodeConfig to read JPEG headers
	"io"
	"os"
	"strings"
	"time"

	"github.com/rwcarlsen/goexif/exif"
)

// exifLayout is how EXIF writes dates: "2020:01:01 23:30:00".
// Go layouts are written with the reference time Mon Jan 2 15:04:05 2006.
const exifLayout = "2006:01:02 15:04:05"

func probeImage(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return Info{}, fmt.Errorf("%s: %w", path, err)
	}
	info := Info{Kind: "image", Width: cfg.Width, Height: cfg.Height, Orientation: 1}

	// DecodeConfig read the start of the file; go back to the beginning for EXIF.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	x, err := exif.Decode(f)
	if err != nil {
		return info, nil // no EXIF is normal, not an error
	}

	if tag, err := x.Get(exif.Orientation); err == nil {
		if o, err := tag.Int(0); err == nil {
			info.Orientation = o
		}
	}
	if info.Orientation >= 5 && info.Orientation <= 8 {
		info.Width, info.Height = info.Height, info.Width // the photo is stored sideways
	}

	if s := exifString(x, exif.DateTimeOriginal); s != "" {
		if t, err := time.Parse(exifLayout, s); err == nil {
			info.TakenAt = t // no zone in the text, so Go makes it UTC: exactly the wall clock
		}
	}

	info.Camera = strings.TrimSpace(exifString(x, exif.Make) + " " + exifString(x, exif.Model))
	return info, nil
}

// exifString returns a text field from the EXIF data, or "" if it isn't there.
func exifString(x *exif.Exif, name exif.FieldName) string {
	tag, err := x.Get(name)
	if err != nil {
		return ""
	}
	s, err := tag.StringVal()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}
```

Then test it with your own photo:
1. Copy a portrait photo from your phone to `internal/media/testdata/portrait.jpg`. The `go` tool ignores folders named `testdata` when building, so it's the place for test files.
2. `.gitignore` already ignores `*.jpg`, so the photo stays on your machine: good, it's private. On a machine without it, the test *skips* instead of failing.
3. Add the test:

```go
func TestProbePortraitPhoto(t *testing.T) {
	// Copy a portrait photo from your phone to testdata/portrait.jpg.
	path := filepath.Join("testdata", "portrait.jpg")
	if _, err := os.Stat(path); err != nil {
		t.Skip("no testdata/portrait.jpg; copy a portrait photo from your phone there")
	}

	info, err := Probe(t.Context(), path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if info.Height <= info.Width {
		t.Errorf("portrait photo is %dx%d, want height > width", info.Width, info.Height)
	}
	if info.TakenAt.IsZero() || info.Camera == "" {
		t.Errorf("want a date and a camera from EXIF, got %+v", info)
	}
	t.Logf("%+v", info)
}
```

✅ `go test ./internal/media -v -run Portrait` passes, and its log line shows your phone's date, make and model, with `Height` bigger than `Width`.

### Round 4: videos, with `ffprobe`

**Concepts:**
- **Running another program.** `exec.CommandContext(ctx, "ffprobe", args...)` prepares the command; `cmd.Output()` runs it and returns what it printed. The arguments go straight to `ffprobe`, not through a shell, so a file name with spaces or quotes is safe. If `ctx` is cancelled (Ctrl-C), Go kills `ffprobe`.
- **When it fails,** the error is an `*exec.ExitError`, which carries what the program printed to stderr. `errors.As(err, &exitErr)` checks for that type and fills `exitErr`: like `catch (ExitException e)` in C#.
- **Reading JSON into a struct.** `json.Unmarshal(out, &probe)` fills a struct from JSON text.
  - Struct tags (``json:"codec_type"``) name the JSON field, as in step 0.6.
  - Declare only the fields you need; everything else is ignored.
  - Nested JSON objects become nested anonymous structs: `Streams []struct{ … }`.
  - ffprobe sends `"duration": "3.000000"`, a number inside a string. The tag option `,string` makes Go read it as a number.
- **What ffprobe actually returns** for a rotated clip (ffmpeg 7.1, trimmed):

  ```json
  "streams": [{ "codec_type": "video", "width": 320, "height": 240,
                "side_data_list": [{ "side_data_type": "Display Matrix", "rotation": 90 }] }],
  "format":  { "duration": "3.000000", "tags": { "creation_time": "2020-01-01T11:30:00.000000Z" } }
  ```
  Newer ffmpeg versions put the rotation only in `side_data_list`. Your old `getVideoDimensions` read the `rotate` tag, which is gone, so it reported portrait phone videos sideways. The new code reads the side data first and falls back to the tag.
- **Video times are real UTC.** `creation_time` ends in `Z`: that's 11:30 UTC, which was 12:30 on a Belgian clock. `WallClock` converts it to the clock time in your zone and stores *that* as UTC, so photos and videos of the same moment line up.

**Do:**
1. Add `WallClock` to `media.go`, and make `Probe` choose between images and videos:

```go
// Probe reads the file at path. loc is the time zone used to turn real UTC
// times (videos) into wall-clock time; pass time.Local.
func Probe(ctx context.Context, path string, loc *time.Location) (Info, error) {
	if Kind(path) == "video" {
		return probeVideo(ctx, path, loc)
	}
	return probeImage(path)
}

// WallClock turns a real moment into the clock time shown in loc, stored as UTC.
// 11:30 UTC in Brussels becomes 12:30 "UTC": the time on the wall there.
func WallClock(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC)
}
```
2. Create `internal/media/video.go`:

```go
package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"time"
)

// ffprobeOutput holds the parts of ffprobe's JSON that we use.
type ffprobeOutput struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Tags      struct {
			Rotate string `json:"rotate"` // older ffmpeg versions only
		} `json:"tags"`
		SideData []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration float64 `json:"duration,string"` // ffprobe sends "3.000000", a string
		Tags     struct {
			CreationTime string `json:"creation_time"`
		} `json:"tags"`
	} `json:"format"`
}

func probeVideo(ctx context.Context, path string, loc *time.Location) (Info, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return Info{}, fmt.Errorf("ffprobe %s: %s", path, exitErr.Stderr)
		}
		return Info{}, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	var probe ffprobeOutput
	if err := json.Unmarshal(out, &probe); err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	info := Info{Kind: "video", Orientation: 1, Duration: probe.Format.Duration}

	for _, s := range probe.Streams {
		if s.CodecType != "video" {
			continue
		}
		info.Width, info.Height = s.Width, s.Height

		rotation := 0
		if len(s.SideData) > 0 {
			rotation = int(math.Round(s.SideData[0].Rotation))
		} else if s.Tags.Rotate != "" {
			rotation, _ = strconv.Atoi(s.Tags.Rotate)
		}
		if rotation == 90 || rotation == -90 || rotation == 270 || rotation == -270 {
			info.Width, info.Height = info.Height, info.Width
		}
		break // only the first video stream
	}

	if s := probe.Format.Tags.CreationTime; s != "" {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			info.TakenAt = WallClock(t, loc)
		}
	}
	return info, nil
}
```

3. Test it with a video made on the spot. These two `ffmpeg` commands make a 3-second 320×240 test clip, then mark it as "rotate 90°" the way a phone does. Add to `media_test.go`:

```go
// makeRotatedVideo builds a 3-second 320x240 test clip that says "rotate 90°".
func makeRotatedVideo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.mp4")
	rotated := filepath.Join(dir, "rotated.mp4")

	commands := [][]string{
		{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=25",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-metadata", "creation_time=2020-01-01T11:30:00Z", plain},
		{"-v", "error", "-y", "-display_rotation", "90", "-i", plain, "-c", "copy",
			"-metadata", "creation_time=2020-01-01T11:30:00Z", rotated},
	}
	for _, args := range commands {
		out, err := exec.Command("ffmpeg", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, out)
		}
	}
	return rotated
}

func TestProbeRotatedVideo(t *testing.T) {
	path := makeRotatedVideo(t)
	plusOne := time.FixedZone("test", 60*60) // a made-up zone one hour ahead of UTC

	info, err := Probe(t.Context(), path, plusOne)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 240 || info.Height != 320 {
		t.Errorf("size = %dx%d, want 240x320", info.Width, info.Height)
	}
	if info.Duration != 3 {
		t.Errorf("Duration = %v, want 3", info.Duration)
	}
	want := time.Date(2020, 1, 1, 12, 30, 0, 0, time.UTC)
	if !info.TakenAt.Equal(want) {
		t.Errorf("TakenAt = %v, want %v", info.TakenAt, want)
	}
}
```

- **`[][]string`** is a slice of slices: a list of argument lists, one per `ffmpeg` call.
- **`exec.LookPath`** checks the program exists; without `ffmpeg` the test skips instead of failing.
- **`time.FixedZone`** makes a pretend time zone, so the test gives the same answer on every machine, whatever its zone.

✅ `go test ./internal/media -v` passes: the clip comes out as 240×320 and taken at 12:30.

<details><summary>Errors you might hit</summary>

- **`json: cannot unmarshal string into Go struct field ffprobeOutput.format.duration of type float64`**: the `,string` option is missing from the `Duration` tag.
- **The portrait photo comes out landscape**: check the `Seek` before `exif.Decode`. Without it EXIF reading fails, and because "no EXIF" is not an error, nothing complains.
- **`exec: "ffprobe": executable file not found in $PATH`**: install ffmpeg (`sudo apt install ffmpeg`).
</details>

## Step 1.5: Fingerprints

To recognize a file that was moved or renamed, the scanner needs a short "fingerprint" of its contents. Hashing a whole 2 GB video would be slow, so the fingerprint uses only the first and last 64 KiB, together with the file size.

### Round 1: `Fingerprint`

**Concepts:**
- **Accept an interface, not a file.** `Fingerprint` only needs "read bytes at position X". Go's name for that is `io.ReaderAt`, a one-method interface.
  - `*os.File` has that method, so you can pass an open file.
  - So do `bytes.NewReader(data)` and `strings.NewReader(text)`: the tests need no files at all.
- **`io.NewSectionReader(r, offset, n)`** reads just a window of `r`: `n` bytes starting at `offset`.
- **A hash is a writer.** `sha256.New()` returns something you can write bytes into; `io.Copy(h, part)` streams the window into it without holding it all in memory. `h.Sum(nil)` gives the hash, and `hex.EncodeToString` turns it into text.
- **`64 << 10`** shifts 64 left by 10 bits: 64 × 1024 = 64 KiB.

**Do:** create `internal/scan/fingerprint.go`:

```go
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
)

const chunk = 64 << 10 // 64 KiB

// Fingerprint hashes the first and last 64 KiB of something size bytes long.
// Files of 128 KiB or less are hashed whole.
func Fingerprint(r io.ReaderAt, size int64) (string, error) {
	parts := []*io.SectionReader{io.NewSectionReader(r, 0, size)}
	if size > 2*chunk {
		parts = []*io.SectionReader{
			io.NewSectionReader(r, 0, chunk),
			io.NewSectionReader(r, size-chunk, chunk),
		}
	}
	h := sha256.New()
	for _, p := range parts {
		if _, err := io.Copy(h, p); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
```

✅ `go build ./...` works.

### Round 2: test the trade-off

**Do:** write a table-driven test in `internal/scan/fingerprint_test.go`, with `bytes.NewReader` instead of files. Cases, each comparing two byte slices:
- the same content → same fingerprint;
- last byte changed → different;
- first byte changed → different;
- one byte in the middle of a 1 MiB slice changed → **the same**. That's the trade-off you chose: fast, and good enough to recognize a moved photo, but not a full checksum;
- a small file with one byte changed → different (small files are hashed whole).

Hints: `bytes.Repeat([]byte("abcdefgh"), 1<<17)` makes 1 MiB; `bytes.Clone(b)` copies a slice so you can change one byte without touching the original; `c[i] ^= 0xff` flips every bit of byte `i`.

<details><summary>Spoiler: fingerprint_test.go</summary>

```go
package scan

import (
	"bytes"
	"testing"
)

func fpOf(t *testing.T, b []byte) string {
	t.Helper()
	s, err := Fingerprint(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFingerprint(t *testing.T) {
	big := bytes.Repeat([]byte("abcdefgh"), 1<<17) // 1 MiB
	small := []byte("tiny file")
	mod := func(b []byte, i int) []byte { c := bytes.Clone(b); c[i] ^= 0xff; return c }

	tests := []struct {
		name string
		a, b []byte
		same bool
	}{
		{"same content", big, bytes.Clone(big), true},
		{"last byte changed", big, mod(big, len(big)-1), false},
		{"first byte changed", big, mod(big, 0), false},
		{"middle byte changed", big, mod(big, len(big)/2), true},
		{"small file whole", small, mod(small, 4), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := fpOf(t, tc.a) == fpOf(t, tc.b); got != tc.same {
				t.Fatalf("same = %v, want %v", got, tc.same)
			}
		})
	}
}
```
`mod` is a function stored in a variable, defined inside the test; it returns a copy of `b` with byte `i` changed.
</details>

✅ `go test ./internal/scan -v` passes.

## Step 1.6: Reconciling folders

This is the heart of the scanner: compare one folder on disk with its rows in the database, and fix the differences. Then walk the whole tree. This step makes it *correct*; step 1.7 makes it fast.

### Round 1: `flight`, "only once at a time per key"

The web server (Phase 2) and the background scan might reconcile the same folder at the same moment. Both would insert the same new files, and the second would fail. A small helper makes the second caller wait for the first one's result instead.

**Concepts:**
- **Generics.** `Group[K comparable]` is a type with a *type parameter* `K`, like C#'s `class Group<K>`. `comparable` is a constraint, like `where K : IEquatable<K>`: `K` must be usable as a map key. `flight.Group[string]` is a group keyed by folder path.
- **Goroutines.** `go func() { … }()` starts a function running *concurrently*: a very lightweight thread, roughly `Task.Run`.
- **A mutex.** Several goroutines may call `Do` at the same time, and a Go map isn't safe for that. `g.mu.Lock()` / `g.mu.Unlock()` lets one goroutine at a time touch the map: C#'s `lock`.
- **Channels as signals.** `done chan struct{}` carries no data; it's used only for its `close`. Receiving from a channel (`<-c.done`) waits until a value arrives *or the channel is closed*, and closing wakes *every* waiter at once. That's the "everyone, the result is ready" signal.
- **`select`** waits on several channel operations and runs whichever is ready first: here "the result is ready" or "my own caller gave up".
- **`context.WithoutCancel(ctx)`** keeps the context's values but drops its cancellation. If the first caller gives up, the work continues for the others.
- **The zero value is ready to use.** A `Group` needs no constructor: the map is created on first use. That's why `Do` checks `g.inflight == nil`.

**Do:** create `internal/flight/flight.go`:

```go
// Package flight makes concurrent callers with the same key share one execution.
package flight

import (
	"context"
	"sync"
)

type call struct {
	done chan struct{}
	err  error
}

// Group deduplicates concurrent work by key. The zero value is ready to use.
type Group[K comparable] struct {
	mu       sync.Mutex
	inflight map[K]*call
}

// Do runs fn once for all concurrent callers with the same key.
// fn runs on a context that is not cancelled when the first caller gives up,
// because other callers may still be waiting for the result.
func (g *Group[K]) Do(ctx context.Context, key K, fn func(context.Context) error) error {
	g.mu.Lock()
	if g.inflight == nil {
		g.inflight = make(map[K]*call)
	}
	c, ok := g.inflight[key]
	if !ok {
		c = &call{done: make(chan struct{})}
		g.inflight[key] = c
		go func() {
			c.err = fn(context.WithoutCancel(ctx))
			g.mu.Lock()
			delete(g.inflight, key)
			g.mu.Unlock()
			close(c.done) // wakes every waiter at once
		}()
	}
	g.mu.Unlock()

	select {
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

And its test, `internal/flight/flight_test.go`: 50 goroutines ask for the same key at once, and the work must run exactly once:

```go
package flight

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoRunsOncePerKey(t *testing.T) {
	var g Group[string]
	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			err := g.Do(t.Context(), "same", func(context.Context) error {
				calls.Add(1)
				time.Sleep(50 * time.Millisecond)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("fn ran %d times, want 1", got)
	}
}

func TestWaiterCanGiveUp(t *testing.T) {
	var g Group[int]
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	err := g.Do(ctx, 1, func(ctx context.Context) error {
		time.Sleep(100 * time.Millisecond)
		return ctx.Err() // must still be nil: fn's context isn't cancelled
	})
	if err != context.DeadlineExceeded {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}
```

- **`sync.WaitGroup`** waits for a group of goroutines: `wg.Go(func() { … })` starts one and counts it, `wg.Wait()` blocks until all have finished. Like `await Task.WhenAll(…)`.
- **`atomic.Int32`** is a counter many goroutines can increase at the same time safely; more on that in step 1.7.
- **`for range 50`** runs the loop 50 times.

✅ `go test -race ./internal/flight -v` passes. `-race` switches on the race detector; step 1.7 explains it.

### Round 2: the `Scanner` and its status counters

**Concepts:**
- **`os.Root`** (Go 1.24+) opens a directory once, and then only lets you reach files *inside* it. Names must be relative (`2020/a.jpg`, or `.` for the root itself). `..` and absolute paths are refused, even through a symlink pointing outside. The database stores paths like `/2020/a.jpg`, so the helper `rel` strips the leading slash.
- **A function type.** `type ProbeFunc func(ctx context.Context, path string) (media.Info, error)` names the shape of `media.Probe`. The scanner keeps one in a field, so tests can swap in a fake that doesn't need ffprobe or real photos. That's dependency injection, Go-style: no container, just a field.
- **Atomic counters.** `atomic.Int64` is a number that several goroutines can add to while another reads it, without a mutex. The scanner adds to them, and the web server reads them for progress.

**Do:**
1. Create `internal/scan/status.go`:

```go
package scan

import "sync/atomic"

// Status holds live counters. The scanner adds to them while the web server
// reads them, so they are atomic: safe to use from several goroutines at once.
type Status struct {
	Running atomic.Bool
	Folders atomic.Int64
	Files   atomic.Int64
	New     atomic.Int64
	Moved   atomic.Int64
	Changed atomic.Int64
	Missing atomic.Int64
	Removed atomic.Int64
	Errors  atomic.Int64
}

// StatusSnapshot is a plain copy of Status at one moment, ready for JSON.
type StatusSnapshot struct {
	Running bool  `json:"running"`
	Folders int64 `json:"folders"`
	Files   int64 `json:"files"`
	New     int64 `json:"new"`
	Moved   int64 `json:"moved"`
	Changed int64 `json:"changed"`
	Missing int64 `json:"missing"`
	Removed int64 `json:"removed"`
	Errors  int64 `json:"errors"`
}

// Snapshot reads every counter.
func (s *Status) Snapshot() StatusSnapshot {
	return StatusSnapshot{
		Running: s.Running.Load(),
		Folders: s.Folders.Load(),
		Files:   s.Files.Load(),
		New:     s.New.Load(),
		Moved:   s.Moved.Load(),
		Changed: s.Changed.Load(),
		Missing: s.Missing.Load(),
		Removed: s.Removed.Load(),
		Errors:  s.Errors.Load(),
	}
}

// reset sets every counter back to zero, before a new scan.
func (s *Status) reset() {
	for _, c := range []*atomic.Int64{&s.Folders, &s.Files, &s.New, &s.Moved, &s.Changed, &s.Missing, &s.Removed, &s.Errors} {
		c.Store(0)
	}
}
```

`[]*atomic.Int64{&s.Folders, …}` is a slice of *pointers* to the counters, so the loop can reset the real counters, not copies.

2. Create `internal/scan/scanner.go` with the type and its helpers:

```go
// Package scan keeps the database in step with the files on disk.
package scan

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/flight"
	"github.com/elangelo/fotodirbrowser/internal/media"
	"github.com/elangelo/fotodirbrowser/internal/store"
)

// ProbeFunc reads one file's metadata. Tests replace it with a fake.
type ProbeFunc func(ctx context.Context, path string) (media.Info, error)

// Scanner compares the media directory with the database and fixes the differences.
type Scanner struct {
	mediaDir string
	root     *os.Root
	store    *store.Store
	probe    ProbeFunc
	folders  flight.Group[string] // one reconcile per folder at a time
	workers  int                  // how many files to probe at the same time

	Reextract bool   // probe every file, even unchanged ones
	Status    Status // live progress counters
}

// New creates a Scanner for mediaDir. Call Close when done.
func New(mediaDir string, st *store.Store) (*Scanner, error) {
	root, err := os.OpenRoot(mediaDir)
	if err != nil {
		return nil, err
	}
	s := &Scanner{
		mediaDir: mediaDir,
		root:     root,
		store:    st,
		workers:  runtime.NumCPU(),
	}
	s.probe = func(ctx context.Context, p string) (media.Info, error) {
		return media.Probe(ctx, p, time.Local)
	}
	return s, nil
}

// Close releases the media directory.
func (s *Scanner) Close() error {
	return s.root.Close()
}

// rel turns a database path like "/2020/a.jpg" into a name os.Root accepts:
// "2020/a.jpg". The root "/" becomes ".".
func rel(p string) string {
	r := strings.TrimPrefix(p, "/")
	if r == "" {
		return "."
	}
	return r
}

// skip says whether a directory entry should be ignored.
func skip(name string) bool {
	return strings.HasPrefix(name, ".") || name == "@eaDir"
}
```

- In `New`, `s.probe` is set to an inline function that calls `media.Probe` with `time.Local`, your machine's time zone.
- **`path` vs `path/filepath`:** `path.Join("/2020", "a.jpg")` works on the database's slash paths. `filepath.Join` builds paths for the operating system. Use `path` for database paths and `filepath` for disk paths.

This import list is what the file needs once round 4 is done. Until then the compiler complains, for example `"errors" imported and not used`; that's expected.

✅ `go build ./...` only reports unused imports, nothing else.

### Round 3: the pieces of a reconcile

A reconcile collects one `job` per file that needs a database write, does the slow work for all of them (fingerprints, probing), and only then writes everything in one short transaction. SQLite allows one writer at a time, so slow work must never happen *inside* the transaction.

**Do:** add to `scanner.go`:

```go
// job is one media file on disk that needs a database write.
type job struct {
	path        string // database path, e.g. "/2020/a.jpg"
	name        string
	size, mtime int64
	fingerprint string
	row         *store.Media // existing row to update, or nil
	moveFrom    *store.Media // row to re-point here (a moved or renamed file), or nil
	needProbe   bool
	info        media.Info // filled in by probeAll
	probeErr    error
}

// fingerprint opens a file inside the media directory and fingerprints it.
func (s *Scanner) fingerprint(p string, size int64) (string, error) {
	f, err := s.root.Open(rel(p))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return Fingerprint(f, size)
}

// write stores one job in the database.
func (s *Scanner) write(ctx context.Context, tx *store.Tx, folderID int64, j job) error {
	if j.moveFrom != nil {
		return tx.MoveMedia(ctx, j.moveFrom.ID, folderID, j.name, j.mtime)
	}

	var m store.Media
	if j.row != nil {
		m = *j.row // start from what we had
	} else {
		m = store.Media{FolderID: folderID, Name: j.name}
	}

	if j.needProbe {
		if j.probeErr != nil {
			slog.Warn("probe failed", "path", j.path, "err", j.probeErr)
			s.Status.Errors.Add(1)
		}
		m.Size, m.MTime, m.Fingerprint = j.size, j.mtime, j.fingerprint
		fill(&m, j.info, j.name)
	}

	if j.row != nil {
		return tx.UpdateMedia(ctx, &m)
	}
	return tx.InsertMedia(ctx, &m)
}

// fill copies what Probe found into a media row.
func fill(m *store.Media, info media.Info, name string) {
	m.Kind = media.Kind(name)
	m.Width, m.Height, m.Orientation = info.Width, info.Height, info.Orientation
	m.Duration, m.Camera = info.Duration, info.Camera
	if info.TakenAt.IsZero() {
		// No date inside the file: use the file's own time, as wall clock.
		m.TakenAt = media.WallClock(time.Unix(m.MTime, 0), time.Local).Unix()
	} else {
		m.TakenAt = info.TakenAt.Unix()
	}
}

func mediaIDs(list []store.Media) []int64 {
	var ids []int64
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return ids
}

func folderIDs(list []store.Folder) []int64 {
	var ids []int64
	for _, f := range list {
		ids = append(ids, f.ID)
	}
	return ids
}
```

And a first, simple `probeAll` that probes the files one by one (step 1.7 makes it parallel):

```go
// probeAll fills in info for every job that needs probing, one by one.
func (s *Scanner) probeAll(ctx context.Context, jobs []job) {
	for i := range jobs {
		if !jobs[i].needProbe {
			continue
		}
		j := &jobs[i]
		j.info, j.probeErr = s.probe(ctx, filepath.Join(s.mediaDir, rel(j.path)))
	}
}
```

- **Why `j := &jobs[i]` and not `for _, j := range jobs`?** `range` hands you a *copy* of each element. Filling in a copy changes nothing in the slice. A pointer to `jobs[i]` changes the real element. This is one of the most common Go beginner bugs.
- **`m = *j.row`** is the opposite: `*` follows the pointer and copies the row into `m`, so changing `m` doesn't change the original.
- **A failed probe is not fatal.** A corrupt file is logged, counted in `Status.Errors`, and stored with size 0×0, so the next scan doesn't try again and again.

✅ `go build ./...` still only reports unused imports; round 4 uses them.

### Round 4: `reconcile`

Here's the whole function. Read it next to the algorithm in plan §3.2; the comments mark each part.

```go
// ReconcileFolder brings one folder (not its subfolders) in line with the disk.
// Callers asking for the same folder at the same time share one run.
func (s *Scanner) ReconcileFolder(ctx context.Context, p string) error {
	return s.folders.Do(ctx, p, func(ctx context.Context) error {
		return s.reconcile(ctx, p)
	})
}

func (s *Scanner) reconcile(ctx context.Context, p string) error {
	folder, err := s.store.FolderByPath(ctx, p)
	if errors.Is(err, store.ErrNotFound) && p != "/" {
		// The parent hasn't been scanned yet: do that first, it creates our row.
		if err := s.ReconcileFolder(ctx, path.Dir(p)); err != nil {
			return err
		}
		folder, err = s.store.FolderByPath(ctx, p)
	}
	if err != nil {
		return err
	}
	s.Status.Folders.Add(1)

	now := time.Now().Unix()
	rows, err := s.store.MediaInFolder(ctx, folder.ID)
	if err != nil {
		return err
	}
	children, err := s.store.ChildFolders(ctx, folder.ID)
	if err != nil {
		return err
	}

	dirInfo, err := s.root.Stat(rel(p))
	if errors.Is(err, fs.ErrNotExist) {
		// The whole directory is gone: mark it, its files and its subfolders missing.
		return s.store.WithTx(ctx, func(tx *store.Tx) error {
			if err := tx.SetMissing(ctx, "folders", []int64{folder.ID}, now); err != nil {
				return err
			}
			if err := tx.SetMissing(ctx, "media", mediaIDs(rows), now); err != nil {
				return err
			}
			return tx.SetMissing(ctx, "folders", folderIDs(children), now)
		})
	}
	if err != nil {
		return err
	}

	entries, err := fs.ReadDir(s.root.FS(), rel(p))
	if err != nil {
		return err
	}

	// Index the database rows by name. Whatever is left at the end isn't on disk.
	byName := make(map[string]store.Media, len(rows))
	for _, m := range rows {
		byName[m.Name] = m
	}
	childByName := make(map[string]store.Folder, len(children))
	for _, c := range children {
		childByName[c.Name] = c
	}

	var jobs []job
	var subdirs []string
	claimed := make(map[int64]bool) // rows already re-pointed in this run

	for _, entry := range entries {
		name := entry.Name()
		if skip(name) {
			continue
		}
		if entry.IsDir() {
			subdirs = append(subdirs, name)
			delete(childByName, name)
			continue
		}
		if media.Kind(name) == "" {
			continue
		}
		s.Status.Files.Add(1)

		info, err := entry.Info()
		if err != nil {
			return err
		}
		j := job{path: path.Join(p, name), name: name, size: info.Size(), mtime: info.ModTime().Unix()}

		row, ok := byName[name]
		delete(byName, name)
		if ok {
			unchanged := row.Size == j.size && row.MTime == j.mtime
			if unchanged && row.MissingSince == nil && !s.Reextract {
				continue // nothing to do
			}
			j.row = &row
			if unchanged && !s.Reextract {
				// It came back after being marked missing: just clear the mark.
				jobs = append(jobs, j)
				continue
			}
			s.Status.Changed.Add(1)
		}

		j.fingerprint, err = s.fingerprint(j.path, j.size)
		if err != nil {
			return err
		}

		if j.row == nil {
			// A new name in this folder. Is it a file we already know, moved here?
			candidates, err := s.store.FindByFingerprint(ctx, j.size, j.fingerprint)
			if err != nil {
				return err
			}
			for _, c := range candidates {
				if claimed[c.ID] {
					continue
				}
				if _, err := s.root.Stat(rel(c.Path)); errors.Is(err, fs.ErrNotExist) {
					j.moveFrom = &c
					claimed[c.ID] = true
					if c.FolderID == folder.ID {
						delete(byName, c.Name) // renamed in this folder: the old name isn't missing
					}
					break
				}
			}
			if j.moveFrom != nil {
				s.Status.Moved.Add(1)
			} else {
				s.Status.New.Add(1)
			}
		}

		j.needProbe = j.moveFrom == nil
		jobs = append(jobs, j)
	}

	s.probeAll(ctx, jobs)

	// All slow work is done. Now write everything in one short transaction.
	return s.store.WithTx(ctx, func(tx *store.Tx) error {
		for _, j := range jobs {
			if err := s.write(ctx, tx, folder.ID, j); err != nil {
				return err
			}
		}

		var gone []int64
		for _, m := range byName {
			gone = append(gone, m.ID)
		}
		s.Status.Missing.Add(int64(len(gone)))
		if err := tx.SetMissing(ctx, "media", gone, now); err != nil {
			return err
		}

		for _, name := range subdirs {
			child := store.Folder{ParentID: &folder.ID, Path: path.Join(p, name), Name: name}
			if err := tx.UpsertFolder(ctx, &child); err != nil {
				return err
			}
		}
		var goneFolders []int64
		for _, c := range childByName {
			goneFolders = append(goneFolders, c.ID)
		}
		if err := tx.SetMissing(ctx, "folders", goneFolders, now); err != nil {
			return err
		}

		// Last: only now does this folder count as up to date.
		return tx.SetFolderMTime(ctx, folder.ID, dirInfo.ModTime().Unix())
	})
}
```

Walking through it:
1. **Find the folder's row.** If the parent hasn't been scanned yet, there's no row: reconcile the parent first, which creates it. (That happens in Phase 2, when the web server opens a folder on a fresh database.)
2. **Is the directory gone?** Then mark the folder, all its files *and* its subfolders missing, in one transaction, and stop. Marking the subfolders matters: the full scan later deletes missing folders, and a folder can't be deleted while a row still points at it.
3. **Index the database rows by name** in maps. `m, ok := byName[name]` is the "comma ok" form: `ok` says whether the key was there, like `TryGetValue`. `delete(byName, name)` removes a key; every row left at the end has no file on disk.
4. **Walk the directory entries.** Subdirectories are only noted here; files are compared with their row:
   - same size and mtime, not missing → nothing to do;
   - same size and mtime but marked missing → it came back, clear the mark;
   - changed → fingerprint and probe again;
   - no row → fingerprint, then look for a row with the same fingerprint whose file is gone: that's a **move**. Otherwise it's new.
5. **`claimed`** stops two copies of one file from both "moving" the same old row.
6. **Probe**, then **write everything in one transaction**: the jobs, the missing files, the subfolder rows, and *last* the folder's mtime. If anything fails before that, the folder still looks changed next time and is simply done again. Every step is safe to repeat.

`&row` and `&c` point at loop variables. Since Go 1.22 every loop round gets its own variable, so each pointer points at a different row. (Older Go versions reused one variable; you'll find warnings about that in old blog posts.)

✅ `go build ./...` and `go vet ./...` work.

### Round 5: the whole tree

**Concepts:**
- **Recursion.** `ScanTree` reconciles one folder, then calls itself for each child folder. It asks the *database* for the children, which the reconcile just brought up to date; that includes missing ones, so a vanished folder tree is marked missing all the way down.
- **Delete only after a complete pass.** A moved file is first "missing" in its old folder and then found in its new one, or the other way round, depending on which folder comes first. Only when every folder has been visited is it certain that a missing file is really gone. A cancelled scan returns early and deletes nothing.
- **`ctx.Err()`** is non-nil once the context is cancelled. Checking it before each folder makes Ctrl-C stop the scan quickly.

**Do:** create `internal/scan/fullscan.go` with `ScanTree` and `FullScan` (`Run` comes in step 1.7):

```go
package scan

import (
	"context"
	"log/slog"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// ScanTree reconciles folder p and every folder below it.
func (s *Scanner) ScanTree(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return err // cancelled, e.g. Ctrl-C
	}
	if err := s.ReconcileFolder(ctx, p); err != nil {
		return err
	}
	folder, err := s.store.FolderByPath(ctx, p)
	if err != nil {
		return err
	}
	children, err := s.store.ChildFolders(ctx, folder.ID)
	if err != nil {
		return err
	}
	for _, c := range children {
		if err := s.ScanTree(ctx, c.Path); err != nil {
			return err
		}
	}
	return nil
}

// FullScan reconciles the whole tree, then deletes what is still missing.
// Moves are resolved by then, whatever order the folders were visited in.
func (s *Scanner) FullScan(ctx context.Context) error {
	s.Status.reset()
	s.Status.Running.Store(true)
	defer s.Status.Running.Store(false)
	start := time.Now()

	if err := s.ScanTree(ctx, "/"); err != nil {
		return err // incomplete: don't delete anything
	}

	err := s.store.WithTx(ctx, func(tx *store.Tx) error {
		removed, err := tx.DeleteMissing(ctx, time.Now().Unix())
		s.Status.Removed.Store(removed)
		return err
	})
	if err != nil {
		return err
	}

	st := s.Status.Snapshot()
	slog.Info("scan done", "folders", st.Folders, "files", st.Files, "new", st.New,
		"moved", st.Moved, "changed", st.Changed, "removed", st.Removed,
		"errors", st.Errors, "took", time.Since(start).Round(time.Millisecond))
	return nil
}
```

✅ `go build ./...` works.

### Round 6: scenario tests

**Concepts:**
- **Struct embedding in tests.** `testScanner` embeds `*Scanner`, so all the scanner's fields and methods are available directly on it (`ts.FullScan(…)`), plus some test extras. Embedding is Go's composition: it looks like inheritance but is just "forward these to the inner value".
- **A fake.** The fake probe counts its calls and returns fixed data. File contents can be any text: the fake never reads them.
- **`os.Chtimes`** changes a file's mtime, to simulate an edit the scanner must notice.

**Do:** create `internal/scan/scanner_test.go` with the helpers and the first scenario:

```go
package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/media"
	"github.com/elangelo/fotodirbrowser/internal/store"
)

// testScanner is a Scanner on an empty temp media dir, with a fake probe
// that only counts how often it's called.
type testScanner struct {
	*Scanner
	dir    string
	st     *store.Store
	probes atomic.Int32
}

func newTestScanner(t *testing.T) *testScanner {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	dir := t.TempDir()
	sc, err := New(dir, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })

	ts := &testScanner{Scanner: sc, dir: dir, st: st}
	sc.probe = func(ctx context.Context, path string) (media.Info, error) {
		ts.probes.Add(1)
		return media.Info{Kind: media.Kind(path), Width: 4, Height: 3, Orientation: 1}, nil
	}
	return ts
}

// writeFile creates a file (and its folders) below the media dir.
func (ts *testScanner) writeFile(t *testing.T, name, data string) {
	t.Helper()
	p := filepath.Join(ts.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// scan runs a full scan and fails the test on error.
func (ts *testScanner) scan(t *testing.T) {
	t.Helper()
	if err := ts.FullScan(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// media returns the rows in folder p, keyed by name.
func (ts *testScanner) media(t *testing.T, p string) map[string]store.Media {
	t.Helper()
	f, err := ts.st.FolderByPath(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ts.st.MediaInFolder(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]store.Media{}
	for _, m := range list {
		byName[m.Name] = m
	}
	return byName
}

func TestNewFilesAreInserted(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.writeFile(t, "2020/b.mp4", "video b")
	ts.writeFile(t, "2020/notes.txt", "not media")

	ts.scan(t)

	got := ts.media(t, "/2020")
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2: %v", len(got), got)
	}
	if got["b.mp4"].Kind != "video" {
		t.Errorf("b.mp4 kind = %q, want video", got["b.mp4"].Kind)
	}
	if n := ts.probes.Load(); n != 2 {
		t.Errorf("probed %d times, want 2", n)
	}
}
```

Then write one test per scenario yourself. Each follows the same pattern: create files, `ts.scan(t)`, change something on disk, `ts.scan(t)` again, check the rows.
- `TestSecondScanChangesNothing`: no probes and no reported changes on the second run.
- `TestChangedFileIsProbedAgain`: rewrite a file, move its mtime an hour ahead.
- `TestRenameKeepsID`: rename a file in its folder; same id afterwards.
- `TestMoveToOtherFolderKeepsID`: move a file to a new folder; same id.
- `TestRenamedFolderKeepsIDs`: rename a whole folder; the file keeps its id, the old folder row is gone, the status says 1 moved and 0 removed.
- `TestCopyGetsSecondRow`: two files with the same contents get two rows.
- `TestDeletedFileIsMarkedMissing`: after `ReconcileFolder` the row is marked missing; after a full scan it's gone.
- `TestJunkIsIgnored`: `.a.jpg.partial`, `.hidden/a.jpg` and `@eaDir/a.jpg` are never probed.

<details><summary>Spoiler: all scenario tests</summary>

```go
func TestSecondScanChangesNothing(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	ts.probes.Store(0)

	ts.scan(t)

	if n := ts.probes.Load(); n != 0 {
		t.Errorf("second scan probed %d times, want 0", n)
	}
	st := ts.Status.Snapshot()
	if st.New+st.Moved+st.Changed+st.Missing+st.Removed != 0 {
		t.Errorf("second scan reported changes: %+v", st)
	}
}

func TestChangedFileIsProbedAgain(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "photo a")
	ts.scan(t)
	ts.probes.Store(0)

	ts.writeFile(t, "a.jpg", "photo a, edited")
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(ts.dir, "a.jpg"), later, later)
	ts.scan(t)

	if n := ts.probes.Load(); n != 1 {
		t.Errorf("probed %d times, want 1", n)
	}
	if got := ts.media(t, "/")["a.jpg"].Size; got != int64(len("photo a, edited")) {
		t.Errorf("size = %d, want the new size", got)
	}
}

func TestRenameKeepsID(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020")["a.jpg"].ID

	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/renamed.jpg"))
	ts.scan(t)

	got := ts.media(t, "/2020")
	if len(got) != 1 || got["renamed.jpg"].ID != before {
		t.Errorf("after rename: %v, want only renamed.jpg with id %d", got, before)
	}
}

func TestMoveToOtherFolderKeepsID(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020")["a.jpg"].ID

	os.MkdirAll(filepath.Join(ts.dir, "2021"), 0o755)
	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2021/a.jpg"))
	ts.scan(t)

	if got := ts.media(t, "/2021")["a.jpg"].ID; got != before {
		t.Errorf("id in /2021 = %d, want %d", got, before)
	}
	if got := ts.media(t, "/2020"); len(got) != 0 {
		t.Errorf("/2020 still has %v", got)
	}
}

func TestRenamedFolderKeepsIDs(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/day/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020/day")["a.jpg"].ID

	os.Rename(filepath.Join(ts.dir, "2020/day"), filepath.Join(ts.dir, "2020/a-day-out"))
	ts.scan(t)

	if got := ts.media(t, "/2020/a-day-out")["a.jpg"].ID; got != before {
		t.Errorf("id = %d, want %d", got, before)
	}
	if _, err := ts.st.FolderByPath(t.Context(), "/2020/day"); err == nil {
		t.Error("old folder row still exists")
	}
	if st := ts.Status.Snapshot(); st.Moved != 1 || st.Removed != 0 {
		t.Errorf("status %+v, want moved=1 removed=0", st)
	}
}

func TestCopyGetsSecondRow(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "same bytes")
	ts.scan(t)
	ts.writeFile(t, "copy.jpg", "same bytes")
	ts.scan(t)

	got := ts.media(t, "/")
	if len(got) != 2 || got["a.jpg"].ID == got["copy.jpg"].ID {
		t.Errorf("got %v, want two different rows", got)
	}
}

func TestDeletedFileIsMarkedMissing(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "photo a")
	ts.scan(t)

	os.Remove(filepath.Join(ts.dir, "a.jpg"))
	if err := ts.ReconcileFolder(t.Context(), "/"); err != nil {
		t.Fatal(err)
	}
	if m := ts.media(t, "/")["a.jpg"]; m.MissingSince == nil {
		t.Errorf("after reconcile: %+v, want missing_since set", m)
	}

	ts.scan(t) // a full scan deletes what is still missing
	if got := ts.media(t, "/"); len(got) != 0 {
		t.Errorf("after full scan: %v, want no rows", got)
	}
}

func TestJunkIsIgnored(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, ".a.jpg.partial", "rsync temp file")
	ts.writeFile(t, ".hidden/a.jpg", "hidden folder")
	ts.writeFile(t, "@eaDir/a.jpg", "Synology thumbnails")
	ts.scan(t)

	if n := ts.probes.Load(); n != 0 {
		t.Errorf("probed %d times, want 0", n)
	}
	if _, err := ts.st.FolderByPath(t.Context(), "/@eaDir"); err == nil {
		t.Error("@eaDir got a folder row")
	}
}
```
</details>

✅ `go test ./internal/scan -v` passes, every scenario.

<details><summary>Errors you might hit</summary>

- **`statat /: path escapes from parent`**: a path with a leading slash went to `os.Root`. Pass it through `rel` first.
- **`FOREIGN KEY constraint failed` at the end of a full scan**: a folder row is being deleted while media or subfolder rows still point at it. Check that a vanished directory also marks its media and subfolders missing (part 2 of `reconcile`).
- **The rename test gets a new id**: the old name is still in `byName` after the move, so it's marked missing and later deleted. Check the `delete(byName, c.Name)` for moves within the same folder.
- **`panic: assignment to entry in nil map`**: a map was used before `make`. In `flight`, the `if g.inflight == nil` check is missing.
</details>

## Step 1.7: Faster, safely, and continuously

### Round 1: probe several files at the same time

Probing is slow: one `ffprobe` per video. Your machine has several CPU cores, so probe several files at once, but not hundreds: each one is a separate program.

**Concepts:**
- **Goroutines are cheap;** starting 1,000 is fine. Running 1,000 `ffprobe` processes at once isn't. So limit how many run *at the same time*.
- **A semaphore is a buffered channel.** `sem := make(chan struct{}, n)` is a channel that holds up to `n` empty values.
  - `sem <- struct{}{}` puts one in: "take a slot". When `n` are in already, it waits.
  - `<-sem` takes one out: "give the slot back".
  - `struct{}` is a type that takes zero bytes: only the count matters.
- **`wg.Go(func() { … })`** starts a goroutine and counts it; `wg.Wait()` waits for all of them.
- **The goroutine uses `i` from the loop.** Since Go 1.22 each loop round has its own `i`, so every goroutine sees its own value.
- **No locks needed here,** because every goroutine writes only its *own* element `jobs[i]`. Different elements of a slice are different memory.

**Do:** replace `probeAll` in `scanner.go` with the parallel version, and add `"sync"` to the imports:

```go
// probeAll fills in info for every job that needs probing,
// at most s.workers at the same time.
func (s *Scanner) probeAll(ctx context.Context, jobs []job) {
	sem := make(chan struct{}, s.workers)
	var wg sync.WaitGroup
	for i := range jobs {
		if !jobs[i].needProbe {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}        // take a slot; waits while all slots are taken
			defer func() { <-sem }() // give the slot back
			j := &jobs[i]            // each goroutine writes only its own job: no race
			j.info, j.probeErr = s.probe(ctx, filepath.Join(s.mediaDir, rel(j.path)))
		})
	}
	wg.Wait()
}
```

Then a test that measures it. 200 fake files whose probe takes 10 ms each: one at a time that's 2 seconds, 8 at a time about 0.3 seconds. Add to `scanner_test.go`:

```go
func TestManyFilesAreProbedInParallel(t *testing.T) {
	ts := newTestScanner(t)
	ts.workers = 8
	for i := 0; i < 200; i++ {
		ts.writeFile(t, filepath.Join("big", fmt.Sprintf("%03d.jpg", i)), fmt.Sprint(i))
	}
	slow := ts.probe
	ts.probe = func(ctx context.Context, path string) (media.Info, error) {
		time.Sleep(10 * time.Millisecond)
		return slow(ctx, path)
	}

	start := time.Now()
	ts.scan(t)

	// One by one this takes 200 × 10 ms = 2 s; 8 at a time about 0.25 s.
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("scan took %v, want well under 2s", took)
	}
}
```

`slow := ts.probe` keeps the existing fake in a variable, and the new fake calls it after sleeping: a function wrapping a function, like the middleware in step 0.3.

✅ `go test ./internal/scan -v -run Parallel` passes in well under a second. Then change `ts.workers = 8` to `1` and run it again: it fails with `scan took 2.11…s, want well under 2s`. Change it back.

### Round 2: the race detector

**Concepts:**
- **A data race** is two goroutines touching the same memory at the same time, at least one of them writing. The result is unpredictable, and the bug may show up once a month. C# has the same problem; Go has a tool that finds it.
- **`go test -race`** builds your code with extra checks on every memory access, and reports races with the two lines of code involved. It needs a C compiler (gcc), which you have; your normal builds stay `CGO_ENABLED=0`.
- **What's safe here:** goroutines writing to *different* slice elements; atomic counters; a map behind a mutex.
- **What isn't:** several goroutines `append`ing to one shared slice, or reading and writing one plain variable.

**Do:** see one for yourself. Temporarily change the inside of `probeAll`'s goroutine to collect results in a shared slice:

```go
	var results []media.Info // above the loop
	// … and inside wg.Go(func() { … }):
			info, _ := s.probe(ctx, filepath.Join(s.mediaDir, rel(j.path)))
			results = append(results, info)
```

Run `go test -race -run Parallel ./internal/scan`. It fails with a report like:

```
WARNING: DATA RACE
Read at 0x00c000016498 by goroutine 56:
  github.com/elangelo/fotodirbrowser/internal/scan.(*Scanner).probeAll.func1()
      …/internal/scan/scanner.go:292 +0x344

Previous write at 0x00c000016498 by goroutine 77:
  github.com/elangelo/fotodirbrowser/internal/scan.(*Scanner).probeAll.func1()
```

Undo the change.

✅ `go test -race ./...` passes everything. Make `-race` a habit for every package with goroutines.

### Round 3: scan again every few hours

**Concepts:**
- **`time.NewTicker(every)`** sends a value on its channel `ticker.C` every `every`. `defer ticker.Stop()` stops it when the function ends.
- **`for { select { … } }`** loops forever, each time waiting for whichever comes first: the next tick, or `ctx.Done()`, which is closed when the context is cancelled (Ctrl-C). Then `return` ends the loop.

**Do:** add `Run` to `fullscan.go`:

```go
// Run does a full scan now, then one every `every`, until ctx is cancelled.
// With every == 0 it scans once and returns.
func (s *Scanner) Run(ctx context.Context, every time.Duration) {
	if err := s.FullScan(ctx); err != nil && ctx.Err() == nil {
		slog.Error("scan failed", "err", err)
	}
	if every == 0 {
		return
	}

	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.FullScan(ctx); err != nil && ctx.Err() == nil {
				slog.Error("scan failed", "err", err)
			}
		}
	}
}
```

Errors are logged, not returned: one failed scan shouldn't stop the next one. After Ctrl-C, `ctx.Err() != nil` and the "error" is just the cancellation, so it isn't logged.

✅ `go build ./...` and `go test -race ./...` work. `Run` gets its test drive in step 1.8.

## Step 1.8: Wiring it up: `scan`, background scanning, progress

### Round 1: two commands: `serve` and `scan`

**Concepts:**
- **`os.Args`** holds the command line: `os.Args[0]` is the program, `os.Args[1]` the first word after it. `os.Args[2:]` is everything from the third element on: a *slice expression*, like C#'s `args[2..]`.
- **`switch command { case "serve": … }`** picks the subcommand, with `serve` as the default when there's no word at all.
- **`flag.NewFlagSet`** parses one subcommand's options:
  - `flags.String("path", "", "…")` declares `--path` with a default `""` and a help text. It returns a *pointer* to where the value will be stored after parsing, so you read it as `*path`.
  - `flags.Parse(args)` does the parsing. `--help` prints the help texts automatically.
- **One context for everything.** The Ctrl-C context from step 0.7 moves to the top of `run`, so the scan command can be stopped with Ctrl-C too.
- **Defers run in reverse order.** `run` opens the store, then the scanner; when it returns, the scanner closes first, then the store.

**Do:** restructure `main.go`. `run` keeps the shared setup and picks the command; the server code you wrote in step 0.7 moves into its own function `serve`. Here's `run` and the new `scanCommand`:

```go
func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	// Cancelled on Ctrl-C or `docker stop`; every long-running part listens to it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, filepath.Join(cfg.DataDir, "fotodirbrowser.db"))
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	sc, err := scan.New(cfg.MediaDir, st)
	if err != nil {
		return err
	}
	defer sc.Close()

	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "serve":
		return serve(ctx, cfg, sc)
	case "scan":
		return scanCommand(ctx, sc, os.Args[2:])
	default:
		return fmt.Errorf("unknown command %q; use serve or scan", command)
	}
}

// scanCommand handles `fotodirbrowser scan [--path /2020] [--reextract]`.
func scanCommand(ctx context.Context, sc *scan.Scanner, args []string) error {
	flags := flag.NewFlagSet("scan", flag.ExitOnError)
	path := flags.String("path", "", "only scan this folder and what's below it, e.g. /2020")
	reextract := flags.Bool("reextract", false, "read the metadata of every file again")
	flags.Parse(args)

	sc.Reextract = *reextract
	if *path != "" {
		return sc.ScanTree(ctx, *path)
	}
	return sc.FullScan(ctx)
}
```

Add `"flag"`, `"path/filepath"` and the `scan` and `store` packages to the imports.

Then turn the rest of your old `run` into `serve`. Move the code that builds `static`, the `http.Server`, and the start/shutdown part into:

```go
func serve(ctx context.Context, cfg config.Config, sc *scan.Scanner) error {
	// … the server code from your old run(), without the signal.NotifyContext lines:
	// ctx now comes in as a parameter
}
```

The full version, with the extra lines from rounds 2–4, is in the spoiler at the end of round 4.

✅ The plan's first check:
```bash
export MEDIA_DIR=docs/example
go run ./cmd/fotodirbrowser scan     # first run: everything is new
go run ./cmd/fotodirbrowser scan     # second run: new=0 moved=0 changed=0 removed=0
go run ./cmd/fotodirbrowser scan --help
go run ./cmd/fotodirbrowser bogus    # error: unknown command "bogus"; use serve or scan
```
The `scan done` log line shows the counters of each run.

### Round 2: scan in the background while serving

**Concepts:**
- **Every goroutine needs a way to stop.** The background scan gets `ctx`, so Ctrl-C stops it.
- **And someone must wait for it.** `run` closes the store when it returns. If the scan were still running at that moment, it would use a closed database. So `serve` waits for the scan to finish first.
- **A `done` channel** is the simplest "I'm finished" signal: the goroutine closes it at the end (`defer close(done)`), and `<-done` waits for that.

**Do:** in `serve`, before starting the HTTP server:

```go
	// The background scan stops when ctx is cancelled; done tells us it has.
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc.Run(ctx, cfg.ScanInterval)
	}()
```

and after `srv.Shutdown(…)` succeeded:

```go
	<-done // wait for the scan to stop before run() closes the store
```

✅ `go run ./cmd/fotodirbrowser serve` logs `scan done` shortly after starting; Ctrl-C still stops it cleanly.

### Round 3: `/api/status`

**Concepts:**
- **A function that returns a handler.** `StatusHandler(sc)` returns an `http.HandlerFunc` that remembers `sc`: a closure, like the middleware in step 0.3. That's how a handler gets what it needs without global variables.
- **Encoding JSON** straight into the response: `json.NewEncoder(w).Encode(v)`. The struct tags on `StatusSnapshot` name the fields.

**Do:**
1. Create `internal/api/status.go` with `StatusHandler`:

```go
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/scan"
)

// StatusHandler answers GET /api/status with the scanner's counters as JSON.
func StatusHandler(sc *scan.Scanner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sc.Status.Snapshot())
	}
}
```
2. Give `setupRouter` a third parameter, `sc *scan.Scanner`, pass `sc` from `serve`, and register the route:
   ```go
	mux.HandleFunc("GET /api/status", api.StatusHandler(sc))
   ```

✅ `curl -s localhost:3000/api/status` prints the counters as JSON.

### Round 4: live progress with server-sent events

**Concepts:**
- **Server-sent events (SSE)** are a response that never ends. The server keeps writing small messages in the format `data: …` followed by an empty line, and the browser receives each one as it arrives. In JavaScript it's one line: `new EventSource('/api/events')`.
- **Flushing.** Go collects what you write in a buffer and sends it in big pieces. `http.NewResponseController(w).Flush()` sends what's there *now*. It reaches the real connection through the `Unwrap` method you gave your logging wrapper in step 0.3.
- **When the browser leaves,** `r.Context()` is cancelled; that's the signal to stop the loop.

**Do:**
1. Add `EventsHandler` to `status.go`:

```go
// EventsHandler answers GET /api/events: it keeps the response open and
// sends the counters once a second, as server-sent events.
func EventsHandler(sc *scan.Scanner) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		rc := http.NewResponseController(w)

		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			data, err := json.Marshal(sc.Status.Snapshot())
			if err != nil {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			if err := rc.Flush(); err != nil {
				return // the browser went away
			}

			select {
			case <-r.Context().Done():
				return // the browser closed the page
			case <-ticker.C:
			}
		}
	}
}
```
2. Register it: `mux.HandleFunc("GET /api/events", api.EventsHandler(sc))`.
3. Try it: `curl -N localhost:3000/api/events` prints a line every second (`-N` tells curl not to buffer). Now, with that curl still running, press Ctrl-C on the server. It hangs for 10 seconds and ends with:
   ```
   error: shutdown: context deadline exceeded
   ```
   `Shutdown` waits for open requests to finish, and an event stream never finishes. Its request context isn't cancelled by `Shutdown`, only when the *browser* leaves.
4. Fix it by deriving every request's context from your Ctrl-C `ctx`. In the `http.Server{…}` in `serve`, add one field:
   ```go
		// Every request's context is derived from ctx, so Ctrl-C also ends
		// long-running requests such as /api/events.
		BaseContext: func(net.Listener) context.Context { return ctx },
   ```
   and `"net"` to the imports. `BaseContext` is a function the server calls to get the starting context for its requests.

✅ With `curl -N` running, Ctrl-C now stops the server at once, with exit status 0 (`echo $?`).

<details><summary>Spoiler: the complete serve and setupRouter</summary>

```go
func serve(ctx context.Context, cfg config.Config, sc *scan.Scanner) error {
	fmt.Printf("Starting server on port %s\n", cfg.Addr)
	fmt.Printf("Media directory: %s\n", cfg.MediaDir)

	var static fs.FS = web.Files
	if cfg.Dev {
		static = os.DirFS("web")
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           setupRouter(cfg.MediaDir, static, sc),
		ReadHeaderTimeout: 10 * time.Second,
		// Every request's context is derived from ctx, so Ctrl-C also ends
		// long-running requests such as /api/events.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	// The background scan stops when ctx is cancelled; done tells us it has.
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc.Run(ctx, cfg.ScanInterval)
	}()

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()

	select {
	case err := <-errc:
		return fmt.Errorf("server failed to start: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	<-done // wait for the scan to stop before run() closes the store
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func setupRouter(mediaDir string, static fs.FS, sc *scan.Scanner) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", healthCheckHandler)

	dirHandler := api.NewDirectoryHandler(mediaDir)
	mux.Handle("GET /api/directory", dirHandler)
	mux.HandleFunc("GET /api/breadcrumb", dirHandler.ServeBreadcrumb)

	mux.HandleFunc("GET /api/status", api.StatusHandler(sc))
	mux.HandleFunc("GET /api/events", api.EventsHandler(sc))

	mediaFileServer := http.FileServer(http.Dir(mediaDir))
	mux.Handle("GET /api/media/{path...}", http.StripPrefix("/api/media", mediaFileServer))

	mux.Handle("GET /", http.FileServerFS(static))
	return logRequests(recoverPanics(mux))
}
```
</details>

<details><summary>Errors you might hit</summary>

- **`import cycle not allowed`**: for example `store` importing `scan` while `scan` imports `store`. Go prints the whole chain; the fix is always to move the import the other way: lower packages (`store`, `media`) never import higher ones (`scan`, `api`).
- **`error: shutdown: context deadline exceeded`** after Ctrl-C: an open `/api/events` request, see round 4.
- **`sql: database is closed`** in the log after Ctrl-C: the background scan was still running when `run` closed the store. Check the `<-done`.
</details>

### Round 5: the done-check on your own photos

```bash
export MEDIA_DIR=/path/to/your/library
go run ./cmd/fotodirbrowser scan     # first run: everything is new; this can take a while
go run ./cmd/fotodirbrowser scan     # second run: new=0 changed=0, and fast
sqlite3 data/fotodirbrowser.db 'select kind, count(*) from media group by kind'
sqlite3 data/fotodirbrowser.db 'select count(*) from media where width = 0'   # files the probe couldn't read
```

Then rename a folder on disk (say `2020-01-01` to `2020-01-01 bike day`) and run `scan` once more. The summary should say `moved=` with the number of files in it, and `removed=0`.

Finally start `serve`, open `http://localhost:3000/api/events` in the browser, and watch the counters while the startup scan runs.

## Wrap-up

Can you answer these without looking back?
1. Why must `foreign_keys` be in the connection string rather than executed once after `Open`?
2. What happens if the scanner crashes after writing a folder's media rows but before storing its mtime?
3. Why does the scanner probe files *before* opening the transaction?
4. When are media rows actually deleted, and why not as soon as the file is gone?
5. Why does `probeAll` use `&jobs[i]` instead of `for _, j := range jobs`?
6. What does `[K comparable]` allow, and what does it rule out?
7. Which of your tests would catch a data race, and how?
8. Why did Ctrl-C hang while an event stream was open, and what did `BaseContext` change?

Next: [Phase 2, browsing parity](tutorial-phase-2.md).
