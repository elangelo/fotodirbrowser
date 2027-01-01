package scan

import (
	"path"
	"strings"
)

// parseTagFile reads the tag files of the old versions: "tags" held
// "beach;family" (PHP), ".tags" held one tag per line. Both work here.
func parseTagFile(text string) []string {
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return r == ';' || r == '\n' || r == '\r'
	})
	var tags []string
	for _, part := range parts {
		if tag := strings.TrimSpace(part); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// legacyTags reads the "tags" and ".tags" files in folder p, if there are any.
func (s *Scanner) legacyTags(p string) []string {
	var tags []string
	for _, name := range []string{"tags", ".tags"} {
		data, err := s.root.ReadFile(rel(path.Join(p, name)))
		if err != nil {
			continue // no such file: nothing to import
		}
		tags = append(tags, parseTagFile(string(data))...)
	}
	return tags
}
