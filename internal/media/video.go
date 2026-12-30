package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"time"
)

// ffprobeOutput holds the parts of ffprobe's JSON that we use.
type ffprobeOutput struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Tags      struct {
			Rotate string `json:"rotate"` // older ffmpeg versions only
		} `json:"tags"`
		SideData []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration float64 `json:"duration,string"` // ffprobe sends "3.000000", a string
		Tags     struct {
			CreationTime string `json:"creation_time"`
		} `json:"tags"`
	} `json:"format"`
}

func probeVideo(ctx context.Context, path string, loc *time.Location) (Info, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return Info{}, fmt.Errorf("ffprobe %s: %s", path, exitErr.Stderr)
		}
		return Info{}, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	var probe ffprobeOutput
	if err := json.Unmarshal(out, &probe); err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w", path, err)
	}

	info := Info{Kind: "video", Orientation: 1, Duration: probe.Format.Duration}

	for _, s := range probe.Streams {
		if s.CodecType != "video" {
			continue
		}
		info.Width, info.Height = s.Width, s.Height

		rotation := 0
		if len(s.SideData) > 0 {
			rotation = int(math.Round(s.SideData[0].Rotation))
		} else if s.Tags.Rotate != "" {
			rotation, _ = strconv.Atoi(s.Tags.Rotate)
		}
		if rotation == 90 || rotation == -90 || rotation == 270 || rotation == -270 {
			info.Width, info.Height = info.Height, info.Width
		}
		break // only the first video stream
	}

	if s := probe.Format.Tags.CreationTime; s != "" {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			info.TakenAt = WallClock(t, loc)
		}
	}
	return info, nil
}
