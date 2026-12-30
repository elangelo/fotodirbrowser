package api

import (
	"net/http"
	"strconv"
	"time"
)

// idFromRequest reads {id} from the URL.
func idFromRequest(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, badRequest("id must be a number")
	}
	return id, nil
}

// hide handles DELETE /api/media/{id}: the web page's "delete".
// Only the database changes; the file on disk stays where it is.
func (a *API) hide(w http.ResponseWriter, r *http.Request) error {
	id, err := idFromRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.HideMedia(r.Context(), id, time.Now().Unix()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent) // 204: done, nothing to send back
	return nil
}

// restore handles POST /api/media/{id}/restore: undo a delete.
func (a *API) restore(w http.ResponseWriter, r *http.Request) error {
	id, err := idFromRequest(r)
	if err != nil {
		return err
	}
	if err := a.store.RestoreMedia(r.Context(), id, time.Now().Unix()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
