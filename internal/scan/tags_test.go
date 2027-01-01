package scan

import (
	"slices"
	"testing"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

func TestParseTagFile(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"semicolons (PHP)", "beach;family", []string{"beach", "family"}},
		{"one per line", "kona\n holiday \n", []string{"kona", "holiday"}},
		{"windows line ends", "a\r\nb\r\n", []string{"a", "b"}},
		{"empty parts", ";;beach;; ;", []string{"beach"}},
		{"empty file", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseTagFile(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("parseTagFile(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// folderTags returns the tags of folder p.
func (ts *testScanner) folderTags(t *testing.T, p string) []string {
	t.Helper()
	f, err := ts.st.FolderByPath(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := ts.st.FolderTags(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	return tags[f.ID]
}

func TestLegacyTagFilesAreImportedOnce(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/tags", "family;beach")
	ts.writeFile(t, "2020/a/.tags", "kona\nholiday\n")
	ts.writeFile(t, "2020/a/x.jpg", "photo x")
	ts.scan(t)

	if got, want := ts.folderTags(t, "/2020"), []string{"beach", "family"}; !slices.Equal(got, want) {
		t.Errorf("/2020 tags = %v, want %v", got, want)
	}
	if got, want := ts.folderTags(t, "/2020/a"), []string{"holiday", "kona"}; !slices.Equal(got, want) {
		t.Errorf("/2020/a tags = %v, want %v", got, want)
	}

	// You remove "family" in the web page. A later scan must not bring it back.
	f, err := ts.st.FolderByPath(t.Context(), "/2020")
	if err != nil {
		t.Fatal(err)
	}
	err = ts.st.WithTx(t.Context(), func(tx *store.Tx) error {
		return tx.SetFolderTags(t.Context(), f.ID, []string{"beach"})
	})
	if err != nil {
		t.Fatal(err)
	}
	ts.writeFile(t, "2020/new.jpg", "a new photo") // the folder changes on disk
	ts.scan(t)

	if got, want := ts.folderTags(t, "/2020"), []string{"beach"}; !slices.Equal(got, want) {
		t.Errorf("after rescan: /2020 tags = %v, want %v", got, want)
	}
}
