package media

import (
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
