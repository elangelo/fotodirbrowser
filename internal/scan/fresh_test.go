package scan

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
