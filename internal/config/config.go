package config

import (
	"errors"
	"fmt" // Formatted I/O (like Console.WriteLine)
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

type Config struct {
	MediaDir     string        // where the photos are
	Addr         string        // where the server listens, e.g., ":3000"
	Dev          bool          // whether to run in development mode
	DataDir      string        // where the database lives, e.g. "data"
	ScanInterval time.Duration //time between full scans; 0 = only at startup
	ThumbWorkers int           // how many thumbnails to make at the same time
}

func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:         ":3000",       // default
		DataDir:      "data",        // default
		ScanInterval: 6 * time.Hour, // default
		ThumbWorkers: runtime.NumCPU(),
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
		return Config{}, fmt.Errorf("MEDIA_DIR %q: %w", abs, err)
	}
	if !info.IsDir() {
		return Config{}, fmt.Errorf("MEDIA_DIR %q is not a directory", abs)
	}
	cfg.MediaDir = abs

	if addr := getenv("ADDR"); addr != "" {
		cfg.Addr = addr
	}
	cfg.Dev = getenv("DEV") == "1"

	if dataDir := getenv("DATA_DIR"); dataDir != "" {
		cfg.DataDir = dataDir
	}

	if scanInterval := getenv("SCAN_INTERVAL"); scanInterval != "" {
		d, err := time.ParseDuration(scanInterval)
		if err != nil {
			return Config{}, fmt.Errorf("SCAN_INTERVAL %q: %w", scanInterval, err)
		}
		cfg.ScanInterval = d
	}

	if workers := getenv("THUMB_WORKERS"); workers != "" {
		n, err := strconv.Atoi(workers)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("THUMB_WORKERS must be a number of at least 1, got %q", workers)
		}
		cfg.ThumbWorkers = n
	}

	return cfg, nil
}
