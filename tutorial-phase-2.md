# Phase 2 tutorial: browsing parity

A companion to [plan.md](plan.md), Phase 2; the design is in plan §3.3 (thumbnails) and §3.4 (API). It assumes you've finished [Phase 1](tutorial-phase-1.md).

**By the end:**
- The web page gets everything from one new endpoint, `/api/dir`, answered from the database instead of by reading the disk.
- Real thumbnails: made once, kept on disk, and kept by the browser too. A folder of 300 photos loads a few MB instead of a few GB.
- Originals and videos stream with *Range* requests, so you can jump around in a video.
- Links like `?path=/2020/2020-01-01&media=IMG_1234.jpg` open the photo directly.
- The throwaway code from Phase 0 (`/api/directory`, `/api/breadcrumb`, `/api/media/…`) is gone.

Every round ends with a ✅ check. Commit after each one, so you can always go back to something that worked.

**Go ideas you'll meet:** error types and `errors.As`, a function type with a method (again), JSON details (`omitempty`, `null` vs `[]`), `strconv`, `http.ServeContent`, the `mime` package, arrays vs slices, temporary files and atomic renames, timeouts for other programs, a semaphore and `flight.Group` working together, `context.WithoutCancel`, interfaces declared by the code that *uses* them, a buffered channel as a queue, `select` with `default`, `httptest`.

**New package in this phase:**

```
internal/thumbs/   make thumbnails and previews, keep them on disk   steps 2.4–2.5
```

`internal/api` grows from two small handlers into the real API.

**Tools for this phase:**
- `sudo apt install libvips-tools jq`.
  - `libvips-tools` contains `vipsthumbnail`, which makes the photo thumbnails. Debian trixie ships version 8.16.
  - `jq` pretty-prints JSON in the terminal: `curl -s … | jq`.
- A browser with developer tools (F12), for the Network tab.

## Step 2.1: Errors become status codes, in one place

So far each handler wrote its own error answers with `http.Error`. With three new endpoints that each can fail in four ways, that gets repetitive. Instead, handlers *return* an error, and one piece of code turns errors into status codes:

| The handler returns… | The browser gets… |
|---|---|
| `nil` | whatever the handler wrote |
| a "bad request" error | `400` and the message |
| anything wrapping `store.ErrNotFound` or "file does not exist" | `404` |
| any other error | `500`, and the error goes to the log |

### Round 1: an error type of your own

**Concepts:**
- **An error is anything with an `Error() string` method.** `error` is a one-method interface, like the `http.Handler` you met in Phase 0. So you can make your own error types: a struct with extra fields, plus that one method.
- **`errors.Is` vs `errors.As`.**
  - `errors.Is(err, store.ErrNotFound)` asks "is this *the same value* somewhere in the chain of wrapped errors?". Good for fixed errors like `ErrNotFound`.
  - `errors.As(err, &he)` asks "is there an error *of this type* in the chain? If so, put it in `he`". You give it a *pointer to a variable* of the type you're looking for, and it fills that variable in. That's how you get at the extra fields, such as the status code. In C# it's roughly `catch (HttpException he)`.
- **A `switch` without a value** is a tidy chain of `if … else if …`: the first `case` whose condition is true runs.
- **`any`** is the type that accepts any value, like C#'s `object`. `writeJSON` takes `any` because it encodes whatever you give it.
- **`map[string]string{"error": "not found"}`** is a map written out in place. It encodes as `{"error":"not found"}`.
- **`w.WriteHeader(status)` before the body.** Headers and the status code go out first. Once you've written body bytes, changing them is too late.

**Do:** create `internal/api/handler.go`:

```go
package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// httpError is an error that carries its own HTTP status, such as 400.
type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

// badRequest returns an error that the adapter turns into a 400.
func badRequest(msg string) error {
	return &httpError{status: http.StatusBadRequest, msg: msg}
}

// handler is a handler that returns an error instead of writing one itself.
// Its ServeHTTP method turns that error into the right status code, in one place.
type handler func(w http.ResponseWriter, r *http.Request) error

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	err := h(w, r)
	if err == nil {
		return
	}

	var he *httpError
	switch {
	case errors.As(err, &he):
		writeJSON(w, he.status, map[string]string{"error": he.msg})
	case errors.Is(err, store.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		slog.Error("request failed", "path", r.URL.Path, "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

// writeJSON sends v as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
```

Read `ServeHTTP` slowly: it's the whole idea of this step.
- `handler` is a **function type with a method**, exactly the trick `http.HandlerFunc` uses (Phase 0, step 0.3). The difference is that the function returns an `error`.
- Because `handler` has a `ServeHTTP` method, it *is* an `http.Handler`, so the router accepts it.
- `handler(a.dir)` (in round 3) is a *type conversion*, not a call: it turns a method with the right signature into a `handler`.

✅ `go build ./...` works.

### Round 2: test it

A test can build a `handler` from a little function that only returns an error, and check what the browser would get. `httptest.NewRecorder()` is a fake `ResponseWriter` that remembers the status, headers and body.

**Do:** create `internal/api/api_test.go` with this test (the file grows later in this phase):

```go
func TestHandlerErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"not found", fmt.Errorf("media 7: %w", store.ErrNotFound), http.StatusNotFound},
		{"bad request", fmt.Errorf("wrapped: %w", badRequest("bad path")), http.StatusBadRequest},
		{"anything else", errors.New("disk on fire"), http.StatusInternalServerError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler(func(w http.ResponseWriter, r *http.Request) error { return tc.err })
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
		})
	}
}
```

Its imports are `errors`, `fmt`, `net/http`, `net/http/httptest`, `testing` and your `store` package.

✅ `go test ./internal/api -run TestHandlerErrors -v` shows three passing sub-tests.

<details><summary>Errors you might hit</summary>

- **`go vet` says `second argument to errors.As must be a non-nil pointer to either a type that implements error, or to any interface type`**
  You wrote `var he httpError` instead of `var he *httpError`. The `Error` method belongs to `*httpError` (the pointer), so the pointer type is the one that implements `error`, and that's what `errors.As` looks for.
</details>

### Round 3: the `API` struct

The handlers need the database, the scanner, and the media folder. Instead of passing those to every handler, put them in one struct, and make the handlers *methods* on it. `main` creates the struct once. That's all the dependency injection Go needs: no container, just a constructor function that takes what's needed, like constructor injection in ASP.NET.

**Concepts:**
- **`*os.Root`** is the media folder opened with `os.OpenRoot`, as the scanner does since Phase 1. Every file the API opens goes through it, so no request can ever read outside the media folder.
- **Why also `mediaDir` as a plain string?** The thumbnail tools (step 2.4) are separate programs. They need a normal path, not an `os.Root`.

**Do:**
1. Create `internal/api/api.go`. For now `Routes` registers nothing; each of the next steps adds one line to it:
   ```go
   package api

   import (
   	"net/http"
   	"os"

   	"github.com/elangelo/fotodirbrowser/internal/scan"
   	"github.com/elangelo/fotodirbrowser/internal/store"
   )

   // API holds what the handlers need. main builds one and calls Routes.
   type API struct {
   	store    *store.Store
   	scanner  *scan.Scanner
   	root     *os.Root // the media directory; every file is opened through it
   	mediaDir string   // the same directory as a plain path, for the thumbnail tools
   }

   // New creates the API. root must be opened on mediaDir.
   func New(st *store.Store, sc *scan.Scanner, root *os.Root, mediaDir string) *API {
   	return &API{store: st, scanner: sc, root: root, mediaDir: mediaDir}
   }

   // Routes registers every endpoint of the API on mux.
   func (a *API) Routes(mux *http.ServeMux) {
   }
   ```
2. In `cmd/fotodirbrowser/main.go`, `serve` needs the store, which `run` already has. Change the signature, and the call in `run`:
   ```go
   func serve(ctx context.Context, cfg config.Config, st *store.Store, sc *scan.Scanner) error {
   ```
   ```go
   	case "serve":
   		return serve(ctx, cfg, st, sc)
   ```
3. In `serve`, right after the `static` lines, open the media folder and build the API:
   ```go
   	root, err := os.OpenRoot(cfg.MediaDir)
   	if err != nil {
   		return err
   	}
   	defer root.Close()

   	a := api.New(st, sc, root, cfg.MediaDir)
   ```
4. Give `setupRouter` the API, and let it register its routes first:
   ```go
   func setupRouter(mediaDir string, static fs.FS, sc *scan.Scanner, a *api.API) http.Handler {
   	mux := http.NewServeMux()
   	a.Routes(mux)
   	// … everything that was there stays
   ```
   and pass `a` where `serve` calls it: `setupRouter(cfg.MediaDir, static, sc, a)`.

✅ `go build ./...` works and the server runs exactly as before. Nothing uses the API yet.

## Step 2.2: `GET /api/dir`

This endpoint replaces both `/api/directory` and `/api/breadcrumb`. One request gives the page everything about one folder:

```json
{
  "path": "/2020/2020-01-01",
  "name": "2020-01-01",
  "breadcrumbs": [{"name": "Home", "path": "/"}, {"name": "2020", "path": "/2020"}, …],
  "prev": "/2019/2019-12-31",
  "next": "/2020/2020-01-02",
  "tags": [],
  "folders": [],
  "media": [
    {"id": 188, "type": "image", "name": "IMG_1234.jpg", "path": "/2020/2020-01-01/IMG_1234.jpg",
     "width": 2448, "height": 3264, "takenAt": 1577872800, "size": 1917805,
     "thumb": "/api/thumb/188/thumb?v=1577872800", "preview": "/api/thumb/188/preview?v=1577872800"}
  ]
}
```

### Round 1: the queries the page needs

