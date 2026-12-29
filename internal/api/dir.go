package api

import (
	"fmt"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// dirResponse is what GET /api/dir returns.
type dirResponse struct {
	Path        string       `json:"path"`
	Name        string       `json:"name"`
	Breadcrumbs []Crumb      `json:"breadcrumbs"`
	Prev        string       `json:"prev,omitempty"` // left out when there's no previous folder
	Next        string       `json:"next,omitempty"`
	Tags        []string     `json:"tags"`
	Folders     []folderJSON `json:"folders"`
	Media       []mediaJSON  `json:"media"`
}

type folderJSON struct {
	Type string   `json:"type"` // always "folder"
	Name string   `json:"name"`
	Path string   `json:"path"`
	Tags []string `json:"tags"`
}

type mediaJSON struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"` // "image" or "video"
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	TakenAt  int64   `json:"takenAt"` // wall-clock Unix seconds
	Size     int64   `json:"size"`
	Duration float64 `json:"duration,omitempty"` // left out for images
	Thumb    string  `json:"thumb"`
	Preview  string  `json:"preview,omitempty"` // images only
}

// toMediaJSON turns a database row into what the browser gets. The ?v= in the
// thumbnail URLs changes whenever the file does, so browsers may cache them forever.
func toMediaJSON(m store.Media) mediaJSON {
	j := mediaJSON{
		ID:       m.ID,
		Type:     m.Kind,
		Name:     m.Name,
		Path:     m.Path,
		Width:    m.Width,
		Height:   m.Height,
		TakenAt:  m.TakenAt,
		Size:     m.Size,
		Duration: m.Duration,
		Thumb:    fmt.Sprintf("/api/thumb/%d/thumb?v=%d", m.ID, m.MTime),
	}
	if m.Kind == "image" {
		j.Preview = fmt.Sprintf("/api/thumb/%d/preview?v=%d", m.ID, m.MTime)
	}
	return j
}
