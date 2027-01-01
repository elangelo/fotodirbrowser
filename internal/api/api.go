package api

import (
	"mime"
	"net/http"
	"os"

	"github.com/elangelo/fotodirbrowser/internal/scan"
	"github.com/elangelo/fotodirbrowser/internal/store"
	"github.com/elangelo/fotodirbrowser/internal/thumbs"
)

// API holds what the handlers need. main builds one and calls Routes.
type API struct {
	store    *store.Store
	scanner  *scan.Scanner
	root     *os.Root // the media directory; every file is opened through it
	mediaDir string   // the same directory as a plain path, for the thumbnail tools
	thumbs   *thumbs.Cache
}

// New creates the API. root must be opened on mediaDir.
func New(st *store.Store, sc *scan.Scanner, th *thumbs.Cache, root *os.Root, mediaDir string) *API {
	// Go only knows a handful of file types by itself; slim Docker images have
	// no /etc/mime.types to add the rest.
	mime.AddExtensionType(".mp4", "video/mp4")
	mime.AddExtensionType(".m4v", "video/x-m4v")
	mime.AddExtensionType(".mov", "video/quicktime")
	return &API{store: st, scanner: sc, thumbs: th, root: root, mediaDir: mediaDir}
}

// Routes registers every endpoint of the API on mux.
func (a *API) Routes(mux *http.ServeMux) {
	mux.Handle("GET /api/dir", handler(a.dir))
	mux.Handle("GET /api/file/{id}", handler(a.file))
	mux.Handle("GET /api/thumb/{id}/{size}", handler(a.thumb))
	mux.Handle("DELETE /api/media/{id}", handler(a.hide))
	mux.Handle("POST /api/media/{id}/restore", handler(a.restore))
	mux.Handle("GET /api/tags", handler(a.allTags))
	mux.Handle("PUT /api/media/{id}/tags", handler(a.setMediaTags))
	mux.Handle("PUT /api/folder/tags", handler(a.setFolderTags))
	mux.Handle("POST /api/tags/apply", handler(a.applyTags))
	mux.Handle("PUT /api/media/{id}/favorite", handler(a.setFavorite))
}
