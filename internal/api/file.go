package api

import (
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// mediaFromRequest reads {id} from the URL and looks up that media row.
func (a *API) mediaFromRequest(r *http.Request) (store.Media, error) {
	id, err := idFromRequest(r)
	if err != nil {
		return store.Media{}, err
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
		if cd := contentDisposition(m.Name); cd != "" {
			w.Header().Set("Content-Disposition", cd)
		}
	}
	// Range requests (video seeking), If-Modified-Since and HEAD, all handled here.
	http.ServeContent(w, r, m.Name, time.Unix(m.MTime, 0), f)
	return nil
}

// contentDisposition builds the header that makes the browser save the file
// under its original name, extension included. mime.FormatMediaType quotes
// names with spaces and uses RFC 2231 encoding for non-ASCII names, so the
// filename survives the HTTP header round trip.
func contentDisposition(name string) string {
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}
