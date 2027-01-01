package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elangelo/fotodirbrowser/internal/store"
)

func TestCleanTags(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    []string
		wantErr bool
	}{
		{"trims", []string{" beach ", "family"}, []string{"beach", "family"}, false},
		{"drops empty", []string{"", "  ", "kona"}, []string{"kona"}, false},
		{"drops repeats, ignoring case", []string{"beach", "Beach", "BEACH"}, []string{"beach"}, false},
		{"nothing", nil, []string{}, false},
		{"too long", []string{strings.Repeat("x", 51)}, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cleanTags(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("cleanTags(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// sendJSON sends a request with a JSON body to mux.
func sendJSON(mux http.Handler, method, url, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
	return rec
}

func TestTagsAndFavorites(t *testing.T) {
	mux := newTestMux(t)
	day := "path=/2020/2020-01-01"
	media := getDir(t, mux, day).Media
	a, b := media[0], media[1]

	// Tags on one photo
	rec := sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `[" beach", "Family", "beach"]`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `["beach","Family"]` {
		t.Fatalf("PUT tags: %d %s", rec.Code, rec.Body)
	}

	// Tags on many photos at once
	rec = sendJSON(mux, "POST", "/api/tags/apply",
		fmt.Sprintf(`{"ids": [%d, %d], "add": ["kona"], "remove": ["family"]}`, a.ID, b.ID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}

	// Tags on a folder
	rec = sendJSON(mux, "PUT", "/api/folder/tags?path=/2020/2020-01-01", `["holiday"]`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT folder tags: %d %s", rec.Code, rec.Body)
	}

	// A heart on one photo
	rec = sendJSON(mux, "PUT", fmt.Sprintf("/api/media/%d/favorite", b.ID), `{"favorite": true}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT favorite: %d %s", rec.Code, rec.Body)
	}

	// /api/dir shows all of it.
	resp := getDir(t, mux, day)
	got := map[int64]mediaJSON{}
	for _, m := range resp.Media {
		got[m.ID] = m
	}
	if want := []string{"beach", "kona"}; !slices.Equal(got[a.ID].Tags, want) {
		t.Errorf("a tags = %v, want %v", got[a.ID].Tags, want)
	}
	if want := []string{"kona"}; !slices.Equal(got[b.ID].Tags, want) {
		t.Errorf("b tags = %v, want %v", got[b.ID].Tags, want)
	}
	if got[a.ID].Favorite || !got[b.ID].Favorite {
		t.Errorf("favorite: a %v b %v, want false true", got[a.ID].Favorite, got[b.ID].Favorite)
	}
	if want := []string{"holiday"}; !slices.Equal(resp.Tags, want) {
		t.Errorf("folder tags = %v, want %v", resp.Tags, want)
	}
	// ...and the parent shows the folder's tags on its tile.
	if folders := getDir(t, mux, "path=/2020").Folders; !slices.Equal(folders[0].Tags, []string{"holiday"}) {
		t.Errorf("tile tags = %v, want [holiday]", folders[0].Tags)
	}

	// Favorites only
	favs := getDir(t, mux, day+"&favorites=1").Media
	if len(favs) != 1 || favs[0].ID != b.ID {
		t.Errorf("favorites=1 gave %d photos, want only b", len(favs))
	}

	// Every tag, with its count
	rec = get(mux, "/api/tags")
	var all []store.TagCount
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil {
		t.Fatal(err)
	}
	want := []store.TagCount{{Name: "beach", Count: 1}, {Name: "holiday", Count: 1}, {Name: "kona", Count: 2}}
	if !slices.Equal(all, want) {
		t.Errorf("/api/tags = %v, want %v", all, want)
	}

	tests := []struct {
		method, url, body string
		want              int
	}{
		{"PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `not json`, http.StatusBadRequest},
		{"PUT", fmt.Sprintf("/api/media/%d/tags", a.ID), `["` + strings.Repeat("x", 51) + `"]`, http.StatusBadRequest},
		{"PUT", "/api/media/999999/tags", `["beach"]`, http.StatusNotFound},
		{"PUT", "/api/folder/tags?path=2020", `["beach"]`, http.StatusBadRequest},
		{"PUT", "/api/folder/tags?path=/nope", `["beach"]`, http.StatusNotFound},
		{"POST", "/api/tags/apply", `{"ids": [999999], "add": ["beach"]}`, http.StatusNotFound},
		{"PUT", "/api/media/999999/favorite", `{"favorite": true}`, http.StatusNotFound},
	}
	for _, tc := range tests {
		if got := sendJSON(mux, tc.method, tc.url, tc.body).Code; got != tc.want {
			t.Errorf("%s %s %s: status %d, want %d", tc.method, tc.url, tc.body, got, tc.want)
		}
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
