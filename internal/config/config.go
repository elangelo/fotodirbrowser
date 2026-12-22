package config

import (
	"errors"
	"fmt" // Formatted I/O (like Console.WriteLine)
	"os"
	"path/filepath"
)

type Config struct {
	MediaDir string // where the photos are
	Addr     string // where the server listens, e.g., ":3000"
	Dev      bool   // whether to run in development mode
}

func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr: ":3000", // default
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
	return cfg, nil
}