**Concepts:**
- **"Visible"** means: on disk (`missing_since IS NULL`) and not hidden (`hidden = 0`; nothing sets that until Phase 3, but the page should already respect it).
- **`COLLATE NOCASE`** sorts `apple.jpg` and `Banana.jpg` the way a person expects, ignoring upper and lower case.
- **Never put request input into SQL text.** The sort order is part of the SQL, so it can't be a `?` parameter. Instead the store takes a `bool`, and picks one of two fixed strings itself.
- **The same loop twice is a hint.** `ChildFolders` and the new `VisibleChildFolders` differ only in their `WHERE`. Move the loop into a helper `queryFolders`, the way `queryMedia` already works for media.

**Do:**
1. In `internal/store/folders.go`, replace `ChildFolders` with these three functions:
   ```go
   // ChildFolders lists the folders directly inside parentID, sorted by name,
   // including ones that are marked missing.
   func (s *Store) ChildFolders(ctx context.Context, parentID int64) ([]Folder, error) {
   	return s.queryFolders(ctx, `parent_id = ? ORDER BY name`, parentID)
   }

   // VisibleChildFolders lists the subfolders the web page shows:
   // on disk and not hidden, sorted by name.
   func (s *Store) VisibleChildFolders(ctx context.Context, parentID int64) ([]Folder, error) {
   	return s.queryFolders(ctx,
   		`parent_id = ? AND missing_since IS NULL AND hidden = 0 ORDER BY name COLLATE NOCASE`, parentID)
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
   ```
2. In `internal/store/media.go`, add:
   ```go
   // VisibleMedia lists the media the web page shows for a folder: on disk and
   // not hidden. byName sorts by file name; otherwise by capture time, then name.
   func (s *Store) VisibleMedia(ctx context.Context, folderID int64, byName bool) ([]Media, error) {
   	order := `m.taken_at, m.name COLLATE NOCASE`
   	if byName {
   		order = `m.name COLLATE NOCASE`
   	}
   	return s.queryMedia(ctx,
   		`m.folder_id = ? AND m.missing_since IS NULL AND m.hidden = 0 ORDER BY `+order, folderID)
   }
   ```

✅ `go test ./internal/store ./internal/scan` still passes: `ChildFolders` behaves exactly as before, it just uses the helper now.

### Round 2: `EnsureFresh`

When you copy new photos into a folder and open it in the browser, they should show up straight away, not after the next full scan. Phase 1's `ReconcileFolder` does the work, but running it on every page view would be wasteful. A folder's *mtime* (modification time) changes whenever a file is added, removed or renamed in it, so compare that first.

**Do:** in `internal/scan/scanner.go`, add:

```go
// EnsureFresh reconciles folder p only if its directory changed on disk since
// the last time. That's cheap enough to do before every page view.
// shortcut: mtimes are whole seconds, so a change in the same second as the
// last reconcile waits for the next full scan; store nanoseconds if that bites.
func (s *Scanner) EnsureFresh(ctx context.Context, p string) error {
	folder, err := s.store.FolderByPath(ctx, p)
	if err != nil {
		return err
	}
	info, err := s.root.Stat(rel(p))
	if err == nil && info.ModTime().Unix() == folder.MTime {
		return nil // unchanged since the last reconcile
	}
	return s.ReconcileFolder(ctx, p) // changed, or gone: let reconcile sort it out
}
```

- `err == nil && info.ModTime().Unix() == folder.MTime`: the directory exists and hasn't changed since the reconcile that stored `folder.MTime`. Nothing to do.
- In every other case (changed, or the directory is gone), `ReconcileFolder` sorts it out, and `flight.Group` from Phase 1 makes sure a page view and the background scan don't reconcile the same folder twice at once.
- The `shortcut:` comment is honest about a limit: mtimes are stored in whole seconds.

Then add `internal/scan/fresh_test.go`:

```go
func TestEnsureFreshOnlyWhenChanged(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "a")
	ts.scan(t)
	before := ts.probes.Load()

	// Nothing changed on disk: no reconcile, so no probe.
	if err := ts.EnsureFresh(t.Context(), "/2020"); err != nil {
		t.Fatal(err)
	}
	if got := ts.probes.Load(); got != before {
		t.Fatalf("unchanged folder probed %d files", got-before)
	}

	// A new file changes the directory's mtime. Set it explicitly: mtimes are
	// whole seconds, and the test runs faster than that.
	ts.writeFile(t, "2020/b.jpg", "b")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(ts.dir, "2020"), later, later); err != nil {
		t.Fatal(err)
	}
	if err := ts.EnsureFresh(t.Context(), "/2020"); err != nil {
		t.Fatal(err)
	}
	if _, ok := ts.media(t, "/2020")["b.jpg"]; !ok {
		t.Fatal("b.jpg not found after EnsureFresh")
	}
}
```

with imports `os`, `path/filepath`, `testing` and `time`. It uses `newTestScanner` and its fake probe from Phase 1. `os.Chtimes` sets the directory's mtime by hand, because the test runs faster than one second.

✅ `go test ./internal/scan -run EnsureFresh -v` passes.

### Round 3: the JSON types

**Concepts:**
- **Lowercase type names** (`dirResponse`, `mediaJSON`): only this package uses them, so they don't need to be exported. The *fields* must still start with a capital letter, or `encoding/json` can't see them.
- **`omitempty`** leaves a field out of the JSON when it holds its zero value: `""`, `0`, `nil`. `"prev"` and `"next"` disappear when there's no previous or next folder, and JavaScript then reads them as `undefined`, which counts as "no". Same for `duration` on photos and `preview` on videos.
- **`null` vs `[]`, again** (step 0.6). A list you never filled is `nil`, which becomes `null`, and `[...null]` crashes the page. Start every list as an empty slice.
- **Versioned URLs.** Step 2.5 tells browsers to keep thumbnails *forever*. That's only safe if an edited photo gets a different URL, so the URL carries the file's mtime: `?v=1577872800`. The server ignores `v`; it's only there to change the URL.
- **`fmt.Sprintf`** builds a string from a pattern, like C#'s `string.Format`: `%d` is a whole number.

**Do:** create `internal/api/dir.go` with the types and the function that turns a database row into JSON:

```go
package api

import (
	"fmt"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// dirResponse is what GET /api/dir returns.
type dirResponse struct {
	Path        string       `json:"path"`
	Name        string       `json:"name"`
	Breadcrumbs []Crumb      `json:"breadcrumbs"`
	Prev        string       `json:"prev,omitempty"` // left out when there's no previous folder
	Next        string       `json:"next,omitempty"`
	Tags        []string     `json:"tags"`
	Folders     []folderJSON `json:"folders"`
	Media       []mediaJSON  `json:"media"`
}

type folderJSON struct {
	Type string   `json:"type"` // always "folder"
	Name string   `json:"name"`
	Path string   `json:"path"`
	Tags []string `json:"tags"`
}

type mediaJSON struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"` // "image" or "video"
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	TakenAt  int64   `json:"takenAt"` // wall-clock Unix seconds
	Size     int64   `json:"size"`
	Duration float64 `json:"duration,omitempty"` // left out for images
	Thumb    string  `json:"thumb"`
	Preview  string  `json:"preview,omitempty"` // images only
}

