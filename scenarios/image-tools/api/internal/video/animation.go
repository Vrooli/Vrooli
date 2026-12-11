package video

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
)

const AnimationOperation = "video_export_animation"

type Animation struct {
	Format  string `json:"format"`
	StartMS int64  `json:"start_ms,omitempty"`
	EndMS   int64  `json:"end_ms,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	FPS     int    `json:"fps,omitempty"`
}

func (a Animation) layout() (width, height, fps int) {
	width, height, fps = a.Width, a.Height, a.FPS
	if width == 0 && height == 0 {
		width, height = 480, 270
	}
	if fps == 0 {
		fps = 12
	}
	return
}

func (a Animation) Validate() error {
	if a.Format != "gif" && a.Format != "apng" {
		return errors.New("animation format must be gif or apng")
	}
	if a.StartMS < 0 || a.EndMS < 0 || a.StartMS >= maxDurationMS ||
		a.EndMS > maxDurationMS || a.EndMS != 0 && a.EndMS <= a.StartMS {
		return errors.New("select a positive animation segment within the first two minutes")
	}
	width, height, fps := a.layout()
	if width < 16 || height < 16 || width > 640 || height > 640 || width*height > 640*480 || fps < 1 || fps > 24 {
		return errors.New("animation canvas must fit within 640×480 pixels by area at up to 24 fps")
	}
	return nil
}

func (t Tools) ExportAnimation(ctx context.Context, input, output string, request Animation, source Info) (Info, error) {
	if err := request.Validate(); err != nil {
		return Info{}, err
	}
	end := request.EndMS
	if end == 0 {
		end = source.DurationMS
	}
	duration := end - request.StartMS
	width, height, fps := request.layout()
	if end > source.DurationMS || end > maxDurationMS || duration < 250 || duration > 8_000 ||
		(duration*int64(fps)+999)/1000 > 96 {
		return Info{}, errors.New("animation requires a source segment from 250 ms to 8 seconds and at most 96 frames")
	}

	filter := fmt.Sprintf("trim=duration=%s,setpts=PTS-STARTPTS,fps=%d,format=rgb24,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1",
		seconds(duration), fps, width, height, width, height)
	args := append(editArgs(), editInput(input, request.StartMS)...)
	if request.Format == "gif" {
		graph := "[0:v:0]" + filter + ",split[frames][colors];" +
			"[colors]palettegen=stats_mode=diff[palette];" +
			"[frames][palette]paletteuse=dither=sierra2_4a:diff_mode=rectangle[video]"
		args = append(args, "-filter_complex_threads", "1", "-filter_complex", graph, "-map", "[video]", "-loop", "0")
	} else {
		args = append(args, "-map", "0:v:0", "-vf", filter, "-plays", "0", "-c:v", "apng")
	}
	args = append(args, "-an", "-threads:v", "1", "-map_metadata", "-1", "-map_chapters", "-1",
		"-fs", strconv.Itoa(MaxOutputBytes), "-f", request.Format, output)
	if err := run(ctx, t.ffmpeg, args, nil); err != nil {
		return Info{}, err
	}
	stat, err := os.Stat(output)
	if err != nil {
		return Info{}, err
	}
	if stat.Size() == 0 || stat.Size() >= MaxOutputBytes {
		return Info{}, errors.New("animated output exceeded its byte limit")
	}
	count, err := t.visitAnimation(ctx, output, request.Format, func([]byte) error { return nil })
	if err != nil {
		return Info{}, err
	}
	expected := int((duration*int64(fps) + 500) / 1000)
	if count < 2 || count > 96 || count < expected-1 || count > expected+1 {
		return Info{}, errors.New("encoded animation does not match the selected segment and frame rate")
	}
	return Info{Width: width, Height: height, Frames: count, DurationMS: int64(count) * 1000 / int64(fps)}, nil
}

func (t Tools) VisitAnimation(ctx context.Context, input, format string, visit func([]byte) error) error {
	_, err := t.visitAnimation(ctx, input, format, visit)
	return err
}

func (t Tools) visitAnimation(ctx context.Context, input, format string, visit func([]byte) error) (int, error) {
	if format != "gif" && format != "apng" {
		return 0, errors.New("unsupported generated animation format")
	}
	args := []string{"-v", "error", "-nostdin", "-xerror", "-max_alloc", "67108864", "-protocol_whitelist", "file",
		"-format_whitelist", format, "-codec_whitelist", "gif,apng,png", "-ignore_loop", "1",
		"-max_pixels", strconv.Itoa(640 * 480), "-i", input, "-map", "0:v:0", "-fps_mode", "passthrough"}
	frames := 0
	return t.decodeFrames(ctx, args, func(frame []byte) error {
		frames++
		if frames > 96 {
			return errors.New("animated output exceeds 96 frames")
		}
		return visit(frame)
	})
}
