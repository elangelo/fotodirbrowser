# Phase 0 tutorial: clean the ground

A companion to [plan.md](plan.md), Phase 0. You write the code. For each step this tutorial covers:
- what to build;
- which Go ideas it teaches, with C# comparisons where they help;
- how to check your work.

Hints and sketches are folded away. Open them only when you're stuck.

**By the end:**
- `go run ./cmd/fotodirbrowser` serves the existing frontend from one binary, with no Node.js, webpack or chi.
- The UI can browse folders again. That's temporary: Phase 2 replaces the API.
- `docker build .` works, so CI is green again.

**Go ideas you'll meet:** modules and packages, exported names, `internal/`, interfaces satisfied implicitly, function types with methods, closures as middleware, struct embedding, `defer`/`recover`, errors as values, table-driven tests, `embed` and `io/fs`, struct tags and JSON, `context` and graceful shutdown, static binaries.

## Before you start

**Toolchain:**
- **PATH:** `/usr/local/go/bin` isn't on the PATH of non-interactive shells. Add `export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin` to `~/.profile`, then log out and back in. `$HOME/go/bin` is where `go install` puts tools.
- **VS Code:** install the official Go extension. It installs `gopls` (the language server) and `dlv` (the debugger). Turn on format-on-save: all Go code is `gofmt`-formatted, so there's never a style discussion.
- **Commands you'll use all the time:**

  | Command | What it does |
  |---|---|
  | `go build ./...` | Compile everything; `./...` means "this directory and below" |
  | `go vet ./...` | Catch suspicious code the compiler allows |
  | `go test ./...` | Run all tests |
  | `go doc net/http.ServeMux` | Documentation, offline |
  | `go mod tidy` | Add missing and remove unused dependencies in `go.mod` |

