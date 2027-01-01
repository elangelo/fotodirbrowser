// Package scan keeps the database in step with the files on disk.
package scan

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/flight"
	"github.com/elangelo/fotodirbrowser/internal/media"
	"github.com/elangelo/fotodirbrowser/internal/store"
)

type Warmer interface {
	Warm(relPath, absPath, kind string, size, mtime int64)
}

// ProbeFunc reads one file's metadata. Tests replace it with a fake.
type ProbeFunc func(ctx context.Context, path string) (media.Info, error)

// Scanner compares the media directory with the database and fixes the differences.
type Scanner struct {
	mediaDir string
	root     *os.Root
	store    *store.Store
	probe    ProbeFunc
	folders  flight.Group[string] // one reconcile per folder at a time
	workers  int                  // how many files to probe at the same time

	Reextract bool   // probe every file, even unchanged ones
	Status    Status // live progress counters
	Warmer    Warmer //optional: told about new and changed files
}

// New creates a Scanner for mediaDir. Call Close when done.
func New(mediaDir string, st *store.Store) (*Scanner, error) {
	root, err := os.OpenRoot(mediaDir)
	if err != nil {
		return nil, err
	}
	s := &Scanner{
		mediaDir: mediaDir,
		root:     root,
		store:    st,
		workers:  runtime.NumCPU(),
	}
	s.probe = func(ctx context.Context, p string) (media.Info, error) {
		return media.Probe(ctx, p, time.Local)
	}
	return s, nil
}

// Close releases the media directory.
func (s *Scanner) Close() error {
	return s.root.Close()
}

// rel turns a database path like "/2020/a.jpg" into a name os.Root accepts:
// "2020/a.jpg". The root "/" becomes ".".
func rel(p string) string {
	r := strings.TrimPrefix(p, "/")
	if r == "" {
		return "."
	}
	return r
}

// skip says whether a directory entry should be ignored.
func skip(name string) bool {
	return strings.HasPrefix(name, ".") || name == "@eaDir"
}

// job is one media file on disk that needs a database write.
type job struct {
	path        string // database path, e.g. "/2020/a.jpg"
	name        string
	size, mtime int64
	fingerprint string
	row         *store.Media // existing row to update, or nil
	moveFrom    *store.Media // row to re-point here (a moved or renamed file), or nil
	needProbe   bool
	info        media.Info // filled in by probeAll
	probeErr    error
}

// fingerprint opens a file inside the media directory and fingerprints it.
func (s *Scanner) fingerprint(p string, size int64) (string, error) {
	f, err := s.root.Open(rel(p))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return Fingerprint(f, size)
}

// write stores one job in the database.
func (s *Scanner) write(ctx context.Context, tx *store.Tx, folderID int64, j job) error {
	if j.moveFrom != nil {
		return tx.MoveMedia(ctx, j.moveFrom.ID, folderID, j.name, j.mtime)
	}

	var m store.Media
	if j.row != nil {
		m = *j.row // start from what we had
	} else {
		m = store.Media{FolderID: folderID, Name: j.name}
	}

	if j.needProbe {
		if j.probeErr != nil {
			slog.Warn("probe failed", "path", j.path, "err", j.probeErr)
			s.Status.Errors.Add(1)
		}
		m.Size, m.MTime, m.Fingerprint = j.size, j.mtime, j.fingerprint
		fill(&m, j.info, j.name)
	}

	if j.row != nil {
		return tx.UpdateMedia(ctx, &m)
	}
	return tx.InsertMedia(ctx, &m)
}

// fill copies what Probe found into a media row.
func fill(m *store.Media, info media.Info, name string) {
	m.Kind = media.Kind(name)
	m.Width, m.Height, m.Orientation = info.Width, info.Height, info.Orientation
	m.Duration, m.Camera = info.Duration, info.Camera
	if info.TakenAt.IsZero() {
		// No date inside the file: use the file's own time, as wall clock.
		m.TakenAt = media.WallClock(time.Unix(m.MTime, 0), time.Local).Unix()
	} else {
		m.TakenAt = info.TakenAt.Unix()
	}
}

