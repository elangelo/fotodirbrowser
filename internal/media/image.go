package media

import (
	"fmt"
	"image"
	_ "image/jpeg" // teaches image.DecodeConfig to read JPEG headers
	"io"
	"os"
	"strings"
	"time"

	"github.com/rwcarlsen/goexif/exif"
)

// exifLayout is how EXIF writes dates: "2020:01:01 23:30:00".
// Go layouts are written with the reference time Mon Jan 2 15:04:05 2006.
const exifLayout = "2006:01:02 15:04:05"

func probeImage(path string) (Info, error) {
	f, err := os.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return Info{}, fmt.Errorf("%s: %w", path, err)
	}
	info := Info{Kind: "image", Width: cfg.Width, Height: cfg.Height, Orientation: 1}

	// DecodeConfig read the start of the file; go back to the beginning for EXIF.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Info{}, err
	}
	x, err := exif.Decode(f)
	if err != nil {
		return info, nil // no EXIF is normal, not an error
	}

	if tag, err := x.Get(exif.Orientation); err == nil {
		if o, err := tag.Int(0); err == nil {
			info.Orientation = o
		}
	}
	if info.Orientation >= 5 && info.Orientation <= 8 {
		info.Width, info.Height = info.Height, info.Width // the photo is stored sideways
	}

	if s := exifString(x, exif.DateTimeOriginal); s != "" {
		if t, err := time.Parse(exifLayout, s); err == nil {
			info.TakenAt = t // no zone in the text, so Go makes it UTC: exactly the wall clock
		}
	}

	info.Camera = strings.TrimSpace(exifString(x, exif.Make) + " " + exifString(x, exif.Model))
	return info, nil
}

// exifString returns a text field from the EXIF data, or "" if it isn't there.
func exifString(x *exif.Exif, name exif.FieldName) string {
	tag, err := x.Get(name)
	if err != nil {
		return ""
	}
	s, err := tag.StringVal()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}
