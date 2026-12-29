package thumbs

import (
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// makeVideo writes a short test clip with ffmpeg, or skips the test.
func makeVideo(t *testing.T, seconds string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	p := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi",
		"-i", "testsrc=duration="+seconds+":size=320x240:rate=25",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", p).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, out)
	}
	return p
}

func TestGenerateVideo(t *testing.T) {
	for _, seconds := range []string{"3", "1"} { // 1 s is shorter than the 2 s frame
		t.Run(seconds+"s", func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "out.jpg")
			src := Source{AbsPath: makeVideo(t, seconds), Kind: "video"}
			if err := Generate(t.Context(), src, Thumb, dst); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			cfg, err := jpeg.DecodeConfig(f)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Height != 600 || cfg.Width != 800 {
				t.Errorf("got %dx%d, want 800x600", cfg.Width, cfg.Height)
			}
		})
	}
}

func TestGenerateImage(t *testing.T) {
	if _, err := exec.LookPath("vipsthumbnail"); err != nil {
		t.Skip("vipsthumbnail not installed (sudo apt install libvips-tools)")
	}
	srcPath, err := filepath.Abs("../../docs/example/2020/2020-01-01/black-sedan-parked-under-tree-1841120.jpg")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		size       Size
		maxW, maxH int
	}{
		{Thumb, 0, 600},
		{Preview, 2048, 2048},
	} {
		t.Run(string(tc.size), func(t *testing.T) {
			dst := filepath.Join(t.TempDir(), "out.jpg")
			if err := Generate(t.Context(), Source{AbsPath: srcPath, Kind: "image"}, tc.size, dst); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(dst)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			cfg, err := jpeg.DecodeConfig(f)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Height > tc.maxH || (tc.maxW > 0 && cfg.Width > tc.maxW) {
				t.Errorf("got %dx%d, too big for %s", cfg.Width, cfg.Height, tc.size)
			}
			t.Logf("%s: %dx%d", tc.size, cfg.Width, cfg.Height)
		})
	}

	// A relative destination must land in the current directory, not next to the photo.
	t.Run("relative destination", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := Generate(t.Context(), Source{AbsPath: srcPath, Kind: "image"}, Thumb, "out.jpg"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat("out.jpg"); err != nil {
			t.Fatal(err)
		}
	})
}