func mediaIDs(list []store.Media) []int64 {
	var ids []int64
	for _, m := range list {
		ids = append(ids, m.ID)
	}
	return ids
}

func folderIDs(list []store.Folder) []int64 {
	var ids []int64
	for _, f := range list {
		ids = append(ids, f.ID)
	}
	return ids
}

// probeAll fills in info for every job that needs probing,
// at most s.workers at the same time.
func (s *Scanner) probeAll(ctx context.Context, jobs []job) {
	sem := make(chan struct{}, s.workers)
	var wg sync.WaitGroup
	for i := range jobs {
		if !jobs[i].needProbe {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}        // take a slot; waits while all slots are taken
			defer func() { <-sem }() // give the slot back
			j := &jobs[i]            // each goroutine writes only its own job: no race
			j.info, j.probeErr = s.probe(ctx, filepath.Join(s.mediaDir, rel(j.path)))
		})
	}
	wg.Wait()
}

// ReconcileFolder brings one folder (not its subfolders) in line with the disk.
// Callers asking for the same folder at the same time share one run.
func (s *Scanner) ReconcileFolder(ctx context.Context, p string) error {
	return s.folders.Do(ctx, p, func(ctx context.Context) error {
		return s.reconcile(ctx, p)
	})
}

func (s *Scanner) reconcile(ctx context.Context, p string) error {
	folder, err := s.store.FolderByPath(ctx, p)
	if errors.Is(err, store.ErrNotFound) && p != "/" {
		// The parent hasn't been scanned yet: do that first, it creates our row.
		if err := s.ReconcileFolder(ctx, path.Dir(p)); err != nil {
			return err
		}
		folder, err = s.store.FolderByPath(ctx, p)
	}
	if err != nil {
		return err
	}
	s.Status.Folders.Add(1)

	now := time.Now().Unix()
	rows, err := s.store.MediaInFolder(ctx, folder.ID)
	if err != nil {
		return err
	}
	children, err := s.store.ChildFolders(ctx, folder.ID)
	if err != nil {
		return err
	}

	dirInfo, err := s.root.Stat(rel(p))
	if errors.Is(err, fs.ErrNotExist) {
		// The whole directory is gone: mark it, its files and its subfolders missing.
		return s.store.WithTx(ctx, func(tx *store.Tx) error {
			if err := tx.SetMissing(ctx, "folders", []int64{folder.ID}, now); err != nil {
				return err
			}
			if err := tx.SetMissing(ctx, "media", mediaIDs(rows), now); err != nil {
				return err
			}
			return tx.SetMissing(ctx, "folders", folderIDs(children), now)
		})
	}
	if err != nil {
		return err
	}

	entries, err := fs.ReadDir(s.root.FS(), rel(p))
	if err != nil {
		return err
	}

	// Index the database rows by name. Whatever is left at the end isn't on disk.
	byName := make(map[string]store.Media, len(rows))
	for _, m := range rows {
		byName[m.Name] = m
	}
	childByName := make(map[string]store.Folder, len(children))
	for _, c := range children {
		childByName[c.Name] = c
	}

	var jobs []job
	var subdirs []string
	claimed := make(map[int64]bool) // rows already re-pointed in this run

	for _, entry := range entries {
		name := entry.Name()
		if skip(name) {
			continue
		}
		if entry.IsDir() {
			subdirs = append(subdirs, name)
			delete(childByName, name)
			continue
		}
		if media.Kind(name) == "" {
			continue
		}
		s.Status.Files.Add(1)

		info, err := entry.Info()
		if err != nil {
			return err
		}
		j := job{path: path.Join(p, name), name: name, size: info.Size(), mtime: info.ModTime().Unix()}

		row, ok := byName[name]
		delete(byName, name)
		if ok {
			unchanged := row.Size == j.size && row.MTime == j.mtime
			if unchanged && row.MissingSince == nil && !s.Reextract {
				continue // nothing to do
			}
			j.row = &row
			if unchanged && !s.Reextract {
				// It came back after being marked missing: just clear the mark.
				jobs = append(jobs, j)
				continue
			}
			s.Status.Changed.Add(1)
		}

		j.fingerprint, err = s.fingerprint(j.path, j.size)
		if err != nil {
			return err
		}

		if j.row == nil {
			// A new name in this folder. Is it a file we already know, moved here?
			candidates, err := s.store.FindByFingerprint(ctx, j.size, j.fingerprint)
			if err != nil {
				return err
			}
			for _, c := range candidates {
				if claimed[c.ID] {
					continue
				}
				if _, err := s.root.Stat(rel(c.Path)); errors.Is(err, fs.ErrNotExist) {
					j.moveFrom = &c
					claimed[c.ID] = true
					if c.FolderID == folder.ID {
						delete(byName, c.Name) // renamed in this folder: the old name isn't missing
					}
					break
				}
			}
			if j.moveFrom != nil {
				s.Status.Moved.Add(1)
			} else {
				s.Status.New.Add(1)
			}
		}

		j.needProbe = j.moveFrom == nil
		jobs = append(jobs, j)
	}

	s.probeAll(ctx, jobs)

	// The first time we see this folder, import the tag files of the old versions.
	var oldTags []string
	if folder.MTime == 0 {
		oldTags = s.legacyTags(p)
	}

	// All slow work is done. Now write everything in one short transaction.
	err = s.store.WithTx(ctx, func(tx *store.Tx) error {
		newVisible := false

		for _, tag := range oldTags {
			if err := tx.AddFolderTag(ctx, folder.ID, tag); err != nil {
				return err
			}
		}

		for _, j := range jobs {
			if err := s.write(ctx, tx, folder.ID, j); err != nil {
				return err
			}
			if j.row == nil && (j.moveFrom == nil || !j.moveFrom.Hidden) {
				newVisible = true
			}
		}
		if newVisible {
			// A new photo in a hidden folder must show up: unhide the folder and the ones above it.
			if err := tx.UnhideFolders(ctx, folder.ID); err != nil {
				return err
			}
		}

		var gone []int64
		for _, m := range byName {
			gone = append(gone, m.ID)
		}
		s.Status.Missing.Add(int64(len(gone)))
		if err := tx.SetMissing(ctx, "media", gone, now); err != nil {
			return err
		}

		for _, name := range subdirs {
			child := store.Folder{ParentID: &folder.ID, Path: path.Join(p, name), Name: name}
			if err := tx.UpsertFolder(ctx, &child); err != nil {
				return err
			}
		}
		var goneFolders []int64
		for _, c := range childByName {
			goneFolders = append(goneFolders, c.ID)
		}
		if err := tx.SetMissing(ctx, "folders", goneFolders, now); err != nil {
			return err
		}

		// Last: only now does this folder count as up to date.
		return tx.SetFolderMTime(ctx, folder.ID, dirInfo.ModTime().Unix())
	})
	if err != nil {
		return err
	}
	if s.Warmer != nil {
		for _, j := range jobs {
			if j.needProbe {
				s.Warmer.Warm(j.path, filepath.Join(s.mediaDir, rel(j.path)), media.Kind(j.name), j.size, j.mtime)
			}
		}
	}
	return nil
}

// EnsureFresh reconciles folder p only if its directory changed on disk since
// the last time. That's cheap enough to do before every page view.
// shortcut: mtimes are whole seconds, so a change in the same second as the
// last reconcile waits for the next full scan; store nanoseconds if that bites.
func (s *Scanner) EnsureFresh(ctx context.Context, p string) error {
	folder, err := s.store.FolderByPath(ctx, p)
	if err != nil {
		return err
	}
	info, err := s.root.Stat(rel(p))
	if err == nil && info.ModTime().Unix() == folder.MTime {
		return nil // unchanged since the last reconcile
	}
	return s.ReconcileFolder(ctx, p) // changed, or gone: let reconcile sort it out
}
