package api

import (
	"net/http"
	"strconv"
)

// idFromRequest reads {id} from the URL.
func idFromRequest(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, badRequest("id must be a number")
	}
	return id, nil
}
