package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// inTx runs fn in a transaction and fails the test on an error.
func inTx(t *testing.T, st *Store, fn func(*Tx) error) {
	t.Helper()
	if err := st.WithTx(t.Context(), fn); err != nil {
		t.Fatal(err)
	}
}

func TestFavorite(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetFavorite(ctx, x, true) })
	m, err := st.MediaByID(ctx, x)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Favorite {
		t.Error("Favorite = false after SetFavorite(true)")
	}

	err = st.WithTx(ctx, func(tx *Tx) error { return tx.SetFavorite(ctx, 999, true) })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
}

func TestMediaTags(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach", "Family"}) })
	// "Beach" is the same tag as "beach": nothing changes.
	inTx(t, st, func(tx *Tx) error { return tx.AddMediaTag(ctx, x, "Beach") })

	tags, err := st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"beach", "Family"}; !slices.Equal(tags[x], want) {
		t.Errorf("tags = %v, want %v", tags[x], want)
	}

	inTx(t, st, func(tx *Tx) error { return tx.RemoveMediaTag(ctx, x, "BEACH") })
	tags, err = st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Family"}; !slices.Equal(tags[x], want) {
		t.Errorf("after remove: tags = %v, want %v", tags[x], want)
	}
}

func TestTagsSurviveRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	x := addMedia(t, st, root.ID, "x.jpg")
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach"}) })
	st.Close() // the server stops

	st, err = Open(ctx, path) // and starts again
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tags, err := st.MediaTags(ctx, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"beach"}; !slices.Equal(tags[x], want) {
		t.Errorf("after restart: tags = %v, want %v", tags[x], want)
	}
}

func TestFolderTagsAndAllTags(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()
	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}
	year := addFolder(t, st, root.ID, "/2020", "2020")
	day := addFolder(t, st, year, "/2020/a", "a")
	x := addMedia(t, st, day, "x.jpg")

	inTx(t, st, func(tx *Tx) error { return tx.SetFolderTags(ctx, year, []string{"holiday"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetFolderTags(ctx, day, []string{"kona", "holiday"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach", "unused"}) })
	inTx(t, st, func(tx *Tx) error { return tx.SetMediaTags(ctx, x, []string{"beach"}) })

	// FolderTags(year) has the year itself and its child "a".
	tags, err := st.FolderTags(ctx, year)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"holiday"}; !slices.Equal(tags[year], want) {
		t.Errorf("year tags = %v, want %v", tags[year], want)
	}
	if want := []string{"holiday", "kona"}; !slices.Equal(tags[day], want) {
		t.Errorf("day tags = %v, want %v", tags[day], want)
	}

	all, err := st.AllTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []TagCount{{"beach", 1}, {"holiday", 2}, {"kona", 1}} // "unused" is no longer on anything
	if !slices.Equal(all, want) {
		t.Errorf("AllTags = %v, want %v", all, want)
	}
}
