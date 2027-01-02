package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elangelo/fotodirbrowser/internal/scan"
	"github.com/elangelo/fotodirbrowser/internal/store"
	"github.com/elangelo/fotodirbrowser/internal/thumbs"
)

func TestHandlerErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"not found", fmt.Errorf("media 7: %w", store.ErrNotFound), http.StatusNotFound},
		{"bad request", fmt.Errorf("wrapped: %w", badRequest("bad path")), http.StatusBadRequest},
		{"anything else", errors.New("disk on fire"), http.StatusInternalServerError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler(func(w http.ResponseWriter, r *http.Request) error { return tc.err })
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
		})
	}
}

// newTestMux builds a media dir with three folders and the example photos,
// scans it, and returns a mux with the API on it.
func newTestMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mediaDir := t.TempDir()
	day := filepath.Join(mediaDir, "2020", "2020-01-01")
	for _, dir := range []string{day, filepath.Join(mediaDir, "2019"), filepath.Join(mediaDir, "2021")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	examples, _ := filepath.Glob("../../docs/example/2020/2020-01-01/*.jpg")
	for _, p := range examples {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(day, filepath.Base(p)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi",
			"-i", "testsrc=duration=3:size=320x240:rate=25", "-c:v", "libx264",
			"-pix_fmt", "yuv420p", filepath.Join(day, "clip.mp4")).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sc, err := scan.New(mediaDir, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sc.Close() })
	if err := sc.FullScan(t.Context()); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(mediaDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	th := thumbs.New(t.TempDir(), 2)
	mux := http.NewServeMux()
	New(st, sc, th, root, mediaDir).Routes(mux)
	return mux
}

// get sends a GET request to mux and returns the recorded response.
func get(mux http.Handler, url string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// getDir fetches /api/dir and decodes the answer.
func getDir(t *testing.T, mux http.Handler, query string) dirResponse {
	t.Helper()
	rec := get(mux, "/api/dir?"+query)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var resp dirResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestDir(t *testing.T) {
	mux := newTestMux(t)

	year := getDir(t, mux, "path=/2020")
	if year.Prev != "/2019" || year.Next != "/2021" {
		t.Errorf("prev/next = %q/%q, want /2019 and /2021", year.Prev, year.Next)
	}
	if len(year.Breadcrumbs) != 2 || len(year.Folders) != 1 || year.Folders[0].Path != "/2020/2020-01-01" {
		t.Errorf("breadcrumbs %v, folders %v", year.Breadcrumbs, year.Folders)
	}

	day := getDir(t, mux, "path=/2020/2020-01-01&sort=name")
	if len(day.Media) < 3 {
		t.Fatalf("got %d media, want at least 3", len(day.Media))
	}
	for _, m := range day.Media {
		if !strings.Contains(m.Thumb, "?v=") || m.Width == 0 {
			t.Errorf("%s: thumb %q, width %d", m.Name, m.Thumb, m.Width)
		}
		if (m.Type == "image") != (m.Preview != "") {
			t.Errorf("%s (%s): preview %q", m.Name, m.Type, m.Preview)
		}
	}

	for url, want := range map[string]int{
		"/api/dir?path=/nope":           http.StatusNotFound,
		"/api/dir?path=2020":            http.StatusBadRequest,
		"/api/dir?path=/2020&sort=size": http.StatusBadRequest,
		"/api/dir?path=/../etc":         http.StatusNotFound,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}
func TestFile(t *testing.T) {
	mux := newTestMux(t)
	m := getDir(t, mux, "path=/2020/2020-01-01").Media[0]
	url := fmt.Sprintf("/api/file/%d", m.ID)

	rec := get(mux, url, "Range", "bytes=0-99")
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status %d, want 206", rec.Code)
	}
	if want := fmt.Sprintf("bytes 0-99/%d", m.Size); rec.Header().Get("Content-Range") != want {
		t.Errorf("Content-Range = %q, want %q", rec.Header().Get("Content-Range"), want)
	}

	rec = get(mux, url+"?download=1")
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Errorf("Content-Disposition = %q", cd)
	}

	for url, want := range map[string]int{
		"/api/file/abc":    http.StatusBadRequest,
		"/api/file/999999": http.StatusNotFound,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}

// TestDownloadKeepsOriginalFilename guards against issue #3: downloading a
// photo must save it with the original filename and extension, not a name
// derived from /api/file/<id>?download=1 or from a resized copy.
func TestDownloadKeepsOriginalFilename(t *testing.T) {
	mux := newTestMux(t)
	day := getDir(t, mux, "path=/2020/2020-01-01&sort=name")

	withSpace := false
	for _, m := range day.Media {
		rec := get(mux, fmt.Sprintf("/api/file/%d?download=1", m.ID))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", m.Name, rec.Code)
		}

		header := rec.Header().Get("Content-Disposition")
		disposition, params, err := mime.ParseMediaType(header)
		if err != nil {
			t.Fatalf("%s: Content-Disposition %q: %v", m.Name, header, err)
		}
		if disposition != "attachment" {
			t.Errorf("%s: disposition = %q, want attachment", m.Name, disposition)
		}
		if params["filename"] != m.Name {
			t.Errorf("%s: download filename = %q, want the original name", m.Name, params["filename"])
		}
		if got, want := filepath.Ext(params["filename"]), filepath.Ext(m.Name); got != want {
			t.Errorf("%s: download extension = %q, want %q", m.Name, got, want)
		}
		if strings.Contains(m.Name, " ") {
			withSpace = true
		}
	}
	if !withSpace {
		t.Error("no example filename contains a space; quoting is not exercised")
	}
}

func TestContentDisposition(t *testing.T) {
	names := []string{
		"photo.jpg",
		"kona process_111_JPG_Prev_0.jpg", // spaces need quoting
		"été 2020.JPG",                    // non-ASCII and an uppercase extension
		"日本語 2020.png",
	}
	for _, name := range names {
		disposition, params, err := mime.ParseMediaType(contentDisposition(name))
		if err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		if disposition != "attachment" || params["filename"] != name {
			t.Errorf("%q: got disposition %q filename %q", name, disposition, params["filename"])
		}
	}
}

func TestThumb(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	mux := newTestMux(t)
	var video mediaJSON
	for _, m := range getDir(t, mux, "path=/2020/2020-01-01").Media {
		if m.Type == "video" {
			video = m
		}
	}

	rec := get(mux, video.Thumb)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("status %d, type %q: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	etag := rec.Header().Get("ETag")
	if got := get(mux, video.Thumb, "If-None-Match", etag).Code; got != http.StatusNotModified {
		t.Errorf("with If-None-Match: status %d, want 304", got)
	}

	for url, want := range map[string]int{
		fmt.Sprintf("/api/thumb/%d/preview", video.ID): http.StatusBadRequest, // videos have no preview
		fmt.Sprintf("/api/thumb/%d/huge", video.ID):    http.StatusBadRequest,
	} {
		if got := get(mux, url).Code; got != want {
			t.Errorf("%s: status %d, want %d", url, got, want)
		}
	}
}
