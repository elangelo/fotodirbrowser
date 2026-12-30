package scan

import "sync/atomic"

// Status holds live counters. The scanner adds to them while the web server
// reads them, so they are atomic: safe to use from several goroutines at once.
type Status struct {
	Running atomic.Bool
	Folders atomic.Int64
	Files   atomic.Int64
	New     atomic.Int64
	Moved   atomic.Int64
	Changed atomic.Int64
	Missing atomic.Int64
	Removed atomic.Int64
	Errors  atomic.Int64
}

// StatusSnapshot is a plain copy of Status at one moment, ready for JSON.
type StatusSnapshot struct {
	Running bool  `json:"running"`
	Folders int64 `json:"folders"`
	Files   int64 `json:"files"`
	New     int64 `json:"new"`
	Moved   int64 `json:"moved"`
	Changed int64 `json:"changed"`
	Missing int64 `json:"missing"`
	Removed int64 `json:"removed"`
	Errors  int64 `json:"errors"`
}

// Snapshot reads every counter.
func (s *Status) Snapshot() StatusSnapshot {
	return StatusSnapshot{
		Running: s.Running.Load(),
		Folders: s.Folders.Load(),
		Files:   s.Files.Load(),
		New:     s.New.Load(),
		Moved:   s.Moved.Load(),
		Changed: s.Changed.Load(),
		Missing: s.Missing.Load(),
		Removed: s.Removed.Load(),
		Errors:  s.Errors.Load(),
	}
}

// reset sets every counter back to zero, before a new scan.
func (s *Status) reset() {
	for _, c := range []*atomic.Int64{&s.Folders, &s.Files, &s.New, &s.Moved, &s.Changed, &s.Missing, &s.Removed, &s.Errors} {
		c.Store(0)
	}
}
