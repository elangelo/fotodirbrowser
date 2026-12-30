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

Open the app now and no folders show up. Two things are wrong:
- **The page asks for `/api/breadcrumb`,** gets a 404, and gives up. That endpoint only existed in the old Express server.
- **The JSON field names don't match** what the JavaScript reads. It looks for `relativePath`; your Go code sends `path`.

In this step you fix both. Phase 2 throws all of this away and replaces it with one endpoint, `/api/dir`. It's still worth doing: it's a good first real handler, and you get a working UI to look at. There are four rounds.

### Round 1: JSON names with struct tags

Concepts:
- **`encoding/json` turns a struct into JSON.** Only fields whose name starts with a capital letter are included.
- **A struct tag sets the JSON name.** It's the text between backticks after the field's type: ``Path string `json:"relativePath"` `` sends the field as `relativePath`. It's the Go version of C#'s `[JsonPropertyName("relativePath")]`.
- **nil vs empty slice.** `var tags []string` is a *nil* slice, which becomes `null` in JSON. `[]string{}` is an *empty* slice, which becomes `[]`. JavaScript that calls `.length` on `null` crashes, so always give JSON lists a real empty slice.

**Do:**
1. In `internal/api/types.go`, change the tag of `MediaItem.Path` from `json:"path"` to `json:"relativePath"`.
2. Replace `FolderItem` with:
   ```go
   type FolderItem struct {
   	Type string   `json:"type"`         // always "folder"
   	Name string   `json:"name"`         // Folder name
   	Path string   `json:"relativePath"` // Relative path from media root
   	Tags []string `json:"tags"`         // empty until Phase 4
   }
   ```
   The gallery uses `type` to tell folders from photos.
3. In `internal/api/directory.go`, in `readDirectory`, fill in the two new fields where the `FolderItem` is built:
   ```go
   folder := FolderItem{
   	Type: "folder",
   	Name: name,
   	Path: filepath.Join(relativePath, name),
   	Tags: []string{},
   }
   ```

✅ With the server running:
```bash
curl -s 'localhost:3000/api/directory?path=/2020'
```
prints
```json
{"currentPath":"/2020","folders":[{"type":"folder","name":"2020-01-01","relativePath":"/2020/2020-01-01","tags":[]}],"media":[],"tags":[]}
```

### Round 2: the breadcrumb function

The breadcrumb bar shows where you are: **Home › 2020 › 2020-01-01**. Each part is a link. You'll write that as a *pure* function: it gets a string and returns a value, and touches no disk or network. Pure functions are the easiest code to test.

Concepts:
- **`path` vs `path/filepath`.**
  - `path` handles paths with forward slashes, like the API's `/2020/2020-01-01`.
  - `path/filepath` handles paths on your operating system's disk.
  - Use `path` for API paths and `filepath` for disk paths.
- **`strings.Split(s, "/")`** cuts a string at every `/` and returns a slice of the pieces. `"/2020/2020-01-01"` becomes `["", "2020", "2020-01-01"]`: the piece before the first `/` is an empty string.
- **`for _, part := range parts { … }`** loops over a slice. `range` gives two values per item, the index and the item; `_` throws the index away. That's C#'s `foreach (var part in parts)`.
- **`append(slice, item)`** returns the slice with one item added. Always assign the result back: `crumbs = append(crumbs, c)`. It's roughly `List<T>.Add`.

**Do:** create `internal/api/breadcrumb.go`:

```go
package api

// Crumb is one link in the breadcrumb bar.
type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}
```

Then write the function yourself:

```go
// breadcrumbs turns "/2020/2020-01-01" into Home, 2020, 2020-01-01.
func breadcrumbs(p string) []Crumb {
	// your code
}
```

It should return:

| Input | Output |
|---|---|
| `/` | `Home → /` |
| `/2020` | `Home → /`, `2020 → /2020` |
| `/2020/2020-01-01` | `Home → /`, `2020 → /2020`, `2020-01-01 → /2020/2020-01-01` |

