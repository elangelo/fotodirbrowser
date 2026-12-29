package api

import (
	"net/http"
	"os"

	"github.com/elangelo/fotodirbrowser/internal/scan"
	"github.com/elangelo/fotodirbrowser/internal/store"
)

// API holds what the handlers need. main builds one and calls Routes.
type API struct {
	store    *store.Store
	scanner  *scan.Scanner
	root     *os.Root // the media directory; every file is opened through it
	mediaDir string   // the same directory as a plain path, for the thumbnail tools
}

// New creates the API. root must be opened on mediaDir.
func New(st *store.Store, sc *scan.Scanner, root *os.Root, mediaDir string) *API {
	return &API{store: st, scanner: sc, root: root, mediaDir: mediaDir}
}

// Routes registers every endpoint of the API on mux.
func (a *API) Routes(mux *http.ServeMux) {
}