// toMediaJSON turns a database row into what the browser gets. The ?v= in the
// thumbnail URLs changes whenever the file does, so browsers may cache them forever.
func toMediaJSON(m store.Media) mediaJSON {
	j := mediaJSON{
		ID:       m.ID,
		Type:     m.Kind,
		Name:     m.Name,
		Path:     m.Path,
		Width:    m.Width,
		Height:   m.Height,
		TakenAt:  m.TakenAt,
		Size:     m.Size,
		Duration: m.Duration,
		Thumb:    fmt.Sprintf("/api/thumb/%d/thumb?v=%d", m.ID, m.MTime),
	}
	if m.Kind == "image" {
		j.Preview = fmt.Sprintf("/api/thumb/%d/preview?v=%d", m.ID, m.MTime)
	}
	return j
}
```

`Crumb` and `breadcrumbs()` already exist in `breadcrumb.go` from Phase 0. They're reused here.

✅ `go build ./...` works.

### Round 4: the handler

**Concepts:**
- **Clean, then look up.** The path must start with `/`, and `path.Clean` removes `..` and `.`: `/2020/../etc` becomes `/etc`. Then the path is looked up in the database. **The database is the allowlist:** a path with no folder row is a 404, and never touches the disk. That's simpler and safer than checking prefixes.
- **`slices.IndexFunc(list, func(f store.Folder) bool { … })`** finds the position of the first element for which the little function returns `true`, or `-1`. The function written in place is a *function literal*, like a C# lambda `f => f.ID == folder.ID`.
- **`*folder.ParentID`** reads the value a pointer points at. `ParentID` is `nil` only for the root folder, which has no siblings, so the code checks for `nil` first.
- **`EnsureFresh` errors are logged, not returned.** If the refresh fails, the page still shows what the database has. `store.ErrNotFound` is expected (an unknown path) and not worth a log line.

**Do:**
1. Add the handler to `dir.go`, and add `errors`, `log/slog`, `net/http`, `path`, `slices` and `strings` to its imports:
   ```go
   // dir handles GET /api/dir?path=/2020/2020-01-01&sort=taken|name
   func (a *API) dir(w http.ResponseWriter, r *http.Request) error {
   	p := r.URL.Query().Get("path")
   	if p == "" {
   		p = "/"
   	}
   	if !strings.HasPrefix(p, "/") {
   		return badRequest("path must start with /")
   	}
   	p = path.Clean(p) // "/2020/../etc" becomes "/etc": then it's simply not in the database

   	var byName bool
   	switch r.URL.Query().Get("sort") {
   	case "", "taken":
   	case "name":
   		byName = true
   	default:
   		return badRequest("sort must be taken or name")
   	}

   	// Pick up changes on disk first. If that fails, still show what we have.
   	if err := a.scanner.EnsureFresh(r.Context(), p); err != nil && !errors.Is(err, store.ErrNotFound) {
   		slog.Warn("refresh folder", "path", p, "err", err)
   	}

   	folder, err := a.store.FolderByPath(r.Context(), p)
   	if err != nil {
   		return err
   	}
   	if folder.MissingSince != nil {
   		return fmt.Errorf("folder %q is gone: %w", p, store.ErrNotFound)
   	}

   	resp := dirResponse{
   		Path:        p,
   		Name:        folder.Name,
   		Breadcrumbs: breadcrumbs(p),
   		Tags:        []string{},
   		Folders:     []folderJSON{},
   		Media:       []mediaJSON{},
   	}

   	if folder.ParentID != nil {
   		siblings, err := a.store.VisibleChildFolders(r.Context(), *folder.ParentID)
   		if err != nil {
   			return err
   		}
   		i := slices.IndexFunc(siblings, func(f store.Folder) bool { return f.ID == folder.ID })
   		if i > 0 {
   			resp.Prev = siblings[i-1].Path
   		}
   		if i >= 0 && i < len(siblings)-1 {
   			resp.Next = siblings[i+1].Path
   		}
   	}

   	children, err := a.store.VisibleChildFolders(r.Context(), folder.ID)
   	if err != nil {
   		return err
   	}
   	for _, c := range children {
   		resp.Folders = append(resp.Folders, folderJSON{Type: "folder", Name: c.Name, Path: c.Path, Tags: []string{}})
   	}

   	list, err := a.store.VisibleMedia(r.Context(), folder.ID, byName)
   	if err != nil {
   		return err
   	}
   	for _, m := range list {
   		resp.Media = append(resp.Media, toMediaJSON(m))
   	}

   	writeJSON(w, http.StatusOK, resp)
   	return nil
   }
   ```
2. In `api.go`, register it inside `Routes`:
   ```go
   	mux.Handle("GET /api/dir", handler(a.dir))
   ```

✅ With `serve` running on `docs/example`:
```bash
curl -s 'localhost:3000/api/dir?path=/2020/2020-01-01' | jq
curl -s -o /dev/null -w '%{http_code}\n' 'localhost:3000/api/dir?path=/nope'   # 404
curl -s -o /dev/null -w '%{http_code}\n' 'localhost:3000/api/dir?path=2020'    # 400
```
Then copy a photo into `docs/example/2020/2020-01-01/`, and request the folder again: the photo is in the list right away. Delete it again afterwards.

<details><summary>Errors you might hit</summary>

- **`cannot use a.dir (value of type func(w http.ResponseWriter, r *http.Request) error) as http.Handler value in argument to mux.Handle: func(w http.ResponseWriter, r *http.Request) error does not implement http.Handler (missing method ServeHTTP)`**
  You wrote `mux.Handle("GET /api/dir", a.dir)`. Wrap it: `handler(a.dir)`.
- **The page (step 2.6) shows "Failed to load directory", and the JSON has `"media":null`.**
  A list in `dirResponse` was left `nil`. Give it a starting value, `[]mediaJSON{}`.
</details>

### Round 5: test the whole endpoint

A handler test needs a real folder tree, a real database and a real scan. That's a few lines of setup, so it goes into a helper that every API test can use.

**Concepts:**
- **The real probe in a test.** The photos in `docs/example` are real JPEGs, so the scanner's real `media.Probe` reads them without trouble. The helper also makes a short video with `ffmpeg` when it's installed (the Phase 1 trick), for the thumbnail test in step 2.5.
- **`t.Cleanup(func() { … })`** runs when the test ends, like a `defer` that belongs to the test instead of to the helper function.
- **A variadic parameter, `header ...string`,** accepts any number of strings, which arrive as a slice. Like C#'s `params string[]`.

**Do:** add to `api_test.go`:

```go
// newTestMux builds a media dir with three folders and the example photos,
// scans it, and returns a mux with the API on it.
func newTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mediaDir := t.TempDir()
	day := filepath.Join(mediaDir, "2020", "2020-01-01")
	for _, dir := range []string{day, filepath.Join(mediaDir, "2019"), filepath.Join(mediaDir, "2021")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	examples, _ := filepath.Glob("../../docs/example/2020/2020-01-01/*.jpg")
	for _, p := range examples {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(day, filepath.Base(p)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi",
			"-i", "testsrc=duration=3:size=320x240:rate=25", "-c:v", "libx264",
			"-pix_fmt", "yuv420p", filepath.Join(day, "clip.mp4")).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sc, err := scan.New(mediaDir, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })
	if err := sc.FullScan(t.Context()); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(mediaDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	mux := http.NewServeMux()
	New(st, sc, thumbs.New(t.TempDir(), 2), root, mediaDir).Routes(mux)
	return mux
}

// get sends a GET request to mux and returns the recorded response.
func get(mux http.Handler, url string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// getDir fetches /api/dir and decodes the answer.
func getDir(t *testing.T, mux http.Handler, query string) dirResponse {
	t.Helper()
	rec := get(mux, "/api/dir?"+query)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var resp dirResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestDir(t *testing.T) {
	mux := newTestMux(t)

	year := getDir(t, mux, "path=/2020")
	if year.Prev != "/2019" || year.Next != "/2021" {
		t.Errorf("prev/next = %q/%q, want /2019 and /2021", year.Prev, year.Next)
	}
	if len(year.Breadcrumbs) != 2 || len(year.Folders) != 1 || year.Folders[0].Path != "/2020/2020-01-01" {
		t.Errorf("breadcrumbs %v, folders %v", year.Breadcrumbs, year.Folders)
	}

	day := getDir(t, mux, "path=/2020/2020-01-01&sort=name")
	if len(day.Media) < 3 {
		t.Fatalf("got %d media, want at least 3", len(day.Media))
	}
	for _, m := range day.Media {
		if !strings.Contains(m.Thumb, "?v=") || m.Width == 0 {
			t.Errorf("%s: thumb %q, width %d", m.Name, m.Thumb, m.Width)
		}
		if (m.Type == "image") != (m.Preview != "") {
			t.Errorf("%s (%s): preview %q", m.Name, m.Type, m.Preview)
		}
	}

	for url, want := range map[string]int{
		"/api/dir?path=/nope":           http.StatusNotFound,
		"/api/dir?path=2020":            http.StatusBadRequest,
		"/api/dir?path=/2020&sort=size": http.StatusBadRequest,
		"/api/dir?path=/../etc":         http.StatusNotFound,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}
```

Add the new imports: `encoding/json`, `os`, `os/exec`, `path/filepath`, `strings`, and your `scan` package. In `newTestMux`, build the API without the thumbnail cache for now: `New(st, sc, root, mediaDir).Routes(mux)`. Step 2.5 adds it.

✅ `go test ./internal/api -v` passes `TestDir`.

## Step 2.3: `GET /api/file/{id}`

The original photo or video, by its database id. This replaces `/api/media/…` and all of the old `VideoStream.php`.

### Round 1: one media row by id

**Do:** add to `internal/store/media.go`:

```go
// MediaByID finds one visible media row by its id.
func (s *Store) MediaByID(ctx context.Context, id int64) (Media, error) {
	list, err := s.queryMedia(ctx, `m.id = ? AND m.missing_since IS NULL AND m.hidden = 0`, id)
	if err != nil {
		return Media{}, err
	}
	if len(list) == 0 {
		return Media{}, fmt.Errorf("media %d: %w", id, ErrNotFound)
	}
	return list[0], nil
}
```

It reuses `queryMedia`, which returns a list, and turns "an empty list" into `ErrNotFound`, so the error adapter answers 404.

✅ `go build ./...` works.

### Round 2: the handler

**Concepts:**
- **`strconv.ParseInt(text, 10, 64)`** turns text into a number: base 10, fitting in 64 bits. A request for `/api/file/abc` gets an error from it; that's the client's mistake, so it becomes a `badRequest` (400), not a 500.
- **`r.PathValue("id")`** reads the `{id}` part of the route pattern. The name must match the pattern exactly.
- **`http.ServeContent(w, r, name, modtime, file)`** sends a file properly, and does a lot for you:
  - **Range requests.** The browser asks for `bytes=5000000-` when you jump halfway into a video, and gets a `206 Partial Content` with just that part. That's what makes seeking work.
  - **`If-Modified-Since`**, answered with `304 Not Modified` when the browser's copy is still good.
  - **`HEAD` requests**, and the `Content-Type` guessed from `name`'s extension.
- **`mime.AddExtensionType`.** Go only knows a few extensions (`.jpg`, `.png`, `.html` …) by itself, and reads the rest from `/etc/mime.types`. The slim Docker image has no such file, so videos would go out with the wrong type. Register the ones you serve once, at startup.
- **`mime.FormatMediaType("attachment", map[string]string{"filename": name})`** builds a `Content-Disposition` header that makes the browser *save* the file instead of showing it. It handles quotes and non-English letters in names (`été.jpg` becomes `filename*=utf-8''%C3%A9t%C3%A9.jpg`). Never build this header by gluing strings together.
- **`strings.TrimPrefix(m.Path, "/")`:** the database says `/2020/a.jpg`, `os.Root` wants `2020/a.jpg`.

**Do:**
1. Create `internal/api/file.go`:
   ```go
   package api

   import (
   	"mime"
   	"net/http"
   	"strconv"
   	"strings"
   	"time"

   	"github.com/elangelo/fotodirbrowser/internal/store"
   )

   // mediaFromRequest reads {id} from the URL and looks up that media row.
   func (a *API) mediaFromRequest(r *http.Request) (store.Media, error) {
   	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
   	if err != nil {
   		return store.Media{}, badRequest("id must be a number")
   	}
   	return a.store.MediaByID(r.Context(), id)
   }

   // file handles GET /api/file/{id}: the original photo or video.
   // ?download=1 makes the browser save it instead of showing it.
   func (a *API) file(w http.ResponseWriter, r *http.Request) error {
   	m, err := a.mediaFromRequest(r)
   	if err != nil {
   		return err
   	}
   	f, err := a.root.Open(strings.TrimPrefix(m.Path, "/")) // os.Root wants "2020/a.jpg"
   	if err != nil {
   		return err
   	}
   	defer f.Close()

   	if r.URL.Query().Get("download") == "1" {
   		w.Header().Set("Content-Disposition",
   			mime.FormatMediaType("attachment", map[string]string{"filename": m.Name}))
   	}
   	// Range requests (video seeking), If-Modified-Since and HEAD, all handled here.
   	http.ServeContent(w, r, m.Name, time.Unix(m.MTime, 0), f)
   	return nil
   }
   ```
2. In `api.go`, register the route in `Routes`:
   ```go
   	mux.Handle("GET /api/file/{id}", handler(a.file))
   ```
3. Still in `api.go`, register the video types at the start of `New`, and add `"mime"` to the imports:
   ```go
   	// Go only knows a handful of file types by itself; slim Docker images have
   	// no /etc/mime.types to add the rest.
   	mime.AddExtensionType(".mp4", "video/mp4")
   	mime.AddExtensionType(".m4v", "video/x-m4v")
   	mime.AddExtensionType(".mov", "video/quicktime")
   ```

✅ Take an id from the `/api/dir` output, then:
```bash
curl -s -o /dev/null -w '%{http_code} %header{content-range}\n' -H 'Range: bytes=0-99' localhost:3000/api/file/1
# 206 bytes 0-99/1917805
curl -sI 'localhost:3000/api/file/1?download=1' | grep -i content-disposition
curl -s -o /dev/null -w '%{http_code}\n' localhost:3000/api/file/abc     # 400
```

### Round 3: test it

**Do:** add to `api_test.go`:

```go
func TestFile(t *testing.T) {
	mux := newTestMux(t)
	m := getDir(t, mux, "path=/2020/2020-01-01").Media[0]
	url := fmt.Sprintf("/api/file/%d", m.ID)

	rec := get(mux, url, "Range", "bytes=0-99")
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status %d, want 206", rec.Code)
	}
	if want := fmt.Sprintf("bytes 0-99/%d", m.Size); rec.Header().Get("Content-Range") != want {
		t.Errorf("Content-Range = %q, want %q", rec.Header().Get("Content-Range"), want)
	}

	rec = get(mux, url+"?download=1")
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Errorf("Content-Disposition = %q", cd)
	}

	for url, want := range map[string]int{
		"/api/file/abc":    http.StatusBadRequest,
		"/api/file/999999": http.StatusNotFound,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}
```

✅ `go test ./internal/api -v` passes `TestFile`.

<details><summary>Errors you might hit</summary>

- **`TestFile` fails with `status 400, want 206`.**
  The route pattern and `r.PathValue` don't use the same name, for example `{ID}` in `Routes` and `"id"` in the handler. `PathValue` then returns `""`, which isn't a number.
</details>

## Step 2.4: The thumbnail cache (`internal/thumbs`)

Right now the gallery loads every original: 2–5 MB per photo, the full video for every video tile. This step builds the package that makes small pictures once and keeps them on disk:

| Size | For | Made with |
|---|---|---|
| `thumb` | gallery tiles; 600 px tall | `vipsthumbnail` for photos, `ffmpeg` for videos |
| `preview` | the lightbox; at most 2048 px on the long edge | `vipsthumbnail`; photos only (the lightbox plays videos directly) |

### Round 0: try the tools by hand

Learning how a command-line tool behaves is quicker in the shell than through Go. These are the commands the Go code will run:

```bash
vipsthumbnail docs/example/2020/2020-01-01/black-sedan-parked-under-tree-1841120.jpg \
  --size 'x600>' -o /tmp/t.jpg[Q=82]
vipsheader /tmp/t.jpg          # /tmp/t.jpg: 450x600 uchar, 3 bands, srgb, jpegload
ffmpeg -v error -y -ss 2 -i some-video.mp4 -frames:v 1 -vf scale=-2:600 /tmp/v.jpg
```

What each part means:
- **`--size 'x600>'`** means "600 pixels tall, width follows". The `>` means *only ever shrink*. Without it, vipsthumbnail also *enlarges* small pictures: with `--size 2048`, a 1279×719 photo comes out 2048×1151. The quotes stop the shell from reading `>` as "write to a file".
- **`-o /tmp/t.jpg[Q=82]`** is the output file. `[Q=82]` sets the JPEG quality.
- **The output path must be absolute.** I checked this with vips 8.16: a relative `-o` path is taken relative to the *photo's* folder, not to the folder you're in. With `-o data/x.jpg` it tries to write *next to your photos*, and on a read-only media folder fails with `unable to open for write`. vipsthumbnail also turns photos the right way up by itself, using the EXIF orientation.
- **`-ss 2`** takes the frame 2 seconds into the video; the very first frame is often black. **`scale=-2:600`** makes it 600 px tall, with a width rounded to an even number.
- **Clips shorter than 2 seconds make ffmpeg fail** with `exit status 234` (`Nothing was written into output file`). The Go code then tries again with `-ss 0`.

Try them on your own files, and check the results in an image viewer.

### Round 1: names, sizes and keys

**Concepts:**
- **A named string type with constants** (`type Size string` and `const Thumb Size = "thumb"`) is Go's closest thing to a C# `enum`. It's still a string underneath, so `string(size)` turns it back into one, and `thumbs.Size("thumb")` turns a string into a `Size`.
- **The cache key.** A thumbnail belongs to one *version* of one file, so the key is made from the path, the file size and the mtime. Edit the photo, and it gets a new key and a new thumbnail. Nothing depends on database ids, so deleting the whole cache folder is always safe.
- **`sha1.Sum(data)`** returns a fixed-size *array*, `[20]byte`. An array's length is part of its type, unlike a slice's. `sum[:]` makes a slice that looks at the whole array, which is what `hex.EncodeToString` wants. SHA-1 is fine here: this is a file name, not security.
- **`fmt.Appendf(nil, "%s|%d|%d", …)`** is `fmt.Sprintf`, but it gives bytes instead of a string, which is what `sha1.Sum` takes.
- **Sharding:** the file goes to `thumbs/<size>/<first 2 characters of the key>/<key>.jpg`, so no single folder ends up holding 100,000 files.

**Do:** create `internal/thumbs/thumbs.go` with this first part:

```go
// Package thumbs makes thumbnails and previews, and keeps them on disk.
package thumbs

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
)

// Size says which picture to make.
type Size string

const (
	Thumb   Size = "thumb"   // 600 px tall; images and videos
	Preview Size = "preview" // at most 2048 px on the long edge; images only
)

// Source is the file a thumbnail is made from.
type Source struct {
	RelPath string // "/2020/a.jpg": for the cache key and log messages
	AbsPath string // the real path on disk, for the tools
	Kind    string // "image" or "video"
	Size    int64  // file size in bytes
	MTime   int64  // file mtime, Unix seconds
}

// Key identifies one version of one file. A changed file gets a new key.
func Key(src Source) string {
	sum := sha1.Sum(fmt.Appendf(nil, "%s|%d|%d", src.RelPath, src.Size, src.MTime))
	return hex.EncodeToString(sum[:])
}
```

✅ `go build ./...` works.

### Round 2: the real generator

**Concepts:**
- **A function type for "the thing that makes a picture".** `GenerateFunc` is a type for any function with that signature. The real one runs vipsthumbnail or ffmpeg; the tests put in a fake that writes four bytes and counts how often it was called. It's Phase 1's `ProbeFunc` trick again.
- **`exec.CommandContext(ctx, …)`** kills the program when `ctx` is cancelled or times out. `cmd.CombinedOutput()` runs it and returns everything it printed, so a failure message can include *why* it failed.
- **`filepath.Abs(dst)`** turns a relative path into an absolute one, because of vipsthumbnail's relative-path rule from round 0.

**Do:**
1. Add to `thumbs.go` (and `"context"` to its imports):
   ```go
   // GenerateFunc writes a JPEG of src at the given size to dst.
   // The real one runs vipsthumbnail or ffmpeg; tests use a fake.
   type GenerateFunc func(ctx context.Context, src Source, size Size, dst string) error
   ```
2. Create `internal/thumbs/generate.go`:
   ```go
   package thumbs

   import (
   	"context"
   	"fmt"
   	"os/exec"
   	"path/filepath"
   )

   // Generate is the real GenerateFunc: vipsthumbnail for images, ffmpeg for videos.
   func Generate(ctx context.Context, src Source, size Size, dst string) error {
   	if src.Kind == "video" {
   		if size != Thumb {
   			return fmt.Errorf("videos only have a %s", Thumb)
   		}
   		// A frame 2 seconds in (the first frame is often black). For clips
   		// shorter than that ffmpeg fails, so then take the very first frame.
   		if err := videoFrame(ctx, src.AbsPath, "2", dst); err == nil {
   			return nil
   		}
   		return videoFrame(ctx, src.AbsPath, "0", dst)
   	}

   	// vipsthumbnail reads a relative -o path as relative to the *photo's* folder.
   	dst, err := filepath.Abs(dst)
   	if err != nil {
   		return err
   	}
   	box := "x600>" // 600 px tall, width follows; ">" = only ever shrink
   	if size == Preview {
   		box = "2048>" // fits in 2048×2048
   	}
   	return run(exec.CommandContext(ctx, "vipsthumbnail", src.AbsPath, "--size", box, "-o", dst+"[Q=82]"))
   }

   func videoFrame(ctx context.Context, video, at, dst string) error {
   	return run(exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y",
   		"-ss", at, "-i", video, "-frames:v", "1", "-vf", "scale=-2:600", dst))
   }

   // run runs a command and puts whatever it printed into the error.
   func run(cmd *exec.Cmd) error {
   	out, err := cmd.CombinedOutput()
   	if err != nil {
   		return fmt.Errorf("%s: %w: %s", cmd.Path, err, out)
   	}
   	return nil
   }
   ```

✅ `go build ./...` works.

### Round 3: `Cache.Get`

This is where it all comes together. `Get` returns the path of a thumbnail, making it first if needed. It has to be safe when 30 browser tabs ask for the same thumbnail at the same time, and must never let anyone see half a file.

**Concepts:**
- **Atomic writes with a temporary file:**
  1. `os.CreateTemp(dir, ".tmp-*.jpg")` creates an empty file with a unique name; the `*` becomes random digits. Close it right away: the tool will write it.
  2. The tool writes the temporary file.
  3. `os.Rename(tmp, path)` moves it to its real name. On one filesystem, a rename is *atomic*: anyone looking sees either no file, or the complete file, never half of one.
  4. If the tool fails, `os.Remove` deletes the temporary file, so nothing broken is left behind.
- **A semaphore**, as in Phase 1's `probeAll`: a buffered channel with `workers` slots. `c.sem <- struct{}{}` takes a slot and waits while all are taken, and the `defer` gives it back. However many requests come in, at most `workers` thumbnails are made at the same time.
- **`flight.Group`, from Phase 1:** 30 requests for the same thumbnail make it once, and the other 29 wait for that one result. The key is the thumbnail's path.
- **`context.WithoutCancel`, inside `flight.Group`.** If the first tab closes, its context is cancelled. But 29 others are still waiting for the same picture, so the work must go on. Your `flight.Group` already runs `fn` with `context.WithoutCancel(ctx)`, which keeps the context's values but drops its cancellation. Each *waiter* still stops waiting when its own browser goes away.
- **A timeout of its own:** `context.WithTimeout(ctx, 2*time.Minute)`, so a stuck ffmpeg can't hang forever.
- **Named results**, `(path, etag string, err error)`, name what a function returns. Here they mostly serve as documentation.
- **Check twice.** `Get` checks whether the file exists, then waits its turn in `flight.Group`. While it waited, another request may have just made the file, so `fn` checks again before doing the work.

**Do:**
1. Add the `Cache` type and `New` to `thumbs.go`:
   ```go
   // Cache keeps thumbnails in a directory and makes missing ones on request.
   type Cache struct {
   	dir      string
   	generate GenerateFunc
   	sem      chan struct{}        // limits how many are made at the same time
   	inflight flight.Group[string] // one generation per picture at a time
   	queue    chan Source          // files to make a thumbnail for in the background
   }

   // New creates a Cache in dir that makes at most workers pictures at the same time.
   func New(dir string, workers int) *Cache {
   	return &Cache{
   		dir:      dir,
   		generate: Generate,
   		sem:      make(chan struct{}, workers),
   		queue:    make(chan Source, 1000),
   	}
   }
   ```
   The `queue` field is for step 2.5; leave it in now so `New` doesn't change later.
2. Add `Get` and `write`:
   ```go
   // Get returns the path of the picture, making it first if needed, and an ETag for it.
   func (c *Cache) Get(ctx context.Context, src Source, size Size) (path, etag string, err error) {
   	key := Key(src)
   	path = filepath.Join(c.dir, string(size), key[:2], key+".jpg")
   	if _, err := os.Stat(path); err == nil {
   		return path, key, nil // made earlier
   	}

   	err = c.inflight.Do(ctx, path, func(ctx context.Context) error {
   		if _, err := os.Stat(path); err == nil {
   			return nil // another request made it while we waited for our turn
   		}
   		c.sem <- struct{}{}        // take a slot; waits while all are taken
   		defer func() { <-c.sem }() // give it back

   		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
   		defer cancel()
   		return c.write(ctx, src, size, path)
   	})
   	return path, key, err
   }

   // write generates into a temporary file next to path, then renames it into place,
   // so nobody ever sees a half-written picture.
   func (c *Cache) write(ctx context.Context, src Source, size Size, path string) error {
   	dir := filepath.Dir(path)
   	if err := os.MkdirAll(dir, 0o755); err != nil {
   		return err
   	}
   	tmp, err := os.CreateTemp(dir, ".tmp-*.jpg")
   	if err != nil {
   		return err
   	}
   	tmp.Close() // the tool writes the file; we only needed a unique name

   	if err := c.generate(ctx, src, size, tmp.Name()); err != nil {
   		os.Remove(tmp.Name())
   		return fmt.Errorf("thumbnail of %s: %w", src.RelPath, err)
   	}
   	return os.Rename(tmp.Name(), path)
   }
   ```

The imports of `thumbs.go` are now `context`, `crypto/sha1`, `encoding/hex`, `fmt`, `os`, `path/filepath`, `time` and your `flight` package.

✅ `go vet ./internal/thumbs` is clean.

<details><summary>Errors you might hit</summary>

- **`go vet`: `Get passes lock by value: …thumbs.Cache contains …flight.Group[string] contains sync.Mutex`**
  You wrote `func (c Cache) Get(`, without the `*`. A value receiver gets a *copy* of the `Cache`, mutex included, so the lock would protect nothing. Methods on a type that holds a mutex always take a pointer.
- **`syntax error: unexpected <-, expected expression`**
  You wrote `defer <-c.sem`. `defer` needs a function *call*: wrap it, `defer func() { <-c.sem }()`.
- **`thumbnail of /2020/a.jpg: vipsthumbnail: exec: "vipsthumbnail": executable file not found in $PATH`**
  `libvips-tools` isn't installed: `sudo apt install libvips-tools`.
</details>

### Round 4: tests

**Concepts:**
- **A fake generator.** The tests are in `package thumbs` itself, so they can set the unexported `generate` field. The fake writes four bytes and counts its calls with an `atomic.Int32` (Phase 1): it runs in several goroutines at once.
- **`max(a, b)`** is built into Go (since 1.21).
- **Measuring "at most 2 at a time".** The fake for that test keeps a count of how many copies of itself run right now, and the highest count seen, guarded by a `sync.Mutex`.
- **`t.Chdir(dir)`** changes the current directory for one test, and changes it back afterwards. It's used to test the relative-path rule.

**Do:** create `internal/thumbs/thumbs_test.go`:

```go
package thumbs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var src = Source{RelPath: "/2020/a.jpg", AbsPath: "/nowhere/a.jpg", Kind: "image", Size: 100, MTime: 1}

// fakeCache returns a Cache whose generator writes a few bytes and counts its calls.
func fakeCache(t *testing.T, workers int, delay time.Duration) (*Cache, *atomic.Int32) {
	t.Helper()
	c := New(t.TempDir(), workers)
	var calls atomic.Int32
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		calls.Add(1)
		time.Sleep(delay)
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}
	return c, &calls
}

func TestGetTwiceGeneratesOnce(t *testing.T) {
	c, calls := fakeCache(t, 2, 0)

	p1, etag, err := c.Get(t.Context(), src, Thumb)
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := c.Get(t.Context(), src, Thumb)
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 || etag != Key(src) {
		t.Errorf("paths %q and %q, etag %q", p1, p2, etag)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("generator ran %d times, want 1", got)
	}
}

func TestConcurrentGetGeneratesOnce(t *testing.T) {
	c, calls := fakeCache(t, 4, 50*time.Millisecond)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if _, _, err := c.Get(t.Context(), src, Thumb); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Errorf("generator ran %d times, want 1", got)
	}
}

