package media

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

type Info struct {
	Kind        string // "image" or "video"
	Width       int    // display size: orientation already applied
	Height      int
	Orientation int       // EXIF 1–8; 1 if unknown
	TakenAt     time.Time // wall-clock time stored as UTC; zero if unknown
	Duration    float64   // seconds; videos only
	Camera      string
}

func Kind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image"
	case ".mp4", ".m4v", ".mov":
		return "video"
	}
	return ""
}

func Probe(ctx context.Context, path string, loc *time.Location) (Info, error) {
	if Kind(path) == "video" {
		return probeVideo(ctx, path, loc)
	}
	return probeImage(path)
}

func WallClock(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC)
}
