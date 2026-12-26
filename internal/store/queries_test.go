package store

import (
	"reflect"
	"testing"
)

func TestUpsertFolderTwice(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()

	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}

	var ids []int64
	for i := 0; i < 2; i++ {
		f := Folder{ParentID: &root.ID, Path: "/2020", Name: "2020"}
		err := st.WithTx(ctx, func(tx *Tx) error {
			return tx.UpsertFolder(ctx, &f)
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, f.ID)
	}
	if ids[0] != ids[1] {
		t.Errorf("ids = %v, want the same id twice", ids)
	}
}

func TestInsertAndReadMedia(t *testing.T) {
	st := openTest(t)
	ctx := t.Context()

	root, err := st.FolderByPath(ctx, "/")
	if err != nil {
		t.Fatal(err)
	}

	f := Folder{ParentID: &root.ID, Path: "/2020", Name: "2020"}
	err = st.WithTx(ctx, func(tx *Tx) error {
		return tx.UpsertFolder(ctx, &f)
	})
	if err != nil {
		t.Fatal(err)
	}

	media := Media{
		FolderID:    f.ID,
		Name:        "a.jpg",
		Kind:        "image",
		Size:        12345,
		MTime:       1620000000,
		Fingerprint: "abc123",
		Width:       800,
		Height:      600,
		Orientation: 1,
		TakenAt:     1620000000,
		Duration:    0,
		Camera:      "Canon",
	}
	err = st.WithTx(ctx, func(tx *Tx) error {
		return tx.InsertMedia(ctx, &media)
	})
	if err != nil {
		t.Fatal(err)
	}

	readMedia, err := st.queryMedia(ctx, "m.id = ?", media.ID)
	if err != nil {
		t.Fatal(err)
	}

	media.Path = "/2020/a.jpg" // expected path from folder path + name
	if !reflect.DeepEqual(readMedia[0], media) {
		t.Errorf("expected media %v, got %v", media, readMedia[0])
	}
}