func TestErrorLeavesNothingBehind(t *testing.T) {
	c, _ := fakeCache(t, 1, 0)
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		os.WriteFile(dst, []byte("half"), 0o644) // a tool that fails halfway
		return errors.New("broken file")
	}
	if _, _, err := c.Get(t.Context(), src, Thumb); err == nil {
		t.Fatal("expected an error")
	}
	var files []string
	filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Errorf("left behind: %v", files)
	}

	// The next call tries again.
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}
	if _, _, err := c.Get(t.Context(), src, Thumb); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestWorkersLimit(t *testing.T) {
	c := New(t.TempDir(), 2)
	var mu sync.Mutex
	running, most := 0, 0 // how many run now, and the highest number seen
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()

		time.Sleep(20 * time.Millisecond)

		mu.Lock()
		running--
		mu.Unlock()
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			s := src
			s.MTime = int64(i) // 10 different files
			if _, _, err := c.Get(t.Context(), s, Thumb); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most > 2 {
		t.Errorf("%d ran at the same time, want at most 2", most)
	}
}
```

and `internal/thumbs/generate_test.go`, which runs the real tools and skips itself when they're missing:

```go
package thumbs

import (
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// makeVideo writes a short test clip with ffmpeg, or skips the test.
func makeVideo(t *testing.T, seconds string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	p := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi",
		"-i", "testsrc=duration="+seconds+":size=320x240:rate=25",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", p).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	return p
}

func TestGenerateVideo(t *testing.T) {
	for _, seconds := range []string{"3", "1"} { // 1 s is shorter than the 2 s frame
		t.Run(seconds+"s", func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "out.jpg")
			src := Source{AbsPath: makeVideo(t, seconds), Kind: "video"}
			if err := Generate(t.Context(), src, Thumb, dst); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			cfg, err := jpeg.DecodeConfig(f)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Height != 600 || cfg.Width != 800 {
				t.Errorf("got %dx%d, want 800x600", cfg.Width, cfg.Height)
			}
		})
	}
}

