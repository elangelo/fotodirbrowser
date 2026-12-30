package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/media"
	"github.com/elangelo/fotodirbrowser/internal/store"
)

// testScanner is a Scanner on an empty temp media dir, with a fake probe
// that only counts how often it's called.
type testScanner struct {
	*Scanner
	dir    string
	st     *store.Store
	probes atomic.Int32
}

func newTestScanner(t *testing.T) *testScanner {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	dir := t.TempDir()
	sc, err := New(dir, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })

	ts := &testScanner{Scanner: sc, dir: dir, st: st}
	sc.probe = func(ctx context.Context, path string) (media.Info, error) {
		ts.probes.Add(1)
		return media.Info{Kind: media.Kind(path), Width: 4, Height: 3, Orientation: 1}, nil
	}
	return ts
}

// writeFile creates a file (and its folders) below the media dir.
func (ts *testScanner) writeFile(t *testing.T, name, data string) {
	t.Helper()
	p := filepath.Join(ts.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// scan runs a full scan and fails the test on error.
func (ts *testScanner) scan(t *testing.T) {
	t.Helper()
	if err := ts.FullScan(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// media returns the rows in folder p, keyed by name.
func (ts *testScanner) media(t *testing.T, p string) map[string]store.Media {
	t.Helper()
	f, err := ts.st.FolderByPath(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	list, err := ts.st.MediaInFolder(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]store.Media{}
	for _, m := range list {
		byName[m.Name] = m
	}
	return byName
}

func TestNewFilesAreInserted(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.writeFile(t, "2020/b.mp4", "video b")
	ts.writeFile(t, "2020/notes.txt", "not media")

	ts.scan(t)

	got := ts.media(t, "/2020")
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2: %v", len(got), got)
	}
	if got["b.mp4"].Kind != "video" {
		t.Errorf("b.mp4 kind = %q, want video", got["b.mp4"].Kind)
	}
	if n := ts.probes.Load(); n != 2 {
		t.Errorf("probed %d times, want 2", n)
	}
}

func TestSecondScanChangesNothing(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	ts.probes.Store(0)

	ts.scan(t)

	if n := ts.probes.Load(); n != 0 {
		t.Errorf("second scan probed %d times, want 0", n)
	}
	st := ts.Status.Snapshot()
	if st.New+st.Moved+st.Changed+st.Missing+st.Removed != 0 {
		t.Errorf("second scan reported changes: %+v", st)
	}
}

func TestChangedFileIsProbedAgain(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "photo a")
	ts.scan(t)
	ts.probes.Store(0)

	ts.writeFile(t, "a.jpg", "photo a, edited")
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(ts.dir, "a.jpg"), later, later)
	ts.scan(t)

	if n := ts.probes.Load(); n != 1 {
		t.Errorf("probed %d times, want 1", n)
	}
	if got := ts.media(t, "/")["a.jpg"].Size; got != int64(len("photo a, edited")) {
		t.Errorf("size = %d, want the new size", got)
	}
}

func TestRenameKeepsID(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020")["a.jpg"].ID

	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/renamed.jpg"))
	ts.scan(t)

	got := ts.media(t, "/2020")
	if len(got) != 1 || got["renamed.jpg"].ID != before {
		t.Errorf("after rename: %v, want only renamed.jpg with id %d", got, before)
	}
}

func TestMoveToOtherFolderKeepsID(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020")["a.jpg"].ID

	os.MkdirAll(filepath.Join(ts.dir, "2021"), 0o755)
	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2021/a.jpg"))
	ts.scan(t)

	if got := ts.media(t, "/2021")["a.jpg"].ID; got != before {
		t.Errorf("id in /2021 = %d, want %d", got, before)
	}
	if got := ts.media(t, "/2020"); len(got) != 0 {
		t.Errorf("/2020 still has %v", got)
	}
}

func TestRenamedFolderKeepsIDs(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/day/a.jpg", "photo a")
	ts.scan(t)
	before := ts.media(t, "/2020/day")["a.jpg"].ID

	os.Rename(filepath.Join(ts.dir, "2020/day"), filepath.Join(ts.dir, "2020/a-day-out"))
	ts.scan(t)

	if got := ts.media(t, "/2020/a-day-out")["a.jpg"].ID; got != before {
		t.Errorf("id = %d, want %d", got, before)
	}
	if _, err := ts.st.FolderByPath(t.Context(), "/2020/day"); err == nil {
		t.Error("old folder row still exists")
	}
	if st := ts.Status.Snapshot(); st.Moved != 1 || st.Removed != 0 {
		t.Errorf("status %+v, want moved=1 removed=0", st)
	}
}

func TestCopyGetsSecondRow(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "same bytes")
	ts.scan(t)
	ts.writeFile(t, "copy.jpg", "same bytes")
	ts.scan(t)

	got := ts.media(t, "/")
	if len(got) != 2 || got["a.jpg"].ID == got["copy.jpg"].ID {
		t.Errorf("got %v, want two different rows", got)
	}
}

func TestDeletedFileIsMarkedMissing(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "a.jpg", "photo a")
	ts.scan(t)

	os.Remove(filepath.Join(ts.dir, "a.jpg"))
	if err := ts.ReconcileFolder(t.Context(), "/"); err != nil {
		t.Fatal(err)
	}
	if m := ts.media(t, "/")["a.jpg"]; m.MissingSince == nil {
		t.Errorf("after reconcile: %+v, want missing_since set", m)
	}

	ts.scan(t) // a full scan deletes what is still missing
	if got := ts.media(t, "/"); len(got) != 0 {
		t.Errorf("after full scan: %v, want no rows", got)
	}
}

func TestJunkIsIgnored(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, ".a.jpg.partial", "rsync temp file")
	ts.writeFile(t, ".hidden/a.jpg", "hidden folder")
	ts.writeFile(t, "@eaDir/a.jpg", "Synology thumbnails")
	ts.scan(t)

	if n := ts.probes.Load(); n != 0 {
		t.Errorf("probed %d times, want 0", n)
	}
	if _, err := ts.st.FolderByPath(t.Context(), "/@eaDir"); err == nil {
		t.Error("@eaDir got a folder row")
	}
}

func TestManyFilesAreProbedInParallel(t *testing.T) {
	ts := newTestScanner(t)
	ts.workers = 8
	for i := 0; i < 200; i++ {
		ts.writeFile(t, filepath.Join("big", fmt.Sprintf("%03d.jpg", i)), fmt.Sprint(i))
	}
	slow := ts.probe
	ts.probe = func(ctx context.Context, path string) (media.Info, error) {
		time.Sleep(10 * time.Millisecond)
		return slow(ctx, path)
	}

	start := time.Now()
	ts.scan(t)

	// One by one this takes 200 × 10 ms = 2 s; 8 at a time about 0.25 s.
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("scan took %v, want well under 2s", took)
	}
}
