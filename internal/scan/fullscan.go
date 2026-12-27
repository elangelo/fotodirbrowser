package scan

import (
	"context"
	"log/slog"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// ScanTree reconciles folder p and every folder below it.
func (s *Scanner) ScanTree(ctx context.Context, p string) error {
	if err := ctx.Err(); err != nil {
		return err // cancelled, e.g. Ctrl-C
	}
	if err := s.ReconcileFolder(ctx, p); err != nil {
		return err
	}
	folder, err := s.store.FolderByPath(ctx, p)
	if err != nil {
		return err
	}
	children, err := s.store.ChildFolders(ctx, folder.ID)
	if err != nil {
		return err
	}
	for _, c := range children {
		if err := s.ScanTree(ctx, c.Path); err != nil {
			return err
		}
	}
	return nil
}

// FullScan reconciles the whole tree, then deletes what is still missing.
// Moves are resolved by then, whatever order the folders were visited in.
func (s *Scanner) FullScan(ctx context.Context) error {
	s.Status.reset()
	s.Status.Running.Store(true)
	defer s.Status.Running.Store(false)
	start := time.Now()

	if err := s.ScanTree(ctx, "/"); err != nil {
		return err // incomplete: don't delete anything
	}

	err := s.store.WithTx(ctx, func(tx *store.Tx) error {
		removed, err := tx.DeleteMissing(ctx, time.Now().Unix())
		s.Status.Removed.Store(removed)
		return err
	})
	if err != nil {
		return err
	}

	st := s.Status.Snapshot()
	slog.Info("scan done", "folders", st.Folders, "files", st.Files, "new", st.New,
		"moved", st.Moved, "changed", st.Changed, "removed", st.Removed,
		"errors", st.Errors, "took", time.Since(start).Round(time.Millisecond))
	return nil
}

func (s *Scanner) Run(ctx context.Context, every time.Duration) {
	if err := s.FullScan(ctx); err != nil && ctx.Err() == nil {
		slog.Error("scan failed", "err", err)
	}
	if every == 0 {
		return
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.FullScan(ctx); err != nil && ctx.Err() == nil {
				slog.Error("scan failed", "err", err)
			}
		}
	}
}