The steps:
1. Start with a slice that already holds the Home crumb: `crumbs := []Crumb{{Name: "Home", Path: "/"}}`.
2. Keep a string `current := ""`.
3. Loop over `strings.Split(p, "/")`, and skip empty pieces with `if part == "" { continue }`.
4. For every other piece, add `"/" + part` to `current` and append a crumb with that name and path.
5. Return `crumbs`.

<details><summary>Spoiler: breadcrumbs</summary>

```go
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
Add `"strings"` to the imports.
</details>

✅ `go build ./...` works.

### Round 3: a table-driven test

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

**Do:** create `internal/api/breadcrumb_test.go` with `TestBreadcrumbs`.
- **Cases:** `/`, `/2020`, `/2020/2020-01-01`, and `/2020/` (a trailing slash must not add an empty crumb).
- **Expected values:** each case's `want` is a `[]Crumb`. You can write the crumbs short, as `{"Home", "/"}`: the values fill the fields in order.
- **Comparing:** compare the result with `slices.Equal(got, tc.want)`. That works because a struct holding only strings can be compared with `==`.

<details><summary>Spoiler: TestBreadcrumbs</summary>

```go
package api

import (
	"slices"
	"testing"
)

func TestBreadcrumbs(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []Crumb
	}{
		{"root", "/", []Crumb{{"Home", "/"}}},
		{"year", "/2020", []Crumb{{"Home", "/"}, {"2020", "/2020"}}},
		{"day", "/2020/2020-01-01", []Crumb{{"Home", "/"}, {"2020", "/2020"}, {"2020-01-01", "/2020/2020-01-01"}}},
		{"trailing slash", "/2020/", []Crumb{{"Home", "/"}, {"2020", "/2020"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := breadcrumbs(tc.in)
			if !slices.Equal(got, tc.want) {
				t.Errorf("breadcrumbs(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
```
</details>

✅ `go test ./internal/api -v` shows `TestBreadcrumbs` with four passing sub-tests: `root`, `year`, `day` and `trailing_slash`.

### Round 4: the `/api/breadcrumb` handler

The frontend expects this answer:

```json
{"breadcrumbs": [{"name": "Home", "path": "/"}, {"name": "2008", "path": "/2008"}],
 "navigation": {"previous": "/2004", "next": "/2020"}}
```

`previous` and `next` are the folders next to the current one, sorted by name. When there's none, the value is `null`.

Concepts:
- **Pointers for "maybe absent".**
  - `*string` means "a pointer to a string". A pointer is either `nil`, which becomes `null` in JSON, or points at a string.
  - `&prev` takes the address of the variable `prev`, so `&prev` has type `*string`. It's the closest thing Go has to C#'s `string?`.
- **Method values.**
  - The handler is a method on your existing `DirectoryHandler`, so it can use `h.MediaRoot`.
  - `dirHandler.ServeBreadcrumb`, without parentheses, is that method bound to `dirHandler`: a function value, like a C# method group turned into a delegate.
  - Its signature is `func(http.ResponseWriter, *http.Request)`, so you register it with `HandleFunc`.
- **`path.Clean("/" + p)`.** It removes `.` and `..` parts, and it can never climb above the leading `/`. `/../etc` becomes `/etc`, which is inside your media folder. That makes the path safe to join with `MediaRoot`.
- **`slices.Index(list, item)`** returns the position of `item`, or `-1` when it isn't there.

**Do:**
1. Add these types to `breadcrumb.go`:
   ```go
   // Navigation holds the sibling folders before and after the current one.
   // A nil pointer becomes null in JSON: "there is no previous/next folder".
   type Navigation struct {
   	Previous *string `json:"previous"`
   	Next     *string `json:"next"`
   }

   // BreadcrumbResponse is what /api/breadcrumb returns.
   type BreadcrumbResponse struct {
   	Breadcrumbs []Crumb    `json:"breadcrumbs"`
   	Navigation  Navigation `json:"navigation"`
   }
   ```
2. Add the handler. Read it line by line; every part is something you've seen:
   ```go
   // ServeBreadcrumb handles GET /api/breadcrumb?path=...
   func (h *DirectoryHandler) ServeBreadcrumb(w http.ResponseWriter, r *http.Request) {
   	p := path.Clean("/" + r.URL.Query().Get("path"))
   	resp := BreadcrumbResponse{Breadcrumbs: breadcrumbs(p)}

   	if p != "/" { // the root has no siblings
   		parent := path.Dir(p) // "/2020/2020-01-01" → "/2020"
   		entries, err := os.ReadDir(filepath.Join(h.MediaRoot, parent))
   		if err == nil {
   			var siblings []string
   			for _, e := range entries { // os.ReadDir returns them sorted by name
   				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
   					siblings = append(siblings, e.Name())
   				}
   			}
   			i := slices.Index(siblings, path.Base(p)) // path.Base: "/2020/2020-01-01" → "2020-01-01"
   			if i > 0 {
   				prev := path.Join(parent, siblings[i-1])
   				resp.Navigation.Previous = &prev
   			}
   			if i >= 0 && i < len(siblings)-1 {
   				next := path.Join(parent, siblings[i+1])
   				resp.Navigation.Next = &next
   			}
   		}
   	}

   	w.Header().Set("Content-Type", "application/json")
   	json.NewEncoder(w).Encode(resp)
   }
   ```
   The imports of `breadcrumb.go` become `encoding/json`, `net/http`, `os`, `path`, `path/filepath`, `slices` and `strings`.
3. In `setupRouter`, right after the `/api/directory` line:
   ```go
   mux.HandleFunc("GET /api/breadcrumb", dirHandler.ServeBreadcrumb)
   ```

✅ With `MEDIA_DIR=docs/example`:
```bash
curl -s 'localhost:3000/api/breadcrumb?path=/2008'
# {"breadcrumbs":[{"name":"Home","path":"/"},{"name":"2008","path":"/2008"}],"navigation":{"previous":"/2004","next":"/2020"}}
curl -s 'localhost:3000/api/breadcrumb?path=/../etc'
# stays inside the media folder: Home › etc, no siblings
```
Then open `http://localhost:3000` in the browser:
- folders show up, with breadcrumbs and working ◀ ▶ buttons;
- clicking a folder opens it, and clicking a photo opens the lightbox.

Two things you'll notice in the Network tab, both fine until Phase 2:
- **Every image is loaded twice, first with status 307.** The frontend builds `/api/media//2020/…` (a double slash), and the router redirects that to the clean URL.
- **The "thumbnails" are the full-size originals.**

<details><summary>Errors you might hit</summary>

- **`cannot use prev (variable of type string) as *string value in assignment`**
  You wrote `resp.Navigation.Previous = prev`. The field holds a *pointer*, so give it the address: `&prev`.
- **`undefined: slices`** (or `strings`, `path`, …)
  The import is missing. VS Code adds it on save if the Go extension is set up; otherwise add it to the `import (…)` block yourself.
- **`cannot use dirHandler.ServeBreadcrumb (value of type func(w http.ResponseWriter, r *http.Request)) as http.Handler value in argument to mux.Handle`**
  Use `HandleFunc`, not `Handle`: you're passing a function.
- **`not enough arguments in call to dirHandler.ServeBreadcrumb` … `have () want (http.ResponseWriter, *http.Request)`**
  You wrote `dirHandler.ServeBreadcrumb()` with parentheses, which *calls* it. Leave the parentheses off to pass the method itself.
- **Folders appear as broken images, and clicking one opens the lightbox.**
  `Type: "folder"` is missing in `readDirectory`.
</details>

>DONE: 2026-12-24

## Step 0.7: Graceful shutdown and server timeouts

Right now Ctrl-C kills the server immediately, even in the middle of a request. In Phase 1 that gets worse: the database would be closed without warning. In this step the server stops properly instead:
- it stops accepting new connections;
- it lets the requests in progress finish;
- it exits with status 0.

There are two rounds.

### Round 1: an `http.Server` you can control

`http.ListenAndServe(addr, handler)` is a shortcut. It creates a server you never get to see, so you can't tell it to stop. Create the server yourself instead.

**Do:** in `run`, replace the `http.ListenAndServe` call and its `if err != nil` with:

```go
srv := &http.Server{
	Addr:              cfg.Addr,
	Handler:           router,
	ReadHeaderTimeout: 10 * time.Second,
}
if err := srv.ListenAndServe(); err != nil {
	return fmt.Errorf("server failed to start: %w", err)
}
return nil
```

- **`&http.Server{…}`** creates a struct value and takes its address, so `srv` is a `*http.Server`, a pointer. Its methods need the pointer, because they change the server's state. In C# terms, think `new HttpServer { … }`, a reference you can call methods on.
- **`ReadHeaderTimeout`** drops a client that takes longer than 10 seconds to send its request headers. Without it, someone could hold connections open forever by sending headers very slowly.
- **`10 * time.Second`:** a `time.Duration` is a number of nanoseconds, and `time.Second` is one second's worth, so you multiply.

Don't set `WriteTimeout`: streaming a long video is one long response, and a write timeout would cut it off.

Add `"time"` to the imports.

✅ The server works exactly as before.

### Round 2: stop on Ctrl-C

Concepts, one at a time:
- **`context.Context`** carries a "please stop" signal through your program. It's roughly C#'s `CancellationToken`:
  - `ctx.Done()` returns a channel that gets closed when the context is cancelled;
  - every HTTP request has one, `r.Context()`, which is cancelled when the browser disconnects.
- **`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`** returns a context that's cancelled when the program gets Ctrl-C (`os.Interrupt`) or `docker stop` (`SIGTERM`). It also returns a `stop` function that releases the signal handling; `defer stop()` calls it when `run` returns.
- **A goroutine:** `go f()` starts `f` running *at the same time* as the rest of your code, like `Task.Run(f)`. `srv.ListenAndServe()` blocks until the server stops, so it must run in a goroutine, or `run` could never get to the shutdown code.
- **A channel, `chan error`,** is a pipe for passing values between goroutines.
  - `errc <- err` sends a value into the pipe; `err := <-errc` receives one, waiting until it arrives.
  - `make(chan error, 1)` gives the channel room for one value, so the goroutine can always send and finish even if nobody is receiving any more.
- **`select`** waits on several channel operations and runs the case for whichever is ready first, like `await Task.WhenAny(…)`.
- **`srv.Shutdown(ctx)`** stops accepting new connections and waits for running requests to finish, but no longer than `ctx` allows. `context.WithTimeout(…, 10*time.Second)` makes a context that cancels itself after 10 seconds, and `defer cancel()` cleans it up.

**Do:** replace the code from Round 1 with:

```go
srv := &http.Server{
	Addr:              cfg.Addr,
	Handler:           router,
	ReadHeaderTimeout: 10 * time.Second,
}

// ctx is cancelled when you press Ctrl-C or Docker sends SIGTERM.
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

errc := make(chan error, 1)
go func() {
	errc <- srv.ListenAndServe() // only returns when the server stops
}()

select {
case err := <-errc: // the server stopped by itself, e.g. the port was taken
	return fmt.Errorf("server failed to start: %w", err)
case <-ctx.Done(): // Ctrl-C or SIGTERM
}

fmt.Println("shutting down")
shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
if err := srv.Shutdown(shutdownCtx); err != nil {
	return fmt.Errorf("shutdown: %w", err)
}
return nil
```

- **`go func() { … }()`** defines an anonymous function and starts it as a goroutine in one go. The `()` at the end calls it.
- **`case <-ctx.Done():`** has an empty body. Once it fires, the code simply continues after the `select`.

Add `"context"`, `"os/signal"` and `"syscall"` to the imports.

✅ Three checks:
- **Clean stop.** Start the server, open the page, press Ctrl-C. It prints `shutting down`, and `echo $?` shows `0`.
- **Port already in use.** Start a second copy while the first one runs. It stops right away with `error: server failed to start: listen tcp :3000: bind: address already in use`, and exit status `1`.
- **Fast `docker stop`.** After step 0.8, `docker stop` finishes in well under a second, because the server reacts to SIGTERM. Without this step Docker waits 10 seconds and then kills it.

> DONE 2026-12-24

## Step 0.8: Docker and CI

GitHub Actions builds a Docker image on every push, from a `Dockerfile` in the repository root. Since step 0.2 there isn't one (the old one is in `legacy/`), so every build fails. In this step you write a new one. There are four rounds.

### Round 1: the Dockerfile

A *multi-stage* Dockerfile uses two images:
- **a big one with the Go compiler,** to build the program;
- **a small one that only runs it,** with the program copied in.

The compiler never ends up in the final image.

Concepts:
- **`CGO_ENABLED=0`** builds a program that doesn't depend on the system's C library. It runs on any Linux, including a different distribution than the one it was built on.
- **`-trimpath`** removes your machine's directory names from the binary.
- **`-ldflags="-s -w"`** strips debugging information, for a smaller file. Keep it for Docker only: you want that information locally, for the debugger.

**Do:** create `Dockerfile` in the repository root:

```dockerfile
# Stage 1: compile the Go program.
FROM golang:1.27 AS build
WORKDIR /src
# Dependencies first: this layer is reused until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /fotodirbrowser ./cmd/fotodirbrowser

# Stage 2: a small image with only the program and the tools it calls.
FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg libvips-tools \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /fotodirbrowser /usr/local/bin/fotodirbrowser
RUN useradd --system --uid 1000 app
USER app
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/fotodirbrowser"]
```

Line by line:
- **`FROM golang:1.27 AS build`** starts from the official Go image and names this stage `build`.
- **`COPY go.mod go.sum ./` then `RUN go mod download`** downloads the dependencies *before* copying your code. Docker caches each step, so as long as `go.mod` and `go.sum` don't change, the next build skips the download.
- **`COPY . .` and `RUN … go build`** copy your code and compile it to `/fotodirbrowser`.
- **`FROM debian:trixie-slim`** starts the second, final image.
  - `ffmpeg` and `libvips-tools` are the external programs that Phase 1 (`ffprobe`) and Phase 2 (`vipsthumbnail`) call.
  - `rm -rf /var/lib/apt/lists/*` throws away the package lists apt downloaded, so they don't take space in the image.
- **`COPY --from=build …`** takes just the compiled program from the first stage.
- **`useradd …` and `USER app`** run the program as an ordinary user instead of root. On the NAS, that user (uid `1000`) must be able to read your photos. If your photos belong to another uid, use that number instead.
- **`ENTRYPOINT`** is the command the container runs.

### Round 2: `.dockerignore`

`COPY . .` copies everything in the folder into the build. Leave out what the build doesn't need: it makes builds faster, and keeps `.git` out of the image.

**Do:** create `.dockerignore`:
```
.git
legacy
data
docs
```

### Round 3: build and run it

✅ From the repository root:
```bash
docker build -t fotodirbrowser .
docker run --rm -p 3000:3000 -e MEDIA_DIR=/media \
  -v "$PWD/docs/example:/media:ro" fotodirbrowser
```
- **`-p 3000:3000`** makes the container's port 3000 reachable as port 3000 on your machine.
- **`-e MEDIA_DIR=/media`** sets the environment variable your `config.Load` reads.
- **`-v "$PWD/docs/example:/media:ro"`** makes your example folder appear inside the container as `/media`, read-only (`:ro`).

`http://localhost:3000` works as before. In another terminal:
- **`docker image ls fotodirbrowser`** shows about 600 MB, almost all of it ffmpeg; your program is about 7 MB.
- **`docker stop` on the container** returns in well under a second, thanks to step 0.7.

### Round 4: CI

**Do:** commit and push. Then open the repository's **Actions** tab on GitHub and check that the `ci` workflow is green.

If it fails on one of the `uses:` lines rather than on your Dockerfile, the action version is too old. Bump each `uses:` to the current major version shown on that action's GitHub page, for example `actions/checkout@v3` → the latest `v`.

✅ The workflow is green, and a new image appears under the repository's **Packages**.

> DONE: 2026-12-25


## Step 0.9: Debugging

A debugger lets you pause the program on a line, look at variables, and step through code one line at a time. Go's debugger is called Delve (`dlv`); the VS Code Go extension installs it and drives it for you.

### Round 1: a launch configuration

`.vscode/launch.json` tells VS Code how to start the program under the debugger. The current one is for PHP.

**Do:** replace `.vscode/launch.json` with:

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
      "cwd": "${workspaceFolder}",
      "env": {
        "MEDIA_DIR": "${workspaceFolder}/docs/example",
        "DEV": "1"
      }
    }
  ]
}
```

- **`"type": "go"`** uses the Go extension.
- **`"program"`** is the package to build: your `main` package.
- **`"cwd"`** is the directory the program starts in. Without it, VS Code starts the program in `cmd/fotodirbrowser`. With `DEV=1`, `os.DirFS("web")` then looks for `cmd/fotodirbrowser/web`, which doesn't exist, and every page is a 404.
- **`"env"`** sets the environment variables your `config.Load` reads. `${workspaceFolder}` is the repository root.

### Round 2: stop on a breakpoint

**Do:**
1. **Set a breakpoint.** Open `internal/api/breadcrumb.go` and click left of the line number of `resp := BreadcrumbResponse{…}`. A red dot appears.
2. **Start debugging.** Press F5; the debug toolbar appears at the top.
3. **Trigger it.** Open `http://localhost:3000` and click a folder. VS Code jumps to your breakpoint and highlights the line.
4. **Look around:**
   - The **Variables** panel on the left shows `p`, `r` and `w`. Expand `r` → `URL` to see the request.
   - In the **Debug Console**, type an expression such as `p` or `len(p)` and press Enter.
5. **Step through:**
   - **F10** (Step Over) runs the current line and stops at the next one.
   - **F11** (Step Into) goes *into* a function call. Try it on `breadcrumbs(p)`.
   - **F5** continues until the next breakpoint.
6. Watch `siblings` fill up while you step through the loop.

✅ You stopped on a breakpoint, stepped into `breadcrumbs`, and saw `siblings` in the Variables panel.

<details><summary>Errors you might hit</summary>

- **"Failed to launch: could not find dlv" or similar.**
  Open the command palette (Ctrl-Shift-P), run **Go: Install/Update Tools**, select `dlv` and install it.
- **"go: command not found" when starting.**
  VS Code doesn't see `/usr/local/go/bin`. Add it to your PATH in `~/.profile` (see "Before you start"), log out and back in, and restart VS Code.
- **The breakpoint is a grey hollow circle and never hits.**
  The file you set it in isn't part of the program being debugged, or you set it on a comment or blank line. Put it on a line with code.
</details>

Without VS Code, the terminal equivalent is `MEDIA_DIR=docs/example dlv debug ./cmd/fotodirbrowser`, then `break internal/api/breadcrumb.go:42` (use your line number), `continue`, `print p`, `next`.

## Wrap-up

Can you answer these without looking back?
1. Why is `DirectoryHandler` an `http.Handler` without ever saying so?
2. What does `http.HandlerFunc(f)` do, and why is it a *type conversion* rather than a function call?
3. Why does `run()` return an error instead of calling `log.Fatal`?
4. What happens to a request in flight when you press Ctrl-C, now and before step 0.7?
5. Why can't `cmd/fotodirbrowser/main.go` embed `../../web` directly?
6. When does `encoding/json` write `null` and when `[]`?

Next: [Phase 1, the index and the scanner](tutorial-phase-1.md).

> DONE: 2026-12-25