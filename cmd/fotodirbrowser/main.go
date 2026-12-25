package main

// Import statements (like C# using)
import (
	"context"
	"fmt" // Formatted I/O (like Console.WriteLine)
	"io/fs"
	"net/http" // HTTP server/client
	"os"       // OS operations
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/api"    // Import our API package (adjust module name as needed)
	"github.com/elangelo/fotodirbrowser/internal/config" // Import our config package (adjust module name as needed)
	"github.com/elangelo/fotodirbrowser/internal/store"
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

	st, err := store.Open(context.Background(), filepath.Join(cfg.DataDir, "fotodirbrowser.db"))
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer st.Close()

	fmt.Printf("Starting server on port %s\n", cfg.Addr)
	fmt.Printf("Media directory: %s\n", cfg.MediaDir)

	var static fs.FS = web.Files
	if cfg.Dev {
		static = os.DirFS("web")
	}

	// Create router (like ASP.NET routing)
	router := setupRouter(cfg.MediaDir, static)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
	return nil
}

// setupRouter creates and configures the HTTP router
// This is like Startup.cs ConfigureServices in ASP.NET
func setupRouter(mediaDir string, static fs.FS) http.Handler {

	mux := http.NewServeMux()

	// Define routes (like app.MapGet in ASP.NET)
	mux.HandleFunc("GET /health", healthCheckHandler)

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
