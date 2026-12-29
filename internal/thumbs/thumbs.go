// Package thumbs makes thumbnails and previews, and keeps them on disk.
package thumbs

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/flight"
)

// Size says which picture to make.
type Size string

const (
	Thumb   Size = "thumb"   // 600 px tall; images and videos
	Preview Size = "preview" // at most 2048 px on the long edge; images only
)

// Source is the file a thumbnail is made from.
type Source struct {
	RelPath string // "/2020/a.jpg": for the cache key and log messages
	AbsPath string // the real path on disk, for the tools
	Kind    string // "image" or "video"
	Size    int64  // file size in bytes
	MTime   int64  // file mtime, Unix seconds
}

// Key identifies one version of one file. A changed file gets a new key.
func Key(src Source) string {
	sum := sha1.Sum(fmt.Appendf(nil, "%s|%d|%d", src.RelPath, src.Size, src.MTime))
	return hex.EncodeToString(sum[:])
}

// GenerateFunc writes a JPEG of src at the given size to dst.
// The real one runs vipsthumbnail or ffmpeg; tests use a fake.
type GenerateFunc func(ctx context.Context, src Source, size Size, dst string) error

// Cache keeps thumbnails in a directory and makes missing ones on request.
type Cache struct {
	dir      string
	generate GenerateFunc
	sem      chan struct{}        // limits how many are made at the same time
	inflight flight.Group[string] // one generation per picture at a time
	queue    chan Source          // files to make a thumbnail for in the background
}

// New creates a Cache in dir that makes at most workers pictures at the same time.
func New(dir string, workers int) *Cache {
	return &Cache{
		dir:      dir,
		generate: Generate,
		sem:      make(chan struct{}, workers),
		queue:    make(chan Source, 1000),
	}
}

// Get returns the path of the picture, making it first if needed, and an ETag for it.
func (c *Cache) Get(ctx context.Context, src Source, size Size) (path, etag string, err error) {
	key := Key(src)
	path = filepath.Join(c.dir, string(size), key[:2], key+".jpg")
	if _, err := os.Stat(path); err == nil {
		return path, key, nil // made earlier
	}

	err = c.inflight.Do(ctx, path, func(ctx context.Context) error {
		if _, err := os.Stat(path); err == nil {
			return nil // another request made it while we waited for our turn
		}
		c.sem <- struct{}{}        // take a slot; waits while all are taken
		defer func() { <-c.sem }() // give it back

		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		return c.write(ctx, src, size, path)
	})
	return path, key, err
}

// write generates into a temporary file next to path, then renames it into place,
// so nobody ever sees a half-written picture.
func (c *Cache) write(ctx context.Context, src Source, size Size, path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*.jpg")
	if err != nil {
		return err
	}
	tmp.Close() // the tool writes the file; we only needed a unique name

	if err := c.generate(ctx, src, size, tmp.Name()); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("thumbnail of %s: %w", src.RelPath, err)
	}
	return os.Rename(tmp.Name(), path)
}

// Warm asks for a thumbnail to be made in the background. It never blocks:
// when the queue is full the file is skipped, and its thumbnail is made
// when someone first looks at it.
func (c *Cache) Warm(relPath, absPath, kind string, size, mtime int64) {
	src := Source{RelPath: relPath, AbsPath: absPath, Kind: kind, Size: size, MTime: mtime}
	select {
	case c.queue <- src:
	default: // queue full: skip
	}
}

// RunWarmer makes the queued thumbnails, one at a time, until ctx is cancelled.
func (c *Cache) RunWarmer(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case src := <-c.queue:
			if _, _, err := c.Get(ctx, src, Thumb); err != nil && ctx.Err() == nil {
				slog.Warn("warm thumbnail", "path", src.RelPath, "err", err)
			}
		}
	}
}
