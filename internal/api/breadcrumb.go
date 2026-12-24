package api

import (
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
