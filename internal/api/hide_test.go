package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// send sends a request with any method to mux and returns the status code.
func send(mux http.Handler, method, url string) int {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, url, nil))
	return rec.Code
}

func TestHideRestore(t *testing.T) {
	mux := newTestMux(t)
	day := "path=/2020/2020-01-01"
	media := getDir(t, mux, day).Media
	first := media[0]

	// Delete one: it disappears, but "show hidden" still lists it.
	if got := send(mux, "DELETE", fmt.Sprintf("/api/media/%d", first.ID)); got != http.StatusNoContent {
		t.Fatalf("DELETE: status %d, want 204", got)
	}
	if got := len(getDir(t, mux, day).Media); got != len(media)-1 {
		t.Errorf("after DELETE: %d media, want %d", got, len(media)-1)
	}
	withHidden := getDir(t, mux, day+"&hidden=1").Media
	if len(withHidden) != len(media) {
		t.Errorf("with hidden=1: %d media, want %d", len(withHidden), len(media))
	}
	// The file of a hidden photo can still be shown, so it can be restored.
	if got := send(mux, "GET", fmt.Sprintf("/api/file/%d", first.ID)); got != http.StatusOK {
		t.Errorf("file of a hidden photo: status %d, want 200", got)
	}

	// Delete the rest: the day folder is hidden, and so is 2020.
	for _, m := range media[1:] {
		if got := send(mux, "DELETE", fmt.Sprintf("/api/media/%d", m.ID)); got != http.StatusNoContent {
			t.Fatalf("DELETE %s: status %d", m.Name, got)
		}
	}
	if folders := getDir(t, mux, "path=/2020").Folders; len(folders) != 0 {
		t.Errorf("2020 still shows %v", folders)
	}
	for _, f := range getDir(t, mux, "path=/").Folders {
		if f.Name == "2020" {
			t.Errorf("2020 is still listed in /")
		}
	}
	if folders := getDir(t, mux, "path=/2020&hidden=1").Folders; len(folders) != 1 || !folders[0].Hidden {
		t.Errorf("with hidden=1: %+v, want the day folder, marked hidden", folders)
	}

	// Restore one: the day folder is back.
	if got := send(mux, "POST", fmt.Sprintf("/api/media/%d/restore", first.ID)); got != http.StatusNoContent {
		t.Fatalf("restore: status %d, want 204", got)
	}
	if folders := getDir(t, mux, "path=/2020").Folders; len(folders) != 1 {
		t.Errorf("after restore: 2020 shows %v, want the day folder", folders)
	}

	tests := []struct {
		method, url string
		want        int
	}{
		{"DELETE", "/api/media/abc", http.StatusBadRequest},
		{"DELETE", "/api/media/999999", http.StatusNotFound},
		{"POST", "/api/media/999999/restore", http.StatusNotFound},
		{"GET", fmt.Sprintf("/api/media/%d", first.ID), http.StatusMethodNotAllowed},
	}
	for _, tc := range tests {
		if got := send(mux, tc.method, tc.url); got != tc.want {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.url, got, tc.want)
		}
	}
}
