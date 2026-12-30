package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// openTest opens a fresh database in a temporary directory.
func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// foreignKeys asks one connection whether foreign keys are switched on.
func foreignKeys(t *testing.T, c *sql.Conn) int {
	t.Helper()
	var on int
	if err := c.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&on); err != nil {
		t.Fatal(err)
	}
	return on
}

func TestForeignKeysOnEveryConnection(t *testing.T) {
	st := openTest(t)

	// Take two connections out of the pool at the same time.
	c1, err := st.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := st.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()

	if on := foreignKeys(t, c1); on != 1 {
		t.Errorf("connection 1: foreign_keys = %d, want 1", on)
	}
	if on := foreignKeys(t, c2); on != 1 {
		t.Errorf("connection 2: foreign_keys = %d, want 1", on)
	}
}

func TestOpenTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	for i := 0; i < 2; i++ {
		st, err := Open(t.Context(), path)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		var version int
		st.db.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version)
		if version != 1 {
			t.Errorf("open %d: user_version = %d, want 1", i+1, version)
		}
		st.Close()
	}
}

func TestForeignKeyIsEnforced(t *testing.T) {
	st := openTest(t)
	_, err := st.db.ExecContext(t.Context(),
		`INSERT INTO media (folder_id, name, kind, size, mtime, fingerprint) VALUES (999, 'a.jpg', 'image', 1, 1, 'x')`)
	if err == nil {
		t.Fatal("expected a FOREIGN KEY error for folder_id 999, got nil")
	}
	t.Log("got the expected error:", err)
}
