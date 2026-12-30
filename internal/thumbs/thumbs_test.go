package thumbs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var src = Source{RelPath: "/2020/a.jpg", AbsPath: "/nowhere/a.jpg", Kind: "image", Size: 100, MTime: 1}

// fakeCache returns a Cache whose generator writes a few bytes and counts its calls.
func fakeCache(t *testing.T, workers int, delay time.Duration) (*Cache, *atomic.Int32) {
	t.Helper()
	c := New(t.TempDir(), workers)
	var calls atomic.Int32
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		calls.Add(1)
		time.Sleep(delay)
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}
	return c, &calls
}

func TestGetTwiceGeneratesOnce(t *testing.T) {
	c, calls := fakeCache(t, 2, 0)

	p1, etag, err := c.Get(t.Context(), src, Thumb)
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err := c.Get(t.Context(), src, Thumb)
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 || etag != Key(src) {
		t.Errorf("paths %q and %q, etag %q", p1, p2, etag)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("generator ran %d times, want 1", got)
	}
}

func TestConcurrentGetGeneratesOnce(t *testing.T) {
	c, calls := fakeCache(t, 4, 50*time.Millisecond)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if _, _, err := c.Get(t.Context(), src, Thumb); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Errorf("generator ran %d times, want 1", got)
	}
}

func TestErrorLeavesNothingBehind(t *testing.T) {
	c, _ := fakeCache(t, 1, 0)
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		os.WriteFile(dst, []byte("half"), 0o644) // a tool that fails halfway
		return errors.New("broken file")
	}
	if _, _, err := c.Get(t.Context(), src, Thumb); err == nil {
		t.Fatal("expected an error")
	}
	var files []string
	filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Errorf("left behind: %v", files)
	}

	// The next call tries again.
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}
	if _, _, err := c.Get(t.Context(), src, Thumb); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestWorkersLimit(t *testing.T) {
	c := New(t.TempDir(), 2)
	var mu sync.Mutex
	running, most := 0, 0 // how many run now, and the highest number seen
	c.generate = func(ctx context.Context, src Source, size Size, dst string) error {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()

		time.Sleep(20 * time.Millisecond)

		mu.Lock()
		running--
		mu.Unlock()
		return os.WriteFile(dst, []byte("jpeg"), 0o644)
	}

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			s := src
			s.MTime = int64(i) // 10 different files
			if _, _, err := c.Get(t.Context(), s, Thumb); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if most > 2 {
		t.Errorf("%d ran at the same time, want at most 2", most)
	}
}