**Reading material.** Skim it as needed; don't study it all upfront.
- [A Tour of Go](https://go.dev/tour/): the "Basics" and "Methods and interfaces" sections, an hour or two.
- [Effective Go](https://go.dev/doc/effective_go): read sections as topics come up.
- [pkg.go.dev/std](https://pkg.go.dev/std): docs for every standard library package, with examples.

**C# → Go in one table:**

| C# | Go | Note |
|---|---|---|
| `.csproj` + NuGet | `go.mod` | |
| `packages.lock.json` | `go.sum` | checksums; commit it |
| namespace | package (one per directory) | |
| `public` / `internal` | Capitalized / lowercase name; `internal/` directories | `internal/` = only this module may import it |
| class | struct + methods | no inheritance; compose with embedding |
| `class Foo : IFoo` | interfaces are satisfied implicitly | having the methods is enough |
| exceptions | `error` return values | `panic` exists, but means "bug, crash" |
| `using` / `finally` | `defer` | |
| `CancellationToken` | `context.Context` | also carries deadlines |
| `Task.Run` / `Task.WhenAll` | `go f()` / `sync.WaitGroup` | |
| `Channel<T>` | `chan T` | built into the language |
| `[JsonPropertyName("x")]` | struct tag `` `json:"x"` `` | |
| `default(T)` | zero value | every type has one |
| `ILogger` | `log/slog` | |
| minimal APIs `app.MapGet` | `mux.HandleFunc("GET /x", h)` | |

## Step 0.1: Commit what's in flight and remove the binary

**Do:**
1. Commit your uncommitted width/height/orientation work, so the moves below start from a clean tree.
2. Run `git rm --cached go-backend/main`. In `.gitignore`, add the binary you'll build (`/fotodirbrowser`) and the data directory (`/data/`).

**Why:** compiled binaries don't belong in git. They're large, platform-specific and always out of date.

✅ `git ls-files go-backend/main` prints nothing.

## Step 0.2: One module at the repository root

**Concepts:**
- **Module:** the unit of versioning, defined by `go.mod`. Its *module path* is the prefix of every import path inside it. Use the repository URL: `module github.com/elangelo/fotodirbrowser`. A package in `internal/api` is then imported as `github.com/elangelo/fotodirbrowser/internal/api`.
- **Package:** one directory is one package. The package name is normally the last element of the path. `package main` with a `func main()` builds an executable.
- **`internal/`:** packages below an `internal/` directory can only be imported by code rooted at the parent of `internal/`. The compiler enforces this; it's how Go says "not public API".
- **`cmd/<name>/`:** the convention for executables. `go build ./cmd/fotodirbrowser` produces a binary called `fotodirbrowser`.
- **The `go` line in `go.mod`:** the minimum language version the code needs. It also switches on newer semantics, such as each loop iteration getting its own loop variable (since 1.22).

**Do:**
1. Move with `git mv`, so history follows the files:
   - `go-backend/go.mod` and `go-backend/go.sum` → repo root
   - `go-backend/internal/api` → `internal/api`
   - `go-backend/cmd/server` → `cmd/fotodirbrowser`
   - `frontend/public` → `web`
2. Check what's left in `go-backend/`: only empty directories and the untracked binary. Then delete it.
3. In `go.mod`, set the module path to `github.com/elangelo/fotodirbrowser` and the `go` line to `1.27`.
4. Fix the import in `main.go`: `fotodirbrowser/internal/api` becomes the new path.

✅ `go build ./... && go vet ./...` prints nothing. `go list ./...` lists two packages: `cmd/fotodirbrowser` and `internal/api`.

<details><summary>Hint: the frontend path in main.go</summary>

`main.go` serves `../frontend/dist`, which no longer exists. You'll replace that in step 0.5, so for now it only has to compile.
</details>

>> DONE 2026-12-22

## Step 0.3: Replace chi with the standard library

**Concepts:**
- **`http.Handler`** is a one-method interface: `ServeHTTP(http.ResponseWriter, *http.Request)`. Anything with that method is a handler; there's no `implements` keyword. Your `DirectoryHandler` already is one.
- **`http.HandlerFunc`** is a *function type that has a method*:
  ```go
  type HandlerFunc func(ResponseWriter, *Request)
  func (f HandlerFunc) ServeHTTP(w ResponseWriter, r *Request) { f(w, r) }
  ```
  Converting a plain function to `HandlerFunc` makes it a `Handler`. Coming from C# that's unusual; in Go it's the standard way to write an adapter.
- **`http.ServeMux` patterns** (Go 1.22+):
  - `"GET /health"` matches one method and path. A `GET` pattern also answers `HEAD`.
  - `"GET /api/thumb/{id}/{size}"` captures segments; read them with `r.PathValue("id")`.
  - `"GET /api/media/{path...}"` captures the rest of the path.
  - `"GET /"` matches any GET request that no more specific pattern matched: the catch-all for the frontend.

  The most specific pattern wins, so registration order doesn't matter. A request whose path only matches patterns for *other* methods gets an automatic `405 Method Not Allowed`.
- **Give every route a method.**
  - A pattern without a method, like a plain `"/"`, accepts every method. `POST /health` would then fall through to the frontend's file server and get a 404 instead of a 405.
  - Mixing `"GET /"` with a method-less route like `"/api/directory"` panics at startup: neither pattern is more specific than the other.
- **Middleware** is a function `func(http.Handler) http.Handler` that returns a handler wrapping the next one. It's a *closure*: the returned function captures `next`. Same idea as ASP.NET middleware, without the framework.
- **Struct embedding:** a struct that embeds `http.ResponseWriter` gets all its methods ("promoted"), and you override only the one you need. It's composition that looks like inheritance. Also give it an `Unwrap() http.ResponseWriter` method, so `http.ResponseController` can still reach the real writer; Phase 1 needs that for streaming.
- **`defer` + `recover()`:** a deferred function runs when the surrounding function returns, including during a panic, and `recover()` inside it stops the panic. Use it in one place at the edge (a middleware), never for normal control flow.
- **`log/slog`:** structured logging, `slog.Info("request", "method", r.Method, "status", 200)`.

Here's the shape of a middleware: a generic example, not one you need:

```go
func withHeader(name, value string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(name, value) // runs before the wrapped handler
		next.ServeHTTP(w, r)
	})
}
```

**Do it in three small rounds, and run the server after each one.**

**Round 1: swap the router, no middleware yet.** Translate `setupRouter` line by line:

| chi | standard library |
|---|---|
| `r := chi.NewRouter()` | `mux := http.NewServeMux()` |
| `r.Get("/health", healthCheckHandler)` | `mux.HandleFunc("GET /health", healthCheckHandler)` |
| `r.Handle("/api/directory", dirHandler)` | `mux.Handle("GET /api/directory", dirHandler)` |
| `r.Handle("/api/media/*", http.StripPrefix(…))` | `mux.Handle("GET /api/media/{path...}", http.StripPrefix(…))` |
| `r.Handle("/*", frontendServer)` | `mux.Handle("GET /", frontendServer)` (step 0.5 replaces the file server) |
| `r.Use(middleware.Logger)`, `r.Use(middleware.Recoverer)` | gone for now; rounds 2 and 3 wrap the mux instead, because `ServeMux` has no `Use` |
| `r.Use(cors.Handler(…))` | gone: the frontend is served from the same origin |
| `func setupRouter(…) *chi.Mux` … `return r` | `func setupRouter(…) http.Handler` … `return mux` |

- `HandleFunc` takes a plain function. `Handle` takes a value that has a `ServeHTTP` method, like your `DirectoryHandler` or what `http.StripPrefix` returns.
- The return type becomes `http.Handler` because after round 2 you return the mux *wrapped* in middleware, and that's no longer a `*http.ServeMux`.
- Run `go mod tidy`: chi and cors disappear from `go.mod`.
> DONE 2026-12-22

**Round 2: a logger that doesn't know the status yet.**
- Create `cmd/fotodirbrowser/middleware.go` in `package main`.
- Write `logRequests`, logging method, path and duration. Its signature is `func logRequests(next http.Handler) http.Handler`: only `next`, because a logger needs no settings. Don't copy `withHeader`'s `name, value string` parameters; that example needed them to know which header to set.
- If a middleware does need settings, write a function that takes the settings and *returns* a `func(http.Handler) http.Handler`. Chi's `RequestLogger` does exactly that.
- Return `logRequests(mux)` from `setupRouter`.

Why `package main` and not `internal/api`? Names starting with a lowercase letter are invisible outside their own package. If you'd rather put it in `internal/api`, call it `LogRequests` and use `api.LogRequests(mux)`.
> DONE 2026-12-22

**Round 3: status codes and panics.**
- **Status:** `ResponseWriter` doesn't let you read the status back. Pass the handler a wrapper struct instead: it embeds the real writer and records the `WriteHeader` call.
- **Panics:** write a second middleware yourself, `recoverPanics`. It replaces chi's `middleware.Recoverer` that you deleted in round 1, and has the same shape as `logRequests`: a `defer` with `recover()` around `next.ServeHTTP` turns a panic into a 500 and logs it. It's optional: `net/http` already survives a panicking handler (it logs the stack trace and drops the connection); this only turns that into a clean 500.
- **Wiring:** wrap both, `return logRequests(recoverPanics(mux))`.

<details><summary>Errors you might hit</summary>

- **`cannot use healthCheckHandler (value of type func(w http.ResponseWriter, r *http.Request)) as http.Handler value in argument to mux.Handle: … (missing method ServeHTTP)`**
  You passed a plain function to `Handle`. Use `HandleFunc`, or convert it with `http.HandlerFunc(healthCheckHandler)`.
- **`panic: pattern "/api/directory" (registered at …) conflicts with pattern "GET /" (registered at …)`**
  One route has a method and another doesn't. Give every route a method.
- **Images return 404, everything else works.**
  You kept chi's `/api/media/*`. In the standard library, `*` is just a literal character. Use `{path...}`, or a trailing slash, `"GET /api/media/"`, which also matches everything below it.
- **`undefined: api.logRequests`, although the function is right there.**
  It's lowercase, so it isn't visible from `package main`. Capitalize it, or move it into `package main`.
- **`POST /health` returns 404 instead of 405.**
  The frontend is registered as `"/"` rather than `"GET /"`, so it accepts the POST.
</details>

✅ From the repo root:
```bash
MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser &
curl -i localhost:3000/health                      # 200
curl -i -X POST localhost:3000/health              # 405, with "Allow: GET, HEAD"
curl -s 'localhost:3000/api/directory?path=/2020'  # JSON
kill %1
```
Each request logs one line that includes its status.

<details><summary>Hint: capturing the status</summary>

`WriteHeader` isn't always called. A handler that only calls `Write` gets an implicit 200. Start your recorder at `status: http.StatusOK`.
</details>

<details><summary>Spoiler: one way to write both middlewares</summary>

```go
type statusRecorder struct {
	http.ResponseWriter // embedded: Header and Write are promoted
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer (for Flush).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("request", "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "took", time.Since(start))
	})
}

func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "err", v, "path", r.URL.Path)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
```
Wire them as `handler := logRequests(recoverPanics(mux))`. The outermost wrapper runs first.
</details>

> DONE 2026-12-22

## Step 0.4: Configuration and a small `main`

Right now `main.go` reads `PORT` and `MEDIA_DIR` itself, and calls `log.Fatal` when something is wrong. In this step you move the settings into their own package, learn how Go handles errors, and write your first test. There are four rounds; the program builds after every one.

### Round 1: errors, the Go way

Go has no exceptions. A function that can fail returns one extra value, of type `error`:

```go
abs, err := filepath.Abs(mediaDir) // two return values
if err != nil {                    // nil means "no error"
	return fmt.Errorf("MEDIA_DIR %q: %w", mediaDir, err)
}
// from here on, abs is valid
```

- **`:=` vs `=`:** `:=` declares new variables and assigns them in one go. `=` assigns to variables that already exist.
- **`nil`** is Go's `null`. An `err` that is `nil` means the call worked.
- **`fmt.Errorf`** builds an error message.
  - `%q` prints a string in quotes.
  - `%w` puts the original error *inside* the new one ("wrapping" it).

  The final message reads like a trail: `MEDIA_DIR "/nope": stat /nope: no such file or directory`.
- **`if err != nil { return … }`** after every call that can fail is the most common code in Go. It's repetitive on purpose: you can always see where things can go wrong.

**Do:** split `main` in two. `main` only calls `run` and reports its error; everything else moves into `run`:

```go
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	// everything that used to be in main goes here
}
```

- Inside `run`, replace every `log.Fatal(…)` with a `return fmt.Errorf(…)`.
- End `run` with `return http.ListenAndServe(…)`. It only returns when the server stops, and then with the reason.
- `if err := run(); err != nil` is an `if` with a short statement in front: it calls `run()`, stores the result in `err`, then tests it. `err` only exists inside that `if`.

**Why bother:** `log.Fatal` ends the program on the spot.
- Anything you `defer` never runs. In Phase 1 that would be closing the database.
- A function that may kill the whole process can't be tested.

Returning errors up to `main` fixes both.

✅ `go build ./...` works. `MEDIA_DIR=/nope go run ./cmd/fotodirbrowser` prints one `error: …` line and stops, and `echo $?` shows `1`.

### Round 2: a `config` package

A **struct** is a group of named fields: think of a C# class with only public fields and no methods. Names starting with a capital letter are visible from other packages (`public`); lowercase ones aren't.

**Do:** create `internal/config/config.go`:

```go
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	MediaDir string // where the photos are
	Addr     string // where the web server listens, e.g. ":3000"
}
```

and a function that fills it. Start with this one; it handles `MEDIA_DIR` and `ADDR`:

```go
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr: ":3000", // the default
	}

	mediaDir := getenv("MEDIA_DIR")
	if mediaDir == "" {
		return Config{}, errors.New("MEDIA_DIR is not set")
	}
	abs, err := filepath.Abs(mediaDir)
	if err != nil {
		return Config{}, fmt.Errorf("MEDIA_DIR %q: %w", mediaDir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Config{}, fmt.Errorf("MEDIA_DIR: %w", err)
	}
	if !info.IsDir() {
		return Config{}, fmt.Errorf("MEDIA_DIR %q is not a directory", abs)
	}
	cfg.MediaDir = abs

	if addr := getenv("ADDR"); addr != "" {
		cfg.Addr = addr
	}

	return cfg, nil
}
```

Things to notice:
- **`getenv func(string) string`** is a parameter whose type is *a function* that takes a string and returns a string, like `Func<string, string>` in C#.
  - In the real program you pass `os.Getenv` itself, without parentheses: you hand over the function, you don't call it.
  - In a test you pass a fake. That's the whole reason for the parameter.
- **`Config{}`** is an empty `Config`. Every field has its *zero value*: `""` for strings, `0` for numbers, `false` for booleans. On an error you return that together with the error; the caller ignores the `Config` anyway.
- **`return cfg, nil`** means: here's the result, and there was no error.
- **`ADDR` replaces the old `PORT`.** It's the whole listen address: `:3000`, or `127.0.0.1:3000` to listen only on your own machine.

✅ `go build ./...` works. Nothing uses the package yet.

### Round 3: use it from `run`

**Do:** at the top of `run`:

```go
cfg, err := config.Load(os.Getenv)
if err != nil {
	return err
}
```

Then:
- delete the old `PORT`/`MEDIA_DIR` code;
- call `setupRouter(cfg.MediaDir)`;
- listen on `cfg.Addr`.

Your editor adds the import `github.com/elangelo/fotodirbrowser/internal/config` for you; if it doesn't, add it yourself.

✅ `MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser` serves the UI on port 3000 as before. Without `MEDIA_DIR` you get `error: MEDIA_DIR is not set`. There's no default directory any more, so from now on always set `MEDIA_DIR`.

### Round 4: your first test

Go tests are plain functions in files ending in `_test.go`, next to the code they test.

**Do:** create `internal/config/config_test.go`:

```go
package config

import "testing"

func TestLoadNeedsMediaDir(t *testing.T) {
	getenv := func(name string) string { return "" } // a fake: every variable is empty

	_, err := Load(getenv)

	if err == nil {
		t.Fatal("expected an error when MEDIA_DIR is empty, got nil")
	}
}
```

- **Test functions** have a name starting with `Test` and take `t *testing.T`. `go test` finds and runs all of them.
- **`getenv := func(name string) string { … }`** is a function written inline, like a C# lambda, stored in a variable.
- **`_`** throws away a return value you don't need.
- **`t.Fatal` vs `t.Errorf`:** `t.Fatal` fails the test and stops it right there. `t.Errorf` fails it but keeps going, so you see every wrong field at once.

Now write a second test yourself, `TestLoadDefaults`:
- a fake `getenv` that returns a real directory for `"MEDIA_DIR"` and `""` for anything else;
- check that `cfg.MediaDir` is that directory and `cfg.Addr` is `":3000"`.

Use `t.TempDir()` for the directory: it creates an empty one and deletes it after the test.

✅ `go test ./internal/config -v` shows both tests as `PASS`. Then break `Load` on purpose (change the default to `":4000"`) and watch `TestLoadDefaults` fail.

<details><summary>Spoiler: TestLoadDefaults</summary>

```go
func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	getenv := func(name string) string {
		if name == "MEDIA_DIR" {
			return dir
		}
		return ""
	}

	cfg, err := Load(getenv)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.MediaDir != dir {
		t.Errorf("MediaDir = %q, want %q", cfg.MediaDir, dir)
	}
	if cfg.Addr != ":3000" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":3000")
	}
}
```
The inline function can use `dir` from the surrounding test: it "captures" the variable, just like a C# lambda.
</details>

### The other settings: add them when you need them

The plan lists more settings: `DATA_DIR`, `SCAN_INTERVAL`, `THUMB_WORKERS` and `DEV`. Add each one to `Config` when a step first needs it, with one more test. Step 0.5 needs `DEV`; Phase 1 needs the rest. The patterns:

| Kind of setting | How |
|---|---|
| text with a default | like `ADDR` |
| a duration, like `6h` | `time.ParseDuration(s)` returns `(time.Duration, error)` |
| a number | `strconv.Atoi(s)` returns `(int, error)`; default `runtime.NumCPU()` |
| on/off | `cfg.Dev = getenv("DEV") == "1"` |

> DONE 2026-12-22

## Step 0.5: Build the frontend into the binary and drop Node.js

Right now the frontend files sit in `web/`, and the server reads them from disk with `http.Dir("web")`. That only works when you start the program from the repository root. In this step:
- the browser loads the JavaScript without webpack;
- the files get compiled *into* the binary, so one file is the whole app;
- `DEV=1` switches back to reading from disk while you work on the frontend.

There are five rounds. Build and run after each one.

> **Tip before you start:** `gofmt -l .` lists Go files that aren't formatted the Go way; right now that's most of yours, because of mixed tabs and spaces. Run `gofmt -w .` once to fix them all, and turn on format-on-save in VS Code (`"editor.formatOnSave": true`) so it never comes back.

### Round 1: the `DEV` setting

This is the "on/off" pattern from the end of step 0.4.

**Do:**
1. In `internal/config/config.go`, add a field to `Config`:
   ```go
   Dev bool // serve web/ from disk instead of the copy inside the binary
   ```
2. In `Load`, just before `return cfg, nil`:
   ```go
   cfg.Dev = getenv("DEV") == "1"
   ```
   `getenv("DEV") == "1"` is a comparison, so its value is `true` or `false`, and that goes straight into the field. Any other value, or no `DEV` at all, means `false`.
3. Add a test `TestLoadDev`, like your `TestLoadDefaults`, where the fake `getenv` also returns `"1"` for `"DEV"`. Check `cfg.Dev` is `true`. (`TestLoadDefaults` can check it's `false`.)

✅ `go test ./internal/config -v` passes. Nothing uses `Dev` yet.

### Round 2: JavaScript without webpack

The frontend is split over several files (`main.js` imports `api.js`, `gallery.js`, …). webpack glued them into one `bundle.js`. Modern browsers can follow those `import` lines themselves, if the first script is loaded as a *module*.

**Do:**
1. In `web/index.html`, replace
   ```html
   <script src="/js/bundle.js"></script>
   ```
   with
   ```html
   <script type="module" src="/js/main.js"></script>
   ```
2. While you're in `index.html`, delete `<link rel="stylesheet" href="/css/mosaic.css">`.
3. Delete the dead code, which nothing uses:
   - `git rm web/js/mosaic.js web/css/mosaic.css`;
   - in `web/js/keyboard.js`, the block starting with `// Layout switching` (the three `addShortcut(['1'] …)`, `['2']` and `['3']` calls) and the `switchLayout` method further down. They call a method that doesn't exist.

Your server still reads `web/` from disk, so you can test this before touching Go.

✅ Start the server, open `http://localhost:3000`, and open the browser's developer tools (F12):
- **Network tab:** `main.js`, `api.js`, `gallery.js`, … all load with status 200. Nothing asks for `bundle.js`.
- **Console tab:** no errors about scripts.

Folders still don't show up: the page asks for `/api/breadcrumb`, which doesn't exist yet. That's step 0.6.

### Round 3: compile the files into the binary

Go can put files inside the compiled program with a special comment, `//go:embed`.

**Do:** create `web/web.go` (yes, a Go file in the frontend folder):

```go
// Package web holds the frontend files, compiled into the binary.
package web

import "embed"

//go:embed index.html css js
var Files embed.FS
```

How this works:
- **`//go:embed`** is a comment that the compiler reads as an instruction. There's no space between `//` and `go:embed`, and it must sit directly above a variable.
- **`index.html css js`** is the list of files and folders to include. Folders are included with everything inside them.
- **`embed.FS`** is the type of that variable: a read-only, in-memory folder holding those files.
- **The paths are relative to the folder of the `.go` file,** and may not go up with `..`. That's why this file lives *inside* `web/`: from `cmd/fotodirbrowser/` you can't reach `../../web`.
- **`package web`** makes `web/` a Go package of its own, which `main` can import. `Files` starts with a capital letter, so `main` can use it as `web.Files`.

✅ `go build ./...` works. The program doesn't use `web.Files` yet.

### Round 4: serve the embedded files

`http.FileServer(http.Dir("web"))` reads from disk. `http.FileServerFS(…)` serves from anything that *behaves like* a folder of files. Go describes "behaves like a folder" with an interface, `fs.FS` (from the `io/fs` package). Both of these satisfy it:
- `web.Files`, the copy inside the binary;
- `os.DirFS("web")`, the real folder on disk.

That's the same idea as ASP.NET's `IFileProvider`, with its `EmbeddedFileProvider` and `PhysicalFileProvider`. The file server doesn't care which one it gets.

**Do:**
1. In `run`, just before `router := setupRouter(…)`, choose the files:
   ```go
   var static fs.FS = web.Files
   if cfg.Dev {
   	static = os.DirFS("web")
   }
   ```
   - `var static fs.FS = web.Files` declares a variable whose type is the *interface* `fs.FS`, and starts it with the embedded files. Because its type is the interface, it may later hold the folder on disk instead.
   - With `static := web.Files` the type would be `embed.FS`, and `static = os.DirFS("web")` would no longer compile. That's why this line spells out the type.
2. Pass it to `setupRouter`. Change the signature to:
   ```go
   func setupRouter(mediaDir string, static fs.FS) http.Handler {
   ```
   and the call to `setupRouter(absMediaDir, static)`.
3. In `setupRouter`, replace everything from `frontendDistDir := "web"` up to and including `mux.Handle("GET /", frontendServer)` with one line:
   ```go
   mux.Handle("GET /", http.FileServerFS(static))
   ```
4. Fix the imports: add `"io/fs"` and `"github.com/elangelo/fotodirbrowser/web"`, and remove `"log"` (nothing uses it any more). Go refuses to build with an unused import, and the error message tells you which one.

Optional cleanup while you're in `run`: `config.Load` already makes `MEDIA_DIR` absolute and checks that it exists. The `filepath.Abs` and `os.Stat` lines in `run` do the same thing a second time, so you can delete them and use `cfg.MediaDir` directly. Then `"path/filepath"` becomes an unused import too.

✅ Two checks:
- **It's really embedded.** Build a binary and run it from a directory that has no `web/` folder:
  ```bash
  go build -o /tmp/fdb ./cmd/fotodirbrowser
  cd /tmp && MEDIA_DIR=$OLDPWD/docs/example ./fdb
  ```
  `http://localhost:3000` still shows the page, so the files come from inside `fdb`. (`$OLDPWD` is the directory you were in before `cd`.)
- **DEV mode.** From the repo root, run `DEV=1 MEDIA_DIR=docs/example go run ./cmd/fotodirbrowser`, change a color in `web/css/main.css`, and reload the browser: the change shows without rebuilding. Without `DEV=1` you'd have to rebuild, because the binary holds the old copy.

### Round 5: remove Node.js

Nothing uses the old Express server or webpack any more.

**Do:**
1. `git rm -r frontend`
2. In `.gitignore`, delete the block under `# Node.js / Frontend` (`node_modules/`, `frontend/dist/`, the `npm`/`yarn` lines and `package-lock.json`).

✅ `git status` shows `frontend/` as deleted, `go build ./...` still works, and you no longer need Node.js installed for this project.

> DONE 2026-12-23

## Step 0.6: Make the UI work again (a throwaway exercise)

The frontend was written for the old Express server. It calls `/api/breadcrumb`, which returns 404 here, so no folder loads. Phase 2 replaces all of this with `/api/dir`. Fixing it now is still worth it: it's a good first real handler, and you get a working UI to look at.

**Concepts:**
- **Struct tags** set JSON names: ``Path string `json:"relativePath"` `` is the Go version of `[JsonPropertyName("relativePath")]`. Only exported (capitalized) fields are encoded.
- **nil vs empty slices:** a nil `[]string` encodes as `null`, but an empty one (`[]string{}`) encodes as `[]`. JavaScript that calls `.length` on `null` throws, so initialize slices you return as JSON.
- **Pointers for "maybe absent":** a nil `*string` encodes as `null`.
- **`path` vs `path/filepath`:** `path` is for slash-separated paths, like URLs and the API's `/2020/2020-01-01`. `filepath` is for paths on the operating system. Use `path.Dir`, `path.Base` and `path.Clean` on API paths.
- **`slices` and `strings` packages:** `strings.Split`, `slices.Index`, `slices.Sort`.

**Do:**
1. In `internal/api/types.go`:
   - tag the `Path` fields `json:"relativePath"`;
   - add ``Type string `json:"type"` `` (always `"folder"`) and `Tags []string` to `FolderItem`;
   - fill them in `readDirectory`.
2. Add a handler for `GET /api/breadcrumb?path=` that returns:
   ```json
   {"breadcrumbs": [{"name": "Home", "path": "/"}, {"name": "2020", "path": "/2020"}],
    "navigation": {"previous": null, "next": "/2021"}}
   ```
   `previous` and `next` are the sibling directories before and after the current one, sorted by name.
3. Put the pure part (path → breadcrumbs) in its own function and give it a *table-driven* test. Cover `/`, `/2020`, `/2020/2020-01-01` and a trailing slash.

A table-driven test runs the same check over a list of cases, like xUnit's `[Theory]` + `[InlineData]`. Here's the pattern, with an example function `parseSize`:

```go
func TestParseSize(t *testing.T) {
	tests := []struct { // a list of anonymous structs: one per case
		name    string
		in      string
		want    int
		wantErr bool
	}{
		{"plain", "300", 300, false},
		{"empty", "", 0, true},
	}
	for _, tc := range tests { // range loops over the list; _ skips the index
		t.Run(tc.name, func(t *testing.T) { // each case shows up as its own sub-test
			got, err := parseSize(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}
```

For breadcrumbs, `want` is a slice of crumbs rather than an `int`. Compare slices with `slices.Equal(got, tc.want)`; it works because a crumb struct holding only strings can be compared with `==`.

✅ The browser shows folders, breadcrumbs and working ◀ ▶ folder navigation. Thumbnails are still full-size originals; Phase 2 fixes that.

<details><summary>Hint: siblings</summary>

`os.ReadDir` already returns entries sorted by name. Keep the directories, find the current name with `slices.Index`, then look at index−1 and index+1. The root `/` has no siblings.
</details>

## Step 0.7: Graceful shutdown and server timeouts

**Concepts:**
- **`context.Context`** is roughly `CancellationToken` + deadline + request-scoped values. By convention it's the first parameter: `func Do(ctx context.Context, …)`. Every incoming request has one, `r.Context()`, which is cancelled when the client disconnects.
- **`signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`** returns a context that's cancelled on Ctrl-C or `docker stop`.
- **`http.Server{…}` instead of `http.ListenAndServe`** gives you two things:
  - `ReadHeaderTimeout`, which protects against clients that send headers very slowly;
  - `Shutdown(ctx)`, which stops accepting new connections and waits for the requests in flight.

  Don't set a short `WriteTimeout`: streaming a video is one long response.
- **Goroutines and channels:**
  - `go f()` runs `f` concurrently.
  - A channel receive, `<-ch`, blocks until a value arrives or the channel is closed.
  - `select` waits for whichever of several channel operations is ready first.

**Do:**
1. Start `srv.ListenAndServe()` in a goroutine.
2. Wait for the signal context.
3. Call `srv.Shutdown` with a 10-second timeout context (`context.WithTimeout`, followed by `defer cancel()`).
4. Treat `http.ErrServerClosed` from `ListenAndServe` as normal.

✅ Start the server, request `/health`, press Ctrl-C. You see a "shutting down" log line, and `echo $?` prints `0`.

<details><summary>Hint: the shape</summary>

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

errc := make(chan error, 1) // buffered, so the goroutine never blocks on send
go func() { errc <- srv.ListenAndServe() }()

select {
case err := <-errc: // failed to start, e.g. port in use
	return err
case <-ctx.Done(): // Ctrl-C or SIGTERM
}
// … Shutdown with a timeout context
```
</details>

## Step 0.8: Docker and CI

**Concepts:**
- **Static binaries.** With `CGO_ENABLED=0`, the Go binary doesn't depend on the system's C library, so it runs in any Linux image.
  - `-trimpath` removes your local paths from the binary.
  - `-ldflags="-s -w"` strips debug symbols, for a smaller release binary.
- **Cross-compiling** takes two environment variables: `GOOS=linux GOARCH=arm64 go build …`.
- **Multi-stage Dockerfile:** compile in the `golang` image, then copy only the binary into a slim runtime image that has the tools it calls.

**Do:**
1. Write a root `Dockerfile`:
   - **Build stage:** `FROM golang:1.27 AS build`. Copy `go.mod` and `go.sum` first and run `go mod download`; that layer stays cached until the dependencies change. Then copy the rest and build with `CGO_ENABLED=0`.
   - **Runtime stage:** `FROM debian:trixie-slim`.
     - `apt-get install -y --no-install-recommends ffmpeg libvips-tools`.
     - Copy the binary to `/usr/local/bin/fotodirbrowser`.
     - Create and switch to a non-root user whose uid can read your photos on the NAS.
     - `ENTRYPOINT ["/usr/local/bin/fotodirbrowser"]`, `CMD ["serve"]`, `EXPOSE 3000`.
2. Write a `.dockerignore` listing `.git`, `legacy/`, `data/` and `docs/`.
3. Push. The existing workflow builds the root `Dockerfile`, so CI goes green. (Optional: update the actions to their current major versions.)

✅ Build and run:
```bash
docker build -t fotodirbrowser .
docker run --rm -p 3000:3000 -e MEDIA_DIR=/media \
  -v "$PWD/docs/example:/media:ro" fotodirbrowser
```
The UI works. `docker image ls fotodirbrowser` shows that most of the image is ffmpeg, not your binary.

## Step 0.9: Debugging

Replace the PHP `.vscode/launch.json` with:

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "name": "serve",
      "type": "go",
      "request": "launch",
      "mode": "auto",
      "program": "${workspaceFolder}/cmd/fotodirbrowser",
      "env": {
        "MEDIA_DIR": "${workspaceFolder}/docs/example",
        "DATA_DIR": "${workspaceFolder}/data",
        "DEV": "1"
      }
    }
  ]
}
```

Then try it out:
1. Set a breakpoint in your breadcrumb handler and press F5.
2. Load the page and look at `r.URL.Query()`.
3. In the debug console, evaluate an expression such as `len(entries)`.

The terminal equivalent is `dlv debug ./cmd/fotodirbrowser -- serve`.

✅ You stopped on a breakpoint and stepped into `os.ReadDir`.

## Wrap-up

Can you answer these without looking back?
1. Why is `DirectoryHandler` an `http.Handler` without ever saying so?
2. What does `http.HandlerFunc(f)` do, and why is it a *type conversion* rather than a function call?
3. Why does `run()` return an error instead of calling `log.Fatal`?
4. What happens to a request in flight when you press Ctrl-C, now and before step 0.7?
5. Why can't `cmd/fotodirbrowser/main.go` embed `../../web` directly?
6. When does `encoding/json` write `null` and when `[]`?

Next: [Phase 1, the index and the scanner](tutorial-phase-1.md).
