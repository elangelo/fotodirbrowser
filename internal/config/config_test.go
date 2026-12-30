package config

import (
	"testing"
	"time"
)

func TestLoadNeedsMediaDir(t *testing.T) {
	getenv := func(name string) string { return "" } // a fake: every variable is empty

	_, err := Load(getenv)

	if err == nil {
		t.Fatal("expected an error when MEDIA_DIR is empty, got nil")
	}
}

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

	if cfg.Addr != ":3000" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":3000")
	}

	if cfg.MediaDir != dir {
		t.Errorf("MediaDir = %q, want %q", cfg.MediaDir, dir)
	}
}

func TestLoadDev(t *testing.T) {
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
	if cfg.Dev != false {
		t.Errorf("Dev = %v, want %v", cfg.Dev, false)
	}
}

func TestLoadScanInterval(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"MEDIA_DIR": dir, "SCAN_INTERVAL": "30m"}

	cfg, err := Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ScanInterval != 30*time.Minute {
		t.Errorf("ScanInterval = %v, want %v", cfg.ScanInterval, 30*time.Minute)
	}

	env["SCAN_INTERVAL"] = "soon"
	if _, err := Load(func(name string) string { return env[name] }); err == nil {
		t.Error("expected an error for SCAN_INTERVAL=soon")
	}
}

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
