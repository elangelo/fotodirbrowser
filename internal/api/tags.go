package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

// readJSON decodes the request body into v. Bodies over 1 MB are refused.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return badRequest("invalid JSON: " + err.Error())
	}
	return nil
}

// cleanTags trims every tag, drops empty ones and repeats (ignoring case),
// and refuses tags longer than 50 characters.
func cleanTags(in []string) ([]string, error) {
	out := []string{}
	for _, tag := range in {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if len(tag) > 50 {
			return nil, badRequest(fmt.Sprintf("tag %q is longer than 50 characters", tag))
		}
		if slices.ContainsFunc(out, func(t string) bool { return strings.EqualFold(t, tag) }) {
			continue // "Beach" after "beach"
		}
		out = append(out, tag)
	}
	return out, nil
}

// allTags handles GET /api/tags: every tag in use, with how often it's used.
func (a *API) allTags(w http.ResponseWriter, r *http.Request) error {
	list, err := a.store.AllTags(r.Context())
	if err != nil {
		return err
	}
	if list == nil {
		list = []store.TagCount{}
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

// setMediaTags handles PUT /api/media/{id}/tags with a body like ["beach", "family"].
// It replaces all tags of the photo and answers with the tags as stored.
func (a *API) setMediaTags(w http.ResponseWriter, r *http.Request) error {
	id, err := idFromRequest(r)
	if err != nil {
		return err
	}
	var names []string
	if err := readJSON(w, r, &names); err != nil {
		return err
	}
	tags, err := cleanTags(names)
	if err != nil {
		return err
	}
	if _, err := a.store.MediaByID(r.Context(), id); err != nil {
		return err // 404 for an unknown id
	}
	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
		return tx.SetMediaTags(r.Context(), id, tags)
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tags)
	return nil
}

// setFolderTags handles PUT /api/folders/{id}/tags with a body like ["beach", "family"].
// It replaces all tags of the folder and answers with the tags as stored.
func (a *API) setFolderTags(w http.ResponseWriter, r *http.Request) error {
	p := r.URL.Query().Get("path")
	if !strings.HasPrefix(p, "/") {
		return badRequest("path must start with /")
	}
	var names []string
	if err := readJSON(w, r, &names); err != nil {
		return err
	}
	tags, err := cleanTags(names)
	if err != nil {
		return err
	}
	folder, err := a.store.FolderByPath(r.Context(), p)
	if err != nil {
		return err // 404 for an unknown id
	}
	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
		return tx.SetFolderTags(r.Context(), folder.ID, tags)
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tags)
	return nil
}

// applyRequest is the body of POST /api/tags/apply.
type applyRequest struct {
	IDs    []int64  `json:"ids"`
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

// applyTags handles POST /api/tags/apply: add and remove tags on many photos at once.
func (a *API) applyTags(w http.ResponseWriter, r *http.Request) error {
	var req applyRequest
	if err := readJSON(w, r, &req); err != nil {
		return err
	}
	add, err := cleanTags(req.Add)
	if err != nil {
		return err
	}
	remove, err := cleanTags(req.Remove)
	if err != nil {
		return err
	}
	for _, id := range req.IDs {
		if _, err := a.store.MediaByID(r.Context(), id); err != nil {
			return err // 404 if any id is unknown; nothing is changed
		}
	}
	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
		for _, id := range req.IDs {
			for _, tag := range add {
				if err := tx.AddMediaTag(r.Context(), id, tag); err != nil {
					return err
				}
			}
			for _, tag := range remove {
				if err := tx.RemoveMediaTag(r.Context(), id, tag); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// setFavorite handles PUT /api/media/{id}/favorite with a body like {"favorite": true}.
func (a *API) setFavorite(w http.ResponseWriter, r *http.Request) error {
	id, err := idFromRequest(r)
	if err != nil {
		return err
	}
	var body struct {
		Favorite bool `json:"favorite"`
	}
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	err = a.store.WithTx(r.Context(), func(tx *store.Tx) error {
		return tx.SetFavorite(r.Context(), id, body.Favorite)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
