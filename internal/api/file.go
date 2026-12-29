package api

import (
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// mediaFromRequest reads {id} from the URL and looks up that media row.
func (a *API) mediaFromRequest(r *http.Request) (store.Media, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return store.Media{}, badRequest("id must be a number")
	}
	return a.store.MediaByID(r.Context(), id)
}

// file handles GET /api/file/{id}: the original photo or video.
// ?download=1 makes the browser save it instead of showing it.
func (a *API) file(w http.ResponseWriter, r *http.Request) error {
	m, err := a.mediaFromRequest(r)
	if err != nil {
		return err
	}
	f, err := a.root.Open(strings.TrimPrefix(m.Path, "/")) // os.Root wants "2020/a.jpg"
	if err != nil {
		return err
	}
	defer f.Close()

	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition",
			mime.FormatMediaType("attachment", map[string]string{"filename": m.Name}))
	}
	// Range requests (video seeking), If-Modified-Since and HEAD, all handled here.
	http.ServeContent(w, r, m.Name, time.Unix(m.MTime, 0), f)
	return nil
}
