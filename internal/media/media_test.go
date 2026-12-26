package media

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestKind(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "photo.jpg", want: "image"},
		{name: "B.JPEG", want: "image"},
		{name: "clip.MOV", want: "video"},
		{name: "no-extension", want: ""},
		{name: "video.mp4", want: "video"},
		{name: "document.pdf", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Kind(tt.name); got != tt.want {
				t.Errorf("Kind() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestProbe(t *testing.T) {
	// The photos in docs/example have no EXIF data at all.
	path := "../../docs/example/2020/2020-01-01/black-sedan-parked-under-tree-1841120.jpg"

	info, err := Probe(t.Context(), path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if info.Kind != "image" || info.Width != 2448 || info.Height != 3264 {
		t.Errorf("got %+v, want a 2448x3264 image", info)
	}
	if !info.TakenAt.IsZero() {
		t.Errorf("TakenAt = %v, want zero (no EXIF)", info.TakenAt)
	}
}

func TestProbePortraitPhoto(t *testing.T) {
	path := "../../docs/example/2026/2026-02-14/PXL_20260214_140422798.jpg"
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no %s; copy a portrait photo from your phone there", path)
	}

	info, err := Probe(t.Context(), path, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if info.Height <= info.Width {
		t.Errorf("portrait photo is %dx%d, want height > width", info.Width, info.Height)
	}
	if info.TakenAt.IsZero() || info.Camera == "" {
		t.Errorf("want a date and a camera from EXIF, got %+v", info)
	}
	t.Logf("%+v", info)
}

// makeRotatedVideo builds a 3-second 320x240 test clip that says "rotate 90°".
func makeRotatedVideo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.mp4")
	rotated := filepath.Join(dir, "rotated.mp4")

	commands := [][]string{
		{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=25",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-metadata", "creation_time=2020-01-01T11:30:00Z", plain},
		{"-v", "error", "-y", "-display_rotation", "90", "-i", plain, "-c", "copy",
			"-metadata", "creation_time=2020-01-01T11:30:00Z", rotated},
	}
	for _, args := range commands {
		out, err := exec.Command("ffmpeg", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("ffmpeg: %v\n%s", err, out)
		}
	}
	return rotated
}

func TestProbeRotatedVideo(t *testing.T) {
	path := makeRotatedVideo(t)
	plusOne := time.FixedZone("test", 60*60) // a made-up zone one hour ahead of UTC

	info, err := Probe(t.Context(), path, plusOne)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 240 || info.Height != 320 {
		t.Errorf("size = %dx%d, want 240x320", info.Width, info.Height)
	}
	if info.Duration != 3 {
		t.Errorf("Duration = %v, want 3", info.Duration)
	}
	want := time.Date(2020, 1, 1, 12, 30, 0, 0, time.UTC)
	if !info.TakenAt.Equal(want) {
		t.Errorf("TakenAt = %v, want %v", info.TakenAt, want)
	}
}
