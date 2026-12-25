package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type Navigation struct {
	Previous *string `json:"previous"`
	Next     *string `json:"next"`
}

type BreadcrumbResponse struct {
	Breadcrumbs []Crumb    `json:"crumbs"`
	Navigation  Navigation `json:"navigation"`
}

func breadcrumbs(p string) []Crumb {
	crumbs := []Crumb{{Name: "Home", Path: "/"}}
	current := ""
	for _, part := range strings.Split(p, "/") {
		if part == "" {
			continue
		}
		current += "/" + part
		crumbs = append(crumbs, Crumb{Name: part, Path: current})
	}
	return crumbs
}

func (h *DirectoryHandler) ServeBreadcrumb(w http.ResponseWriter, r *http.Request) {
	p := path.Clean("/" + r.URL.Query().Get("path"))
	resp := BreadcrumbResponse{Breadcrumbs: breadcrumbs(p)}

	if p != "/" {
		parent := path.Dir(p)
		entries, err := os.ReadDir(filepath.Join(h.MediaRoot, parent))
		if err == nil {
			var siblings []string
			for _, entry := range entries {
				if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
					siblings = append(siblings, entry.Name())
				}
			}
			i := slices.Index(siblings, path.Base(p))
			if i > 0 {
				prev := path.Join(parent, siblings[i-1])
				resp.Navigation.Previous = &prev
			}
			if i >= 0 && i < len(siblings)-1 {
				next := path.Join(parent, siblings[i+1])
				resp.Navigation.Next = &next
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