func TestGenerateImage(t *testing.T) {
	if _, err := exec.LookPath("vipsthumbnail"); err != nil {
		t.Skip("vipsthumbnail not installed (sudo apt install libvips-tools)")
	}
	srcPath, err := filepath.Abs("../../docs/example/2020/2020-01-01/black-sedan-parked-under-tree-1841120.jpg")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		size       Size
		maxW, maxH int
	}{
		{Thumb, 0, 600},
		{Preview, 2048, 2048},
	} {
		t.Run(string(tc.size), func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "out.jpg")
			if err := Generate(t.Context(), Source{AbsPath: srcPath, Kind: "image"}, tc.size, dst); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			cfg, err := jpeg.DecodeConfig(f)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Height > tc.maxH || (tc.maxW > 0 && cfg.Width > tc.maxW) {
				t.Errorf("got %dx%d, too big for %s", cfg.Width, cfg.Height, tc.size)
			}
			t.Logf("%s: %dx%d", tc.size, cfg.Width, cfg.Height)
		})
	}

	// A relative destination must land in the current directory, not next to the photo.
	t.Run("relative destination", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := Generate(t.Context(), Source{AbsPath: srcPath, Kind: "image"}, Thumb, "out.jpg"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat("out.jpg"); err != nil {
			t.Fatal(err)
		}
	})
}
```

✅ `go test -race ./internal/thumbs -v`:
- the four `Cache` tests pass;
- `TestGenerateVideo` passes for a 3 s clip and for a 1 s clip (the fallback to the first frame);
- `TestGenerateImage` passes: thumb 450×600, preview 1536×2048, and the relative-destination case. Without `libvips-tools` it says `SKIP`.

## Step 2.5: `GET /api/thumb/{id}/{size}`, and making thumbnails early

### Round 1: one more setting

How many thumbnails to make at the same time is a setting. It's the "number" pattern from the end of step 0.4.

**Do:** in `internal/config/config.go`:
1. Add a field: `ThumbWorkers int // how many thumbnails to make at the same time`.
2. Default it where `cfg` is created: `ThumbWorkers: runtime.NumCPU(),`. That's the number of CPU cores.
3. Read `THUMB_WORKERS` before `return cfg, nil`:
   ```go
   	if workers := getenv("THUMB_WORKERS"); workers != "" {
   		n, err := strconv.Atoi(workers)
   		if err != nil || n < 1 {
   			return Config{}, fmt.Errorf("THUMB_WORKERS must be a number of at least 1, got %q", workers)
   		}
   		cfg.ThumbWorkers = n
   	}
   ```
   Add `"runtime"` and `"strconv"` to the imports.
