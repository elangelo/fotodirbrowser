package store

import (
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
