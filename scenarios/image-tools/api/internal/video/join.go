package video

import (
	"image-tools/internal/opid"

	"context"
	"fmt"
	"strconv"
	"strings"
)

const JoinOperation = opid.VideoJoin

// Join defines the square-pixel canvas and constant frame rate of two
// consecutive source clips. Content is fitted inside the canvas.
type Join struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	FPS    int `json:"fps"`
}

func (j Join) Validate() error {
	if j.Width == 0 || j.Height == 0 || j.FPS == 0 {
		return fmt.Errorf("joining clips requires width, height and fps")
	}
	return (Edit{Width: j.Width, Height: j.Height, FPS: j.FPS}).Validate()
}

// JoinClips normalizes both sources and encodes the joined timeline once.
// Audio is padded with silence or clipped to each normalized segment.
func (t Tools) JoinClips(ctx context.Context, first, next, output string, join Join, firstInfo, nextInfo Info) (Info, error) {
	if err := join.Validate(); err != nil {
		return Info{}, err
	}
	if firstInfo.DurationMS <= 0 || nextInfo.DurationMS <= 0 ||
		firstInfo.DurationMS+nextInfo.DurationMS > maxDurationMS {
		return Info{}, fmt.Errorf("joined clips must have a combined duration of at most %d seconds", maxDurationMS/1000)
	}
	audio := firstInfo.HasAudio || nextInfo.HasAudio
	var filters []string
	var frames int64
	toSamples := func(n int64) int64 { return (n*48_000 + int64(join.FPS)/2) / int64(join.FPS) }
	for i, clip := range []Info{firstInfo, nextInfo} {
		count := max(1, (clip.DurationMS*int64(join.FPS)+500)/1000)
		frames += count
		// The display aspect includes the source pixel aspect ratio. Fit it
		// on both axes before assigning square output pixels and letterboxing.
		filters = append(filters, fmt.Sprintf(
			"[%d:v:0]setpts=PTS-STARTPTS,fps=%d:eof_action=pass,scale=w='max(2,trunc(min(%d,%d*dar)/2)*2)':h='max(2,trunc(min(%d,%d/dar)/2)*2)',setsar=1,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,format=yuv420p,tpad=stop_mode=clone:stop=-1,trim=end_frame=%d[v%d]",
			i, join.FPS, join.Width, join.Height, join.Height, join.Width, join.Width, join.Height, count, i))
		if audio {
			head := "anullsrc=r=48000:cl=stereo"
			if clip.HasAudio {
				head = fmt.Sprintf("[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_rates=48000:channel_layouts=stereo,apad", i)
			}
			// Derive the sample count from cumulative video frames so
			// rounding never drifts across the join.
			samples := toSamples(frames) - toSamples(frames-count)
			filters = append(filters, fmt.Sprintf("%s,atrim=end_sample=%d,asetpts=N/SR/TB[a%d]", head, samples, i))
		}
	}
	filters = append(filters, fmt.Sprintf("[v0][v1]concat=n=2:v=1:a=0,setpts=N/(%d*TB)[video]", join.FPS))
	args := append(editArgs(), editInput(first, 0)...)
	args = append(args, editInput(next, 0)...)
	if audio {
		filters = append(filters, "[a0][a1]concat=n=2:v=0:a=1[audio]")
	}
	args = append(args, "-filter_complex_threads", "1", "-filter_complex", strings.Join(filters, ";"), "-map", "[video]")
	if audio {
		args = append(args, "-map", "[audio]", "-c:a", "aac", "-ac", "2", "-b:a", "160k")
	}
	args = appendVideoEncoding(append(args, "-r", strconv.Itoa(join.FPS)))
	args = appendMP4Output(args, output)
	if err := runCommand(ctx, t.ffmpegCommand(ctx, args...), nil); err != nil {
		return Info{}, err
	}
	result, err := t.probeRender(ctx, output)
	if err != nil {
		return Info{}, err
	}
	if result.Frames != int(frames) || result.AverageRate != strconv.Itoa(join.FPS)+"/1" ||
		result.Width != join.Width || result.Height != join.Height || result.HasAudio != audio {
		return Info{}, fmt.Errorf("joined video does not match the requested timeline")
	}
	return result, nil
}
