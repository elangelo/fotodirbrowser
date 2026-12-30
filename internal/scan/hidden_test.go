package scan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHiddenSurvivesRename(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/a.jpg", "photo a")
	ts.writeFile(t, "2020/b.jpg", "photo b")
	ts.scan(t)
	a := ts.media(t, "/2020")["a.jpg"]
	if err := ts.st.HideMedia(t.Context(), a.ID, 1); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(filepath.Join(ts.dir, "2020/a.jpg"), filepath.Join(ts.dir, "2020/c.jpg")); err != nil {
		t.Fatal(err)
	}
	ts.scan(t)

	c := ts.media(t, "/2020")["c.jpg"]
	if c.ID != a.ID || !c.Hidden {
		t.Errorf("after rename: id %d hidden %v, want id %d still hidden", c.ID, c.Hidden, a.ID)
	}
}

func TestNewPhotoUnhidesFolder(t *testing.T) {
	ts := newTestScanner(t)
	ts.writeFile(t, "2020/2020-01-01/a.jpg", "photo a")
	ts.scan(t)
	a := ts.media(t, "/2020/2020-01-01")["a.jpg"]
	if err := ts.st.HideMedia(t.Context(), a.ID, 1); err != nil {
		t.Fatal(err)
	}
	if f, _ := ts.st.FolderByPath(t.Context(), "/2020"); !f.Hidden {
		t.Fatal("2020 should be hidden after hiding its only photo")
	}

	ts.writeFile(t, "2020/2020-01-01/b.jpg", "photo b")
	ts.scan(t)

	for _, p := range []string{"/2020", "/2020/2020-01-01"} {
		f, err := ts.st.FolderByPath(t.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		if f.Hidden {
			t.Errorf("%s is still hidden after a new photo arrived", p)
		}
	}
	if !ts.media(t, "/2020/2020-01-01")["a.jpg"].Hidden {
		t.Error("a.jpg should stay hidden")
	}
}
