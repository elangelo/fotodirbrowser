package scan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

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

func TestTagsAndFavoriteSurvive(t *testing.T) {
	ts := newTestScanner(t)
	ctx := t.Context()
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.scan(t)
	a := ts.media(t, "/2020")["a.jpg"]
	err := ts.st.WithTx(ctx, func(tx *store.Tx) error {
		if err := tx.SetMediaTags(ctx, a.ID, []string{"beach"}); err != nil {
			return err
		}
		return tx.SetFavorite(ctx, a.ID, true)
	})
	if err != nil {
		t.Fatal(err)
	}

	// check fails the test unless the photo at folder/name is still row a,
	// with its tag and its heart.
	check := func(step, folder, name string) {
		t.Helper()
		m := ts.media(t, folder)[name]
		f, err := ts.st.FolderByPath(ctx, folder)
		if err != nil {
			t.Fatal(err)
		}
		tags, err := ts.st.MediaTags(ctx, f.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != a.ID || !m.Favorite || !slices.Equal(tags[m.ID], []string{"beach"}) {
			t.Errorf("%s: id %d favorite %v tags %v, want id %d, favorite, [beach]",
				step, m.ID, m.Favorite, tags[m.ID], a.ID)
		}
	}

	ts.scan(t)
	check("rescan", "/2020", "a.jpg")

	os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/b.jpg"))
	ts.scan(t)
	check("rename", "/2020", "b.jpg")

	os.MkdirAll(filepath.Join(ts.dir, "2021"), 0o755)
	os.Rename(filepath.Join(ts.dir, "2020/b.jpg"), filepath.Join(ts.dir, "2021/b.jpg"))
	ts.scan(t)
	check("move", "/2021", "b.jpg")

	ts.writeFile(t, "2021/b.jpg", "photo a, edited")
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(ts.dir, "2021/b.jpg"), later, later)
	ts.scan(t)
	check("edit", "/2021", "b.jpg")
}
