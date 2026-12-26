package media

import (
	"fmt"
	"image"
	_ "image/jpeg" // teaches image.DecodeConfig to read JPEG headers
	"os"
)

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
	return info, nil
}
