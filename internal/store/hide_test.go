package store

import (
	"errors"
	"slices"
	"testing"
)

// addFolder creates a folder row below parentID and returns its id.
func addFolder(t *testing.T, st *Store, parentID int64, path, name string) int64 {
	t.Helper()
	f := Folder{ParentID: &parentID, Path: path, Name: name}
	err := st.WithTx(t.Context(), func(tx *Tx) error { return tx.UpsertFolder(t.Context(), &f) })
	if err != nil {
		t.Fatal(err)
	}
	return f.ID
}

// addMedia creates a media row in folderID and returns its id.
func addMedia(t *testing.T, st *Store, folderID int64, name string) int64 {
	t.Helper()
	m := Media{FolderID: folderID, Name: name, Kind: "image", Fingerprint: name}
	err := st.WithTx(t.Context(), func(tx *Tx) error { return tx.InsertMedia(t.Context(), &m) })
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// visibleNames lists the names of the visible subfolders of parentID.
func visibleNames(t *testing.T, st *Store, parentID int64) []string {
	t.Helper()
	folders, err := st.VisibleChildFolders(t.Context(), parentID, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range folders {
		names = append(names, f.Name)
	}
	return names
}

func TestHideAndRestore(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	year := addFolder(t, st, root.ID, "/2020", "2020")
	dayA := addFolder(t, st, year, "/2020/a", "a")
	dayB := addFolder(t, st, year, "/2020/b", "b")
	x := addMedia(t, st, dayA, "x.jpg")
	y := addMedia(t, st, dayB, "y.jpg")

	// Hiding the only photo in a hides a, but 2020 still shows b.
	if err := st.HideMedia(ctx, x, 100); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, year); !slices.Equal(got, []string{"b"}) {
		t.Errorf("after hiding x: folders in 2020 = %v, want [b]", got)
	}
	if got := visibleNames(t, st, root.ID); !slices.Equal(got, []string{"2020"}) {
		t.Errorf("after hiding x: folders in / = %v, want [2020]", got)
	}
	shown, err := st.VisibleMedia(ctx, dayA, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || !shown[0].Hidden {
		t.Errorf("with hidden: %+v, want x marked hidden", shown)
	}

	// Hiding y empties b, and then 2020. The root is never hidden.
	if err := st.HideMedia(ctx, y, 101); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, root.ID); len(got) != 0 {
		t.Errorf("after hiding y: folders in / = %v, want none", got)
	}

	// Restoring x brings back a and 2020, but not b.
	if err := st.RestoreMedia(ctx, x, 102); err != nil {
		t.Fatal(err)
	}
	if got := visibleNames(t, st, year); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after restoring x: folders in 2020 = %v, want [a]", got)
	}
	if got := visibleNames(t, st, root.ID); !slices.Equal(got, []string{"2020"}) {
		t.Errorf("after restoring x: folders in / = %v, want [2020]", got)
	}

	// Every change is in the audit log.
	var ops []string
	rows, err := st.db.QueryContext(ctx, `SELECT op || ' ' || path FROM events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var op string
		if err := rows.Scan(&op); err != nil {
			t.Fatal(err)
		}
		ops = append(ops, op)
	}
	want := []string{"hidden /2020/a/x.jpg", "hidden /2020/b/y.jpg", "restored /2020/a/x.jpg"}
	if !slices.Equal(ops, want) {
		t.Errorf("events = %v, want %v", ops, want)
	}

	if err := st.HideMedia(ctx, 999, 103); !errors.Is(err, ErrNotFound) {
		t.Errorf("hiding id 999: err = %v, want ErrNotFound", err)
	}
}
