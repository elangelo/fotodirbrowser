package main

// Import statements (like C# using)
import (
	"fmt" // Formatted I/O (like Console.WriteLine)
	"io/fs"
	"log"           // Logging
	"net/http"      // HTTP server/client
	"os"            // OS operations
	"path/filepath" // File path operations

	"github.com/elangelo/fotodirbrowser/internal/api"    // Import our API package (adjust module name as needed)
	"github.com/elangelo/fotodirbrowser/internal/config" // Import our config package (adjust module name as needed)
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

	// Get absolute path for media directory
	absMediaDir, err := filepath.Abs(cfg.MediaDir)
	if err != nil {
		return fmt.Errorf("invalid media directory: %w", err)
	}

	// Verify media directory exists
	if _, err := os.Stat(absMediaDir); os.IsNotExist(err) {
		return fmt.Errorf("media directory does not exist: %s", absMediaDir)
	}

	fmt.Printf("Starting server on port %s\n", cfg.Addr)
	fmt.Printf("Media directory: %s\n", absMediaDir)

	// Create router (like ASP.NET routing)
	router := setupRouter(absMediaDir)

	// Start HTTP server (blocking call)
	err = http.ListenAndServe(cfg.Addr, router)
	if err != nil {
		return fmt.Errorf("server failed to start: %w", err)
	}
	return nil
}

// setupRouter creates and configures the HTTP router
// This is like Startup.cs ConfigureServices in ASP.NET
func setupRouter(mediaDir string) http.Handler {
	
	mux := http.NewServeMux()

	// Define routes (like app.MapGet in ASP.NET)
	mux.HandleFunc("GET /health", healthCheckHandler)

	// NEW: Register the directory API handler
	dirHandler := api.NewDirectoryHandler(mediaDir)
	mux.Handle("GET /api/directory", dirHandler)

	mediaFileServer := http.FileServer(http.Dir(mediaDir))
	mux.Handle("GET /api/media/{path...}", http.StripPrefix("/api/media", mediaFileServer))

    var static fs.FS = web.Files;

	if cfg

	frontendDistDir := "web"
	// Check if dist directory exists
	if _, err := os.Stat(frontendDistDir); os.IsNotExist(err) {
		log.Printf("WARNING: Frontend dist directory not found at %s", frontendDistDir)
		log.Printf("Run 'cd ../frontend")
	} else {
		fmt.Printf("Serving frontend from: %s\n", frontendDistDir)
	}

	frontendServer := http.FileServer(http.Dir(frontendDistDir))
	mux.Handle("GET /", frontendServer)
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
