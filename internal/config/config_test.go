package config

import "testing"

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
