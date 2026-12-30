package api

import (
	"slices"
	"testing"
)

func TestBreadcrumbs(t *testing.T) {
	tests := []struct {
		name string
		path string
		want []Crumb
	}{
		{name: "root", path: "/",
			want: []Crumb{{Name: "Home", Path: "/"}}},
		{name: "year", path: "/2020",
			want: []Crumb{{Name: "Home", Path: "/"}, {Name: "2020", Path: "/2020"}}},
		{name: "day", path: "/2020/2020-01-01",
			want: []Crumb{{Name: "Home", Path: "/"}, {Name: "2020", Path: "/2020"}, {Name: "2020-01-01", Path: "/2020/2020-01-01"}}},
		{name: "trailing slash", path: "/2020/2020-01-01/",
			want: []Crumb{{Name: "Home", Path: "/"}, {Name: "2020", Path: "/2020"}, {Name: "2020-01-01", Path: "/2020/2020-01-01"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			actual := breadcrumbs(tc.path)
			if !slices.Equal(actual, tc.want) {
				t.Errorf("breadcrumbs(%q) = %v, want %v", tc.path, actual, tc.want)
			}
		})
	}
}
