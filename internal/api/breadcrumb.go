package api

import (
	"strings"
)

type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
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
