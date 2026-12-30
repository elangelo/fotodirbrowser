package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/thumbs"
)

// thumb handles GET /api/thumb/{id}/{size}, where size is thumb or preview.
func (a *API) thumb(w http.ResponseWriter, r *http.Request) error {
	m, err := a.mediaFromRequest(r)
	if err != nil {
		return err
	}
	size := thumbs.Size(r.PathValue("size"))
	if size != thumbs.Thumb && size != thumbs.Preview {
		return badRequest("size must be thumb or preview")
	}
	if size == thumbs.Preview && m.Kind != "image" {
		return badRequest("only images have a preview")
	}

	src := thumbs.Source{
		RelPath: m.Path,
		AbsPath: filepath.Join(a.mediaDir, strings.TrimPrefix(m.Path, "/")),
		Kind:    m.Kind,
		Size:    m.Size,
		MTime:   m.MTime,
	}
	path, etag, err := a.thumbs.Get(r.Context(), src, size)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("ETag", `"`+etag+`"`)
	// Safe to keep forever: a changed file gets a new ?v= in its URL.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, f) // answers If-None-Match with 304 by itself
	return nil
}
