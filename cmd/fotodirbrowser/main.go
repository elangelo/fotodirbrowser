package main

// Import statements (like C# using)
import (
	"context"
	"flag"
	"fmt" // Formatted I/O (like Console.WriteLine)
	"io/fs"
	"net"
	"net/http" // HTTP server/client
	"os"       // OS operations
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/api"    // Import our API package (adjust module name as needed)
	"github.com/elangelo/fotodirbrowser/internal/config" // Import our config package (adjust module name as needed)
	"github.com/elangelo/fotodirbrowser/internal/scan"
	"github.com/elangelo/fotodirbrowser/internal/store"
	"github.com/elangelo/fotodirbrowser/internal/thumbs"
	"github.com/elangelo/fotodirbrowser/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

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
		return serve(ctx, cfg, st, sc)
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

func serve(ctx context.Context, cfg config.Config, st *store.Store, sc *scan.Scanner) error {
	fmt.Printf("Starting server on port %s\n", cfg.Addr)
	fmt.Printf("Media directory: %s\n", cfg.MediaDir)

	var static fs.FS = web.Files
	if cfg.Dev {
		static = os.DirFS("web")
	}

	root, err := os.OpenRoot(cfg.MediaDir)
	if err != nil {
		return err
	}
	defer root.Close()
	th := thumbs.New(filepath.Join(cfg.DataDir, "thumbs"), cfg.ThumbWorkers)
	sc.Warmer = th // new and changed files get a thumbnail in the background
	go th.RunWarmer(ctx)
	a := api.New(st, sc, th, root, cfg.MediaDir)

	done := make(chan struct{})
	go func() {
		defer close(done)
		sc.Run(ctx, cfg.ScanInterval)
	}()

	// Create router (like ASP.NET routing)
	router := setupRouter(cfg.MediaDir, static, sc, a)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errc := make(chan error, 1)
	go func() {
		errc <- srv.ListenAndServe() // only returns when the server stops
	}()

	select {
	case err := <-errc: // the server stopped by itself, e.g. the port was taken
		return fmt.Errorf("server failed to start: %w", err)
	case <-ctx.Done():
	}

	fmt.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("server shutdown failed: %w", err)
	}
	<-done // wait for scanner to finish
	return nil
}

// setupRouter creates and configures the HTTP router
// This is like Startup.cs ConfigureServices in ASP.NET
func setupRouter(mediaDir string, static fs.FS, sc *scan.Scanner, a *api.API) http.Handler {
	mux := http.NewServeMux()
	a.Routes(mux)

	// Define routes (like app.MapGet in ASP.NET)
	mux.HandleFunc("GET /health", healthCheckHandler)
	mux.HandleFunc("GET /api/status", api.StatusHandler(sc))
	mux.HandleFunc("GET /api/events", api.EventsHandler(sc))

	// NEW: Register the directory API handler
	dirHandler := api.NewDirectoryHandler(mediaDir)
	mux.Handle("GET /api/directory", dirHandler)

	mediaFileServer := http.FileServer(http.Dir(mediaDir))
	mux.Handle("GET /api/media/{path...}", http.StripPrefix("/api/media", mediaFileServer))

	mux.Handle("GET /", http.FileServerFS(static))

	mux.HandleFunc("GET /api/breadcrumb", dirHandler.ServeBreadcrumb)

	// Return configured router
	return logRequests(recoverPanics(mux))
}

// HTTP handler function
// w = response writer (like HttpResponse)
// r = request (like HttpRequest)
func healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	// Set response header
	w.Header().Set("Content-Type", "application/json")

	// Write response body
	// fmt.Fprintf writes formatted string to w
	fmt.Fprintf(w, `{"status": "ok", "message": "Server is running"}`)
}