4. Add the test:
   ```go
   func TestLoadThumbWorkers(t *testing.T) {
   	env := map[string]string{"MEDIA_DIR": t.TempDir(), "THUMB_WORKERS": "3"}

   	cfg, err := Load(func(name string) string { return env[name] })
   	if err != nil {
   		t.Fatalf("unexpected error: %v", err)
   	}
   	if cfg.ThumbWorkers != 3 {
   		t.Errorf("ThumbWorkers = %d, want 3", cfg.ThumbWorkers)
   	}

   	for _, bad := range []string{"many", "0"} {
   		env["THUMB_WORKERS"] = bad
   		if _, err := Load(func(name string) string { return env[name] }); err == nil {
   			t.Errorf("expected an error for THUMB_WORKERS=%s", bad)
   		}
   	}
   }
   ```

✅ `go test ./internal/config -v` passes.

### Round 2: the handler

**Concepts:**
- **Caching for free.** Set two headers *before* calling `ServeContent`:
  - `ETag: "<key>"`: a fingerprint of this exact picture. It's quoted because the HTTP standard says so.
  - `Cache-Control: public, max-age=31536000, immutable`: "keep this for a year, and don't even ask again". That's only safe because the URL changes when the photo does (the `?v=` from step 2.2).

  `ServeContent` reads the `ETag` you set, and when the browser sends `If-None-Match` with the same value, it answers `304 Not Modified` without sending the picture again.
- **`ServeContent` with `""` and `time.Time{}`:** no name (the `Content-Type` is set by hand) and no modification time (the ETag does that job).

**Do:**
1. Give the API the cache. In `api.go`:
   - add the field `thumbs *thumbs.Cache` to `API`;
   - add a parameter: `func New(st *store.Store, sc *scan.Scanner, th *thumbs.Cache, root *os.Root, mediaDir string) *API`, and `thumbs: th` in the `return` line;
   - import your `thumbs` package.
2. Create `internal/api/thumb.go`:
   ```go
   package api

   import (
   	"net/http"
   	"os"
   	"path/filepath"
   	"strings"
   	"time"

   	"github.com/elangelo/fotodirbrowser/internal/thumbs"
   )

   // thumb handles GET /api/thumb/{id}/{size}, where size is thumb or preview.
   func (a *API) thumb(w http.ResponseWriter, r *http.Request) error {
   	m, err := a.mediaFromRequest(r)
   	if err != nil {
   		return err
   	}
   	size := thumbs.Size(r.PathValue("size"))
   	if size != thumbs.Thumb && size != thumbs.Preview {
   		return badRequest("size must be thumb or preview")
   	}
   	if size == thumbs.Preview && m.Kind != "image" {
   		return badRequest("only images have a preview")
   	}

   	src := thumbs.Source{
   		RelPath: m.Path,
   		AbsPath: filepath.Join(a.mediaDir, strings.TrimPrefix(m.Path, "/")),
   		Kind:    m.Kind,
   		Size:    m.Size,
   		MTime:   m.MTime,
   	}
   	path, etag, err := a.thumbs.Get(r.Context(), src, size)
   	if err != nil {
   		return err
   	}
   	f, err := os.Open(path)
   	if err != nil {
   		return err
   	}
   	defer f.Close()

   	w.Header().Set("Content-Type", "image/jpeg")
   	w.Header().Set("ETag", `"`+etag+`"`)
   	// Safe to keep forever: a changed file gets a new ?v= in its URL.
   	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
   	http.ServeContent(w, r, "", time.Time{}, f) // answers If-None-Match with 304 by itself
   	return nil
   }
   ```
3. Register it in `Routes`. That's the last route, so `Routes` is now complete:
   ```go
   // Routes registers every endpoint of the API on mux.
   func (a *API) Routes(mux *http.ServeMux) {
   	mux.Handle("GET /api/dir", handler(a.dir))
   	mux.Handle("GET /api/file/{id}", handler(a.file))
   	mux.Handle("GET /api/thumb/{id}/{size}", handler(a.thumb))
   }
   ```
4. In `serve`, create the cache before `api.New`, and pass it in:
   ```go
   	th := thumbs.New(filepath.Join(cfg.DataDir, "thumbs"), cfg.ThumbWorkers)

   	a := api.New(st, sc, th, root, cfg.MediaDir)
   ```
5. In `api_test.go`, `newTestMux` now passes a cache too: `New(st, sc, thumbs.New(t.TempDir(), 2), root, mediaDir).Routes(mux)`, and the test imports your `thumbs` package.

✅ Pick an image id and a video id from `/api/dir`, then:
```bash
curl -s -o /tmp/t.jpg -w '%{http_code} %{size_download}\n' localhost:3000/api/thumb/1/thumb   # 200, tens of KB
curl -sI localhost:3000/api/thumb/1/thumb | grep -i -e etag -e cache-control
curl -s -o /dev/null -w '%{http_code}\n' localhost:3000/api/thumb/1/huge                       # 400
```
`ls data/thumbs/thumb/` shows the two-character folders.

### Round 3: test it

**Do:** add to `api_test.go`:

```go
func TestThumb(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	mux := newTestMux(t)
	var video mediaJSON
	for _, m := range getDir(t, mux, "path=/2020/2020-01-01").Media {
		if m.Type == "video" {
			video = m
		}
	}

	rec := get(mux, video.Thumb)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("status %d, type %q: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	etag := rec.Header().Get("ETag")
	if got := get(mux, video.Thumb, "If-None-Match", etag).Code; got != http.StatusNotModified {
		t.Errorf("with If-None-Match: status %d, want 304", got)
	}

	for url, want := range map[string]int{
		fmt.Sprintf("/api/thumb/%d/preview", video.ID): http.StatusBadRequest, // videos have no preview
		fmt.Sprintf("/api/thumb/%d/huge", video.ID):    http.StatusBadRequest,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}
```

It uses the video from `newTestMux`, because ffmpeg is on your machine for sure; photo thumbnails need vipsthumbnail. The second request sends the `ETag` back and must get a 304.

✅ `go test -race ./internal/api -v` passes `TestThumb`.

<details><summary>Errors you might hit</summary>

- **`TestThumb` fails with `with If-None-Match: status 200, want 304`.**
  The headers are set *after* `ServeContent`. By then the answer is already on its way, so `ServeContent` never saw your `ETag`. Set every header first.
</details>

### Round 4: make thumbnails before anyone asks

The first time you open a folder of 300 new photos, 300 thumbnails have to be made while you wait. Better: the scanner tells the thumbnail cache about every new or changed file, and the cache makes the thumbnails in the background.

**Concepts:**
- **Interfaces belong to the code that *uses* them.** The scanner needs one thing: "something I can tell about a new file".
  - So the interface is declared *in `scan`*, with only that one method.
  - `*thumbs.Cache` gets a `Warm` method with the same signature, and never mentions `scan`, yet it satisfies `scan.Warmer` automatically: Go interfaces are implicit.
  - This is the opposite of the C# habit of declaring `IThumbnailCache` next to its class. In Go, small interfaces live where they're used. The scanner stays independent of `thumbs`, and its tests can pass a fake `Warmer`.
