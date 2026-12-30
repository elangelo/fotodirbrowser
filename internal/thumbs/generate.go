package thumbs

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
)

// Generate is the real GenerateFunc: vipsthumbnail for images, ffmpeg for videos.
func Generate(ctx context.Context, src Source, size Size, dst string) error {
	if src.Kind == "video" {
		if size != Thumb {
			return fmt.Errorf("videos only have a %s", Thumb)
		}
		// A frame 2 seconds in (the first frame is often black). For clips
		// shorter than that ffmpeg fails, so then take the very first frame.
		if err := videoFrame(ctx, src.AbsPath, "2", dst); err == nil {
			return nil
		}
		return videoFrame(ctx, src.AbsPath, "0", dst)
	}

	// vipsthumbnail reads a relative -o path as relative to the *photo's* folder.
	dst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	box := "x600>" // 600 px tall, width follows; ">" = only ever shrink
	if size == Preview {
		box = "2048>" // fits in 2048×2048
	}
	return run(exec.CommandContext(ctx, "vipsthumbnail", src.AbsPath, "--size", box, "-o", dst+"[Q=82]"))
}

func videoFrame(ctx context.Context, video, at, dst string) error {
	return run(exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y",
		"-ss", at, "-i", video, "-frames:v", "1", "-vf", "scale=-2:600", dst))
}

// run runs a command and puts whatever it printed into the error.
func run(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", cmd.Path, err, out)
	}
	return nil
}
