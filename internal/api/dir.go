package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"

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
	Type   string   `json:"type"` // always "folder"
	Name   string   `json:"name"`
	Path   string   `json:"path"`
	Tags   []string `json:"tags"`
	Hidden bool     `json:"hidden,omitempty"`
}

type mediaJSON struct {
	ID       int64    `json:"id"`
	Type     string   `json:"type"` // "image" or "video"
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
	TakenAt  int64    `json:"takenAt"` // wall-clock Unix seconds
	Size     int64    `json:"size"`
	Duration float64  `json:"duration,omitempty"` // left out for images
	Thumb    string   `json:"thumb"`
	Preview  string   `json:"preview,omitempty"` // images only
	Hidden   bool     `json:"hidden,omitempty"`
	Favorite bool     `json:"favorite"`
	Tags     []string `json:"tags"`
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
		Hidden:   m.Hidden,
		Thumb:    fmt.Sprintf("/api/thumb/%d/thumb?v=%d", m.ID, m.MTime),
		Favorite: m.Favorite,
	}
	if m.Kind == "image" {
		j.Preview = fmt.Sprintf("/api/thumb/%d/preview?v=%d", m.ID, m.MTime)
	}
	return j
}

// orEmpty returns list, or an empty list instead of nil, so JSON gets [] and not null.
func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// dir handles GET /api/dir?path=/2020/2020-01-01&sort=taken|name
func (a *API) dir(w http.ResponseWriter, r *http.Request) error {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") {
		return badRequest("path must start with /")
	}
	p = path.Clean(p) // "/2020/../etc" becomes "/etc": then it's simply not in the database

	var byName bool
	switch r.URL.Query().Get("sort") {
	case "", "taken":
	case "name":
		byName = true
	default:
		return badRequest("sort must be taken or name")
	}

	withHidden := r.URL.Query().Get("hidden") == "1"       // "show hidden" is switched on
	onlyFavorites := r.URL.Query().Get("favorites") == "1" // "favorites only" is switched on

	// Pick up changes on disk first. If that fails, still show what we have.
	if err := a.scanner.EnsureFresh(r.Context(), p); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Warn("refresh folder", "path", p, "err", err)
	}

	folder, err := a.store.FolderByPath(r.Context(), p)
	if err != nil {
		return err
	}
	if folder.MissingSince != nil {
		return fmt.Errorf("folder %q is gone: %w", p, store.ErrNotFound)
	}

	folderTags, err := a.store.FolderTags(r.Context(), folder.ID)
	if err != nil {
		return err
	}
	mediaTags, err := a.store.MediaTags(r.Context(), folder.ID)
	if err != nil {
		return err
	}

	resp := dirResponse{
		Path:        p,
		Name:        folder.Name,
		Breadcrumbs: breadcrumbs(p),
		Tags:        orEmpty(folderTags[folder.ID]),
		Folders:     []folderJSON{},
		Media:       []mediaJSON{},
	}

	if folder.ParentID != nil {
		siblings, err := a.store.VisibleChildFolders(r.Context(), *folder.ParentID, withHidden)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(siblings, func(f store.Folder) bool { return f.ID == folder.ID })
		if i > 0 {
			resp.Prev = siblings[i-1].Path
		}
		if i >= 0 && i < len(siblings)-1 {
			resp.Next = siblings[i+1].Path
		}
	}

	children, err := a.store.VisibleChildFolders(r.Context(), folder.ID, withHidden)
	if err != nil {
		return err
	}
	for _, c := range children {
		resp.Folders = append(resp.Folders,
			folderJSON{Type: "folder", Name: c.Name, Path: c.Path, Tags: orEmpty(folderTags[c.ID]), Hidden: c.Hidden})
	}

	list, err := a.store.VisibleMedia(r.Context(), folder.ID, byName, withHidden)
	if err != nil {
		return err
	}
	for _, m := range list {
		if onlyFavorites && !m.Favorite {
			continue
		}
		j := toMediaJSON(m)
		j.Tags = orEmpty(mediaTags[m.ID])
		resp.Media = append(resp.Media, j)
	}

	writeJSON(w, http.StatusOK, resp)
	return nil
}