- **A `nil` interface means "nobody to tell".** `s.Warmer != nil` checks for it, so `fotodirbrowser scan` (which sets no warmer) still works.
- **A buffered channel as a queue.** `make(chan Source, 1000)` holds up to 1000 waiting items.
- **`select` with `default`** never blocks: if the queue is full, the `default` case runs and the file is skipped. Its thumbnail is then made the first time someone looks at it, so nothing is lost and the scanner never waits.
- **One background goroutine** reads the queue and makes the thumbnails *one at a time*, so it never takes much CPU from the requests you're actually waiting for.

**Do:**
1. In `internal/scan/scanner.go`, declare the interface, above `ProbeFunc`:
   ```go
   // Warmer is told about new and changed files, so their thumbnails can be made
   // before anyone asks. *thumbs.Cache has this method; scan doesn't import thumbs.
   type Warmer interface {
   	Warm(relPath, absPath, kind string, size, mtime int64)
   }
   ```
   and add a field to `Scanner`, below `Status`:
   ```go
   	Warmer    Warmer // optional: told about new and changed files
   ```
2. At the end of `reconcile`, tell the warmer about every file that was probed (new or changed), *after* the transaction is saved. The last part of `reconcile` becomes:
   ```go
   	// All slow work is done. Now write everything in one short transaction.
   	err = s.store.WithTx(ctx, func(tx *store.Tx) error {
   		// … unchanged …

   		// Last: only now does this folder count as up to date.
   		return tx.SetFolderMTime(ctx, folder.ID, dirInfo.ModTime().Unix())
   	})
   	if err != nil {
   		return err
   	}

   	// Saved. Now ask for thumbnails of what's new or changed.
   	if s.Warmer != nil {
   		for _, j := range jobs {
   			if j.needProbe {
   				s.Warmer.Warm(j.path, filepath.Join(s.mediaDir, rel(j.path)), media.Kind(j.name), j.size, j.mtime)
   			}
   		}
   	}
   	return nil
   }
   ```
   The `return s.store.WithTx(…)` at the top became `err = s.store.WithTx(…)`, so the code after it can run.
3. In `thumbs.go`, add `Warm` and `RunWarmer` (and `"log/slog"` to the imports):
   ```go
   // Warm asks for a thumbnail to be made in the background. It never blocks:
   // when the queue is full the file is skipped, and its thumbnail is made
   // when someone first looks at it.
   func (c *Cache) Warm(relPath, absPath, kind string, size, mtime int64) {
   	src := Source{RelPath: relPath, AbsPath: absPath, Kind: kind, Size: size, MTime: mtime}
   	select {
   	case c.queue <- src:
   	default: // queue full: skip
   	}
   }

   // RunWarmer makes the queued thumbnails, one at a time, until ctx is cancelled.
   func (c *Cache) RunWarmer(ctx context.Context) {
   	for {
   		select {
   		case <-ctx.Done():
   			return
   		case src := <-c.queue:
   			if _, _, err := c.Get(ctx, src, Thumb); err != nil && ctx.Err() == nil {
   				slog.Warn("warm thumbnail", "path", src.RelPath, "err", err)
   			}
   		}
   	}
   }
   ```
4. In `serve`, right after `th := thumbs.New(…)`:
   ```go
   	sc.Warmer = th // new and changed files get a thumbnail in the background
   	go th.RunWarmer(ctx)
   ```
   `RunWarmer` stops when `ctx` is cancelled (Ctrl-C). Unlike the scan, it doesn't use the database, so `serve` doesn't have to wait for it before the store closes.
5. Add the test to `internal/scan/fresh_test.go`:
   ```go
   // fakeWarmer remembers which files it was told about.
   type fakeWarmer struct{ paths []string }

   func (f *fakeWarmer) Warm(relPath, absPath, kind string, size, mtime int64) {
   	f.paths = append(f.paths, relPath)
   }

   func TestWarmerHearsAboutNewFiles(t *testing.T) {
   	ts := newTestScanner(t)
   	w := &fakeWarmer{}
   	ts.Warmer = w
   	ts.writeFile(t, "2020/a.jpg", "a")
   	ts.writeFile(t, "2020/b.mp4", "b")

   	ts.scan(t)
   	if len(w.paths) != 2 {
   		t.Fatalf("warmed %v, want 2 files", w.paths)
   	}

   	ts.scan(t) // nothing changed: nothing to warm
   	if len(w.paths) != 2 {
   		t.Fatalf("second scan warmed %v", w.paths[2:])
   	}
   }
   ```

✅ `go test -race ./...` passes. Then delete `data/`, start `serve`, and watch the cache fill up while the startup scan runs:
```bash
find data/thumbs -name '*.jpg' | wc -l      # run it a few times
```
With `docs/example` (191 files), it reaches 191 in about 15 seconds.

## Step 2.6: The frontend on the new contract

This step is JavaScript, not Go, but Phase 2 isn't done without it. The page still calls `/api/directory` and `/api/breadcrumb`, and reads field names those endpoints sent (`relativePath`, `stats.size`). Five files change. Restart nothing: run `serve` with `DEV=1`, so the browser loads `web/` straight from disk, and just reload the page after each round.

| Old field | New field |
|---|---|
| `relativePath` | `path` |
| `stats.size` | `size` |
| `stats.creationTime` (milliseconds) | `takenAt` (seconds, wall-clock time) |
| `navigation.previous` / `.next` | `prev` / `next` |
| — | `id`, `thumb`, `preview` |

### Round 1: `api.js`

Most of the old `api.js` called endpoints that never existed (`/api/search`, `/api/upload`, …). Later phases add back what they need.

**Do:** replace the whole file:

```js
// API module: talks to the Go server.
export class API {
    /**
     * Get one folder: breadcrumbs, previous/next folder, subfolders and media.
     * @param {string} path - Folder path, e.g. "/2020"
     * @param {string} sort - "taken" (capture time) or "name"
     * @returns {Promise<Object>} The /api/dir answer
     */
    async getDir(path = '/', sort = 'taken') {
        const url = `/api/dir?path=${encodeURIComponent(path)}&sort=${sort}`;
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return response.json();
    }
}
```

✅ Nothing yet: `main.js` still calls the old functions. That's the next round.

### Round 2: `main.js`

**Do:**
1. In `loadDirectory`, replace the two parallel requests and the lines that use them with one request:
   ```js
            // One request: folder, breadcrumbs, previous/next, subfolders and media
            const data = await this.api.getDir(path);

            this.currentMedia = data.media;
            this.currentDirectories = data.folders;

            this.breadcrumbManager.update(data.breadcrumbs, { previous: data.prev, next: data.next });
   ```
   `breadcrumbManager.update` still wants `{previous, next}`, so the object is built in place.

   Make sure the old lines are gone: the `Promise.all([…])` with `getDirectory` and `getBreadcrumb`, *and* this block below it, which used their results:
   ```js
            // Update current data
            this.currentMedia = directoryData.media || [];
            this.currentDirectories = directoryData.folders || [];

            // Update UI components
            this.breadcrumbManager.update(breadcrumbData.breadcrumbs, breadcrumbData.navigation);
   ```
   If any of it is left, the page shows "Error: Failed to load directory: /", and the browser console (F12) shows `ReferenceError: directoryData is not defined`.
2. Also in `loadDirectory`, where the URL is updated, add one line after `url.searchParams.set('path', path);`. Opening another folder must forget the photo of the last one:
   ```js
                url.searchParams.delete('media');
   ```
3. In the click handler (`onItemClick`), folders now have `path`, and there's a bug to fix: `index` counts *all* tiles, folders included, but the lightbox only gets the media. In a folder with subfolders *and* photos, clicking a photo opened the wrong one.
   ```js
            if (item.type === 'folder') {
                this.loadDirectory(item.path);
            } else {
                // index counts the folders shown before the media; the lightbox only gets media
                this.modalManager.open(this.currentMedia, index - this.currentDirectories.length);
            }
   ```
4. **Deep links.** In `init`, replace `await this.loadDirectory(this.currentPath);` with:
   ```js
            // Load the folder in the URL (?path=…), and open the photo in ?media=… if any
            const params = new URLSearchParams(window.location.search);
            await this.loadDirectory(params.get('path') || '/', false);
            const index = this.currentMedia.findIndex(m => m.name === params.get('media'));
            if (index >= 0) {
                this.modalManager.open(this.currentMedia, index);
            }
   ```
   and at the bottom of the file, the `DOMContentLoaded` handler shrinks to:
   ```js
   document.addEventListener('DOMContentLoaded', () => {
    // Create and start the app; init() reads ?path= and ?media= itself
    window.photoBrowserApp = new PhotoBrowserApp();
   });
   ```
   This also fixes a race in the old code. The page loaded `/` (in `init`) *and* `?path=` (in the `DOMContentLoaded` handler) at the same time, and whichever answer came back last won.
5. **Download** becomes a plain link: the browser streams the file straight to disk, even a 2 GB video, instead of loading it into JavaScript memory first. In `downloadFile`, replace everything from `const response = await fetch(…)` up to and including `window.URL.revokeObjectURL(url);` with:
   ```js
            // A plain link: the browser streams the file to disk, even a 2 GB video.
            const a = document.createElement('a');
            a.href = `/api/file/${item.id}?download=1`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
   ```
6. **Delete** points at the id; the server side follows in Phase 3. In `deleteFile`:
   ```js
            // The server side of this arrives in Phase 3.
            const response = await fetch(`/api/media/${item.id}`, {
   ```
   and further down:
   ```js
            const index = this.currentMedia.findIndex(media => media.id === item.id);
   ```

✅ Reload: folders and breadcrumbs work, and the ◀ ▶ buttons too. The tiles are still broken; that's the next round.

### Round 3: `gallery.js`

Every tile now shows its thumbnail: photos and videos alike. Videos keep the play-button overlay. The `width` and `height` attributes let the browser reserve the right space before the picture arrives, so nothing jumps around while the page loads.

**Do:**
1. Remove the line `import { API } from './api.js';` and the line `this.api = new API();` in the constructor. The gallery no longer builds URLs itself.
2. In `createItemElement`: `element.dataset.path = item.path;`.
3. In `createMediaHTML`, delete the `const mediaURL = …` line, and replace the `const mediaElement = isVideo ? … : …;` statement with:
   ```js
        // Photos and videos both show their thumbnail; the overlay marks videos.
        const mediaElement = `<img src="${media.thumb}" alt="${this.escapeHtml(media.name)}"
            width="${media.width}" height="${media.height}" loading="lazy" />`;
   ```
4. In `calculateSizeClass`: `item.name + item.path`.

✅ Reload, and open the Network tab (F12, then filter on "Img"): the gallery loads `/api/thumb/…/thumb?v=…` files of tens of KB each.

### Round 4: `modal.js`

**Do:**
1. Remove the `API` import and `this.api = new API();`, as in the gallery.
2. In `showMedia`, replace `const mediaURL = this.api.getMediaURL(media.relativePath);` with:
   ```js
        // Videos play the original; photos show the preview (at most 2048 px)
        const mediaURL = media.type === 'video' ? `/api/file/${media.id}` : media.preview;

        // Keep the URL pointing at this photo, so it can be bookmarked or shared
        const url = new URL(window.location);
        url.searchParams.set('media', media.name);
        history.replaceState(history.state, '', url);
   ```
   `history.replaceState` changes the address bar without adding a "back" step for every photo.
3. In `close`, after the two `innerHTML = ''` lines:
   ```js
        // The URL no longer points at a photo
        const url = new URL(window.location);
        url.searchParams.delete('media');
        history.replaceState(history.state, '', url);
   ```
4. In `renderThumbnails`, delete the `const thumbnailURL = …` line. Both branches now show `<img src="${media.thumb}" alt="${media.name}" loading="lazy" />`; for videos that `<img>` replaces the `<video>…</video>` block, and the `video-indicator` div stays.
5. In `showMediaInfo`:
   ```js
        const fileSize = this.formatFileSize(media.size || 0);
        // takenAt is wall-clock time in seconds: show it as UTC so the browser doesn't shift it
        const creationDate = media.takenAt
            ? new Date(media.takenAt * 1000).toLocaleDateString(undefined, { timeZone: 'UTC' })
            : 'Unknown';
   ```
   and `media.path` instead of `media.relativePath` in the "Path" line.

   Why `timeZone: 'UTC'`? `takenAt` is the clock time the camera showed (plan §3.1), stored as if it were UTC. Without this option, a browser in Brussels would add an hour, and a photo taken at 23:30 would show up as taken the next day.

✅ Click a photo: the lightbox shows the preview, and the address bar gets `&media=…`. Copy that URL into a new tab: it opens on the same photo. Play a video and jump to the middle: the Network tab shows a request answered with `206`.

### Round 5: `sidebar.js`

The side panel (right-click on a tile) shows the same information.

**Do:**
1. Remove the `API` import and `this.api = new API();`.
2. In `renderFilePreview`, replace the `thumbnailURL` line and the whole `if (item.type === 'video') { … } else { … }` with:
   ```js
        preview.innerHTML = `
            <img class="file-preview" src="${item.thumb}" alt="${item.name}" loading="lazy" />
        `;
   ```
3. In `renderFileSize`: `if (!item.size) return '';` and `this.formatFileSize(item.size)`.
4. In `renderCreationDate`:
   ```js
        if (!item.takenAt) return '';

        // takenAt is wall-clock time in seconds: show it as UTC so the browser doesn't shift it
        const date = new Date(item.takenAt * 1000);
        const formatted = date.toLocaleDateString(undefined, { timeZone: 'UTC' }) + ' ' +
            date.toLocaleTimeString(undefined, { timeZone: 'UTC' });
   ```
   and change its label from `Created:` to `Taken:`.
5. `renderFilePath` and `renderLocationInfo`: `item.path` instead of `item.relativePath`.
6. `renderAccessInfo` showed a modification time that no longer exists. Show the dimensions instead:
   ```js
        return `
            <div class="info-item">
                <span class="info-label">Dimensions:</span>
                <span class="info-value">${item.width} × ${item.height}</span>
            </div>
        `;
   ```
7. In `updateItem`: compare `this.currentItem.id === updatedItem.id`.

✅ `grep -rn 'relativePath\|stats\.\|getMediaURL' web/js` finds nothing. Right-click a photo: the side panel shows its thumbnail, size, date and dimensions. The download button saves the original.

## Step 2.7: Clean up, and the done-check

### Round 1: delete the Phase 0 throwaway code

Nothing calls the old endpoints any more.

**Do:**
1. `git rm internal/api/directory.go internal/api/types.go`
2. In `internal/api/breadcrumb.go`, keep only `Crumb` and `breadcrumbs()`. Delete `ServeBreadcrumb`, and the `Navigation` and `BreadcrumbResponse` types. The file becomes:
   ```go
   package api

   import "strings"

   // Crumb is one step in the breadcrumb trail.
   type Crumb struct {
   	Name string `json:"name"`
   	Path string `json:"path"`
   }

   // breadcrumbs turns "/2020/2020-01-01" into Home, 2020, 2020-01-01.
   func breadcrumbs(p string) []Crumb {
   	crumbs := []Crumb{{Name: "Home", Path: "/"}}
   	current := ""
   	for _, part := range strings.Split(p, "/") {
   		if part == "" {
   			continue
   		}
   		current = current + "/" + part
   		crumbs = append(crumbs, Crumb{Name: part, Path: current})
   	}
   	return crumbs
   }
   ```
   `breadcrumb_test.go` stays as it is: `/api/dir` still uses `breadcrumbs()`.
3. In `setupRouter`, delete the lines for `/api/directory`, `/api/breadcrumb` and `/api/media/{path...}`. The `mediaDir` parameter is now unused, so remove it too. It ends up as:
   ```go
   func setupRouter(static fs.FS, sc *scan.Scanner, a *api.API) http.Handler {
   	mux := http.NewServeMux()
   	a.Routes(mux)

   	mux.HandleFunc("GET /health", healthCheckHandler)

   	mux.HandleFunc("GET /api/status", api.StatusHandler(sc))
   	mux.HandleFunc("GET /api/events", api.EventsHandler(sc))

   	mux.Handle("GET /", http.FileServerFS(static))
   	return logRequests(recoverPanics(mux))
   }
   ```
   and the call in `serve` becomes `setupRouter(static, sc, a)`.
4. `go mod tidy`. `go.mod` keeps `goexif`: `internal/media` still uses it.

✅ All of these are clean:
```bash
go vet ./...
go test -race ./...
curl -s -o /dev/null -w '%{http_code}\n' 'localhost:3000/api/directory?path=/'   # 404 now
```

Optionally, run a stricter linter. `go run pkg@version` runs a tool without adding it to `go.mod`:
```bash
go run honnef.co/go/tools/cmd/staticcheck@latest ./...
```

### Round 2: the done-check

On your real library, with `serve` running and the browser's Network tab open (F12):
- **Only what's needed loads.** Open a folder with a few hundred photos: one `/api/dir` request, then thumbnails of tens of KB each. The total is a few MB, not GB.
- **Nothing jumps.** The tiles keep their place while the thumbnails arrive.
- **Video seeking works.** Play a video, jump to the middle: a request answered with `206`.
- **Thumbnails are cached.** Reload the page: the thumbnails don't go to the server at all (the Network tab says "(memory cache)" or "(disk cache)"). Force a reload with Ctrl-Shift-R: now they come back as `304`.
- **Links work.** Open a photo, copy the URL, paste it in a new tab: same folder, same photo.

Finally, rebuild the Docker image from step 0.8. It already contains `vipsthumbnail` and `ffmpeg`, so the thumbnails work there too:
```bash
docker build -t fotodirbrowser .
docker run --rm -p 3000:3000 -e MEDIA_DIR=/media -e DATA_DIR=/tmp/data \
  -v "$PWD/docs/example:/media:ro" fotodirbrowser
```
`DATA_DIR=/tmp/data` gives the database and the thumbnails a writable place inside the container. On the NAS, mount a real folder there instead, so they survive a restart.

## Wrap-up

Can you answer these without looking back?
1. Why is the database the allowlist for `?path=`, and where does `os.Root` still matter?
2. What would go wrong with `immutable` caching if thumbnail URLs had no `?v=`?
3. Thirty tabs ask for the same new thumbnail, and 29 of them close. What happens, step by step?
4. Why does `errors.As` need `&he`, a pointer to a variable, while `errors.Is` takes `store.ErrNotFound` as it is?
5. Why is `Warmer` declared in `scan` and not in `thumbs`?
6. Why must the `-o` path for `vipsthumbnail` be absolute?
7. Why does the frontend format `takenAt` with `timeZone: 'UTC'`?
8. What does `ServeContent` do for you that `VideoStream.php` did by hand?

**Where next:** Phase 3 (hide/delete) in [plan.md](plan.md) is small. It's a good first phase to do without a tutorial, using the same patterns: a store method, a handler that returns an error, a route in `Routes`, and a test with `newTestMux`.
