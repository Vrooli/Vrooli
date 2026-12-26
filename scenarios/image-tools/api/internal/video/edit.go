// Package video runs bounded local video operations over managed media files.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"

	"image-tools/internal/opid"
)

const (
	EditOperation  = opid.VideoEdit
	MaxInputBytes  = 128 << 20
	MaxOutputBytes = 128 << 20
	maxDurationMS  = 120_000
	maxExtendMS    = 30_000
	maxDimension   = 1920
	maxPixels      = 1920 * 1088 // allow aligned decoder buffers
)

// Edit is a timeline segment and its transforms. Missing dimensions preserve
// size, missing end means source end, and extension freezes the final frame.
type Edit struct {
	StartMS         int64            `json:"start_ms,omitempty"`
	EndMS           int64            `json:"end_ms,omitempty"`
	ExtendMS        int64            `json:"extend_ms,omitempty"`
	Width           int              `json:"width,omitempty"`
	Height          int              `json:"height,omitempty"`
	FPS             int              `json:"fps,omitempty"`
	Deblur          bool             `json:"deblur,omitempty"`
	Denoise         bool             `json:"denoise,omitempty"`
	Sharpen         bool             `json:"sharpen,omitempty"`
	Mute            bool             `json:"mute,omitempty"`
	FrameOperations []FrameOperation `json:"frame_operations,omitempty"`
	OverlayImage    image.Image      `json:"-"`
	Speed           float64          `json:"speed,omitempty"`
	Interpolate     bool             `json:"interpolate,omitempty"`
	Reverse         bool             `json:"reverse,omitempty"`
	Stabilize       bool             `json:"stabilize,omitempty"`
	CRF             int              `json:"crf,omitempty"`
}

// An omitted end continues to the last frame.
func validInterval(start, end, limit int64) bool {
	return start >= 0 && start < limit && (end == 0 || end > start && end <= limit)
}

func (e Edit) retimed() bool { return e.Speed != 0 && e.Speed != 1 }

func (e Edit) Validate() error {
	if !validInterval(e.StartMS, e.EndMS, maxDurationMS) {
		return fmt.Errorf("trim must select a positive segment within the first %d ms", maxDurationMS)
	}
	if e.ExtendMS < 0 || e.ExtendMS > maxExtendMS {
		return fmt.Errorf("extension must be between 0 and %d ms", maxExtendMS)
	}
	for _, d := range []int{e.Width, e.Height} {
		if d != 0 && (d < 2 || d > maxDimension || d%2 != 0) {
			return fmt.Errorf("dimensions must be even and between 2 and %d", maxDimension)
		}
	}
	if (e.Width == 0) != (e.Height == 0) {
		return fmt.Errorf("width and height must be specified together")
	}
	if e.Width*e.Height > maxPixels {
		return fmt.Errorf("output canvas exceeds %d pixels", maxPixels)
	}
	return e.validatePlayback()
}

func (e Edit) validatePlayback() error {
	if e.FPS < 0 || e.FPS > 60 {
		return fmt.Errorf("frame rate must be between 1 and 60 when specified")
	}
	if e.Speed != 0 && !(e.Speed >= 0.5 && e.Speed <= 2) {
		return fmt.Errorf("playback speed must be between 0.5 and 2")
	}
	if e.FPS == 0 && (e.Interpolate || e.Reverse || e.retimed()) {
		return fmt.Errorf("retiming, reversing or interpolating requires an explicit output frame rate")
	}
	if e.CRF != 0 && (e.CRF < 16 || e.CRF > 35) {
		return fmt.Errorf("compression CRF must be between 16 and 35")
	}
	return validateFrameOperations(e.FPS, e.FrameOperations)
}

type Tools struct {
	ffmpeg    string
	ffprobe   string
	ffmpegDir string
}

func Discover() (Tools, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return Tools{}, fmt.Errorf("local video requires ffmpeg: %w", err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return Tools{}, fmt.Errorf("local video requires ffprobe: %w", err)
	}
	return Tools{ffmpeg: ffmpeg, ffprobe: ffprobe}, nil
}

type stream struct {
	CodecType   string `json:"codec_type"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Frames      string `json:"nb_frames"`
	Codec       string `json:"codec_name"`
	AverageRate string `json:"avg_frame_rate"`
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

// Info describes the encoded primary video stream and its container.
type Info struct {
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	DurationMS    int64  `json:"duration_ms"`
	HasAudio      bool   `json:"has_audio"`
	Frames        int    `json:"frames,omitempty"`
	VideoCodec    string `json:"video_codec,omitempty"`
	AudioCodec    string `json:"audio_codec,omitempty"`
	AverageRate   string `json:"average_frame_rate,omitempty"`
	Stabilization string `json:"stabilization,omitempty"`
}

var inputOptions = []string{
	"-protocol_whitelist", "file",
	"-format_whitelist", "mov,matroska,webm",
	"-codec_whitelist", "h264,hevc,av1,vp8,vp9,aac,opus,vorbis,mp3,alac",
	"-max_pixels", strconv.Itoa(maxPixels),
	"-threads", "2",
}

func (t Tools) Probe(ctx context.Context, path string) (Info, error) {
	args := []string{"-v", "error", "-max_alloc", "67108864", "-probesize", "8388608", "-analyzeduration", "5000000"}
	args = append(args, inputOptions...)
	args = append(args, "-show_entries", "stream=codec_type,codec_name,width,height,nb_frames,avg_frame_rate:stream_disposition=attached_pic:format=duration", "-of", "json", "-i", path)
	var output bytes.Buffer
	if err := run(ctx, t.ffprobe, args, &output); err != nil {
		return Info{}, err
	}
	var probe struct {
		Streams []stream `json:"streams"`
		Format  struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output.Bytes(), &probe); err != nil {
		return Info{}, fmt.Errorf("decode video probe: %w", err)
	}
	duration, err := strconv.ParseFloat(probe.Format.Duration, 64)
	if err != nil || !(duration > 0 && duration <= float64(maxDurationMS+maxExtendMS)/1000) {
		return Info{}, fmt.Errorf("video requires a finite duration of at most %d seconds", (maxDurationMS+maxExtendMS)/1000)
	}
	info := Info{DurationMS: int64(duration*1000 + 0.5)}
	for _, stream := range probe.Streams {
		switch stream.CodecType {
		case "video":
			if stream.Disposition.AttachedPic != 0 || info.Width != 0 ||
				!validFrameGeometry(stream.Width, stream.Height) {
				return Info{}, fmt.Errorf("video requires one bounded motion stream")
			}
			info.Width, info.Height = stream.Width, stream.Height
			info.Frames, _ = strconv.Atoi(stream.Frames)
			info.VideoCodec = stream.Codec
			if stream.AverageRate != "0/0" {
				info.AverageRate = stream.AverageRate
			}
		case "audio":
			if !info.HasAudio {
				info.AudioCodec = stream.Codec
			}
			info.HasAudio = true
		}
	}
	if info.Width == 0 {
		return Info{}, fmt.Errorf("no video stream found")
	}
	return info, nil
}

// Render runs a single decode/filter/encode pass and verifies the finished MP4.
// Both paths must be absolute paths inside the caller's private work directory.
func (t Tools) Render(ctx context.Context, input, output string, edit Edit, source Info) (Info, error) {
	if err := edit.Validate(); err != nil {
		return Info{}, err
	}

	if err := edit.validateAttachment(); err != nil {
		return Info{}, err
	}
	segment, duration, err := edit.timeline(source)
	if err != nil {
		return Info{}, err
	}
	var stabilize stabilization
	if edit.Stabilize {
		stabilize, err = t.stabilization(ctx, input, output, edit.StartMS, segment, source)
		if err != nil {
			return Info{}, err
		}
		if stabilize.directory != "" {
			defer corestorage.RemoveTree(stabilize.directory)
			t.ffmpegDir = stabilize.directory
		}
	}
	args := edit.filters(input, segment, duration, stabilize.filter)
	audio := edit.audioFilter(segment, source.HasAudio)
	var result Info
	if len(edit.FrameOperations) != 0 {
		result, err = t.renderFrameOperations(ctx, args, input, output, edit, audio)
	} else {
		result, err = t.encodeEdit(ctx, args, output, edit, duration, audio)
	}
	result.Stabilization = stabilize.method
	return result, err
}

func (edit Edit) validateAttachment() error {
	if edit.UsesOverlayImage() != (edit.OverlayImage != nil) {
		return fmt.Errorf("image overlays require one decoded attachment")
	}
	if edit.OverlayImage != nil {
		bounds := edit.OverlayImage.Bounds()
		return ValidateStillAttachmentSize(bounds.Dx(), bounds.Dy())
	}
	return nil
}

func (edit Edit) timeline(source Info) (segment, duration int64, err error) {
	end := edit.EndMS
	if end == 0 {
		end = source.DurationMS
	}
	if end > min(source.DurationMS, maxDurationMS) || end <= edit.StartMS {
		return 0, 0, fmt.Errorf("trim must select an existing segment of the video")
	}
	segment = end - edit.StartMS
	duration = segment
	if edit.Speed != 0 {
		duration = int64(math.Round(float64(segment) / edit.Speed))
	}
	if duration+edit.ExtendMS > maxDurationMS+maxExtendMS {
		return 0, 0, fmt.Errorf("edited video exceeds the %d second duration limit", (maxDurationMS+maxExtendMS)/1000)
	}
	for _, op := range edit.FrameOperations {
		if op.StartMS >= duration+edit.ExtendMS {
			return 0, 0, fmt.Errorf("overlay at %d ms starts outside the edited clip", op.StartMS)
		}
	}
	return segment, duration, edit.checkBuffers(source, segment, duration)
}

// Limit buffered transforms against the output canvas before starting
// stabilization or loading any frames.
func (edit Edit) checkBuffers(source Info, segment, duration int64) error {
	width, height := source.Width, source.Height
	if edit.Width != 0 {
		width, height = edit.Width, edit.Height
	}
	if edit.Reverse && (max(segment, duration) > 8000 || duration*int64(edit.FPS) > 96_000 ||
		((width+1)&^1)*((height+1)&^1) > 1280*720) {
		return fmt.Errorf("reverse buffers up to 8 seconds and 96 retimed frames at 720p by area")
	}
	if edit.Interpolate && (width*height > 1280*720 || duration > 16_000 || duration < 500 || min(width, height) < 32) {
		return fmt.Errorf("motion interpolation requires a segment from 0.5 to 16 seconds and a canvas between 32 pixels per edge and 720p by area")
	}
	return nil
}

func (edit Edit) filters(input string, segment, duration int64, stabilize string) []string {
	filters := []string{"trim=duration=" + seconds(segment), "setpts=PTS-STARTPTS"}
	if stabilize != "" {
		filters = append(filters, stabilize)
	}
	if edit.Denoise {
		filters = append(filters, "hqdn3d")
	}
	if edit.retimed() {
		filters = append(filters, "settb=AVTB", "setpts=PTS/"+strconv.FormatFloat(edit.Speed, 'f', -1, 64))
	}
	if edit.FPS != 0 && !edit.Interpolate {
		filters = append(filters, fmt.Sprintf("fps=%d", edit.FPS))
	}
	var graph string
	if edit.Deblur {
		graph = deblurGraph(filters)
		filters = nil
	}
	if edit.Width != 0 {
		filters = append(filters, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2", edit.Width, edit.Height),
			fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2", edit.Width, edit.Height))
	} else {
		filters = append(filters, "pad=ceil(iw/2)*2:ceil(ih/2)*2")
	}
	if edit.Sharpen {
		filters = append(filters, "unsharp=5:5:0.8:5:5:0")
	}
	if edit.Interpolate {
		// The motion filter needs lookahead beyond the last real frame.
		filters = append(filters, "tpad=stop_mode=clone:stop_duration=2",
			fmt.Sprintf("minterpolate=fps=%d:mi_mode=mci:mc_mode=aobmc:vsbmc=1", edit.FPS),
			"trim=duration="+seconds(duration))
	}
	if edit.Reverse {
		filters = append(filters, "reverse")
	}
	if edit.ExtendMS > 0 {
		filters = append(filters, "tpad=stop_mode=clone:stop_duration="+seconds(edit.ExtendMS))
	}

	args := append(editArgs(), editInput(input, edit.StartMS)...)
	if graph != "" {
		args = append(args, "-filter_complex_threads", "1", "-filter_complex",
			graph+strings.Join(filters, ",")+"[video]", "-map", "[video]")
	} else {
		args = append(args, "-map", "0:v:0", "-vf", strings.Join(filters, ","))
	}
	return args
}

func (edit Edit) audioFilter(segment int64, available bool) string {
	if edit.Mute || !available {
		return ""
	}
	audioFilter := "aresample=async=1:first_pts=0"
	if edit.Reverse {
		audioFilter += ",apad=whole_dur=" + seconds(segment)
	}
	audioFilter += ",atrim=end=" + seconds(segment)
	if edit.Reverse {
		audioFilter += ",areverse"
	}
	if edit.retimed() {
		audioFilter += ",atempo=" + strconv.FormatFloat(edit.Speed, 'f', -1, 64)
	}
	return audioFilter + ",apad"
}

func (t Tools) encodeEdit(ctx context.Context, args []string, output string, edit Edit, duration int64, audioFilter string) (Info, error) {
	args = appendVideoEncodingCRF(args, edit.CRF)
	if audioFilter != "" {
		// This render already has an explicit -t below. Using -shortest as
		// well can stop AAC one packet before the video ends.
		args = appendAudioCodec(args, "0:a:0", audioFilter)
	}
	args = append(args, "-t", seconds(duration+edit.ExtendMS))
	args = appendMP4Output(args, output)
	if err := runCommand(ctx, t.ffmpegCommand(ctx, args...), nil); err != nil {
		return Info{}, err
	}
	result, err := t.probeRender(ctx, output)
	if err != nil {
		return Info{}, err
	}
	if result.HasAudio != (audioFilter != "") {
		return Info{}, fmt.Errorf("encoded audio does not match the requested edit")
	}
	if edit.Width != 0 && (result.Width != edit.Width || result.Height != edit.Height) {
		return Info{}, fmt.Errorf("encoded dimensions do not match the requested edit")
	}
	return result, nil
}

func (t Tools) ffmpegCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, t.ffmpeg, args...)
	cmd.Dir = t.ffmpegDir
	if t.ffmpegDir != "" {
		cmd.Env = append(cmd.Environ(), "OMP_NUM_THREADS=2")
	}
	return cmd
}

func editArgs() []string {
	return []string{"-v", "error", "-nostdin", "-n", "-xerror", "-max_alloc", "67108864", "-filter_threads", "1"}
}

func editInput(input string, start int64) []string {
	return append(append([]string{}, inputOptions...), "-ss", seconds(start), "-i", input)
}

func appendAudioEncoding(args []string, stream, filter string) []string {
	return append(appendAudioCodec(args, stream, filter), "-shortest")
}

func appendAudioCodec(args []string, stream, filter string) []string {
	return append(args, "-map", stream, "-af", filter, "-c:a", "aac", "-ac", "2", "-b:a", "160k")
}

func appendVideoEncoding(args []string) []string {
	return appendVideoEncodingCRF(args, 0)
}

func appendVideoEncodingCRF(args []string, crf int) []string {
	if crf == 0 {
		crf = 20
	}
	return append(args, "-c:v", "libx264", "-threads:v", "2", "-preset", "veryfast", "-crf", strconv.Itoa(crf),
		"-pix_fmt", "yuv420p", "-maxrate", "8M", "-bufsize", "16M")
}

func appendMP4Output(args []string, output string) []string {
	return append(args, "-map_metadata", "-1", "-map_chapters", "-1",
		"-fs", strconv.Itoa(MaxOutputBytes), "-movflags", "+faststart", "-f", "mp4", output)
}

func (t Tools) probeRender(ctx context.Context, output string) (Info, error) {
	stat, err := os.Stat(output)
	if err != nil {
		return Info{}, err
	}
	if stat.Size() >= MaxOutputBytes {
		return Info{}, fmt.Errorf("encoded video reached the %d byte output limit", MaxOutputBytes)
	}
	return t.Probe(ctx, output)
}

// deblurGraph derives the point spread function from the first frame's geometry.
// The Gaussian kernel and noise floor are held constant across the clip, and
// FFmpeg reuses the first impulse transform for all subsequent frames.
func deblurGraph(pre []string) string {
	// Isolate filters from decoder reference frames. FFmpeg 6 can otherwise
	// feed the restored pixels back into later H.264 inter frames.
	const gaussian = "geq=lum='255*exp(-((X-floor(W/2))^2+(Y-floor(H/2))^2)/2)*lte(abs(X-floor(W/2)),5)*lte(abs(Y-floor(H/2)),5)':cb=128:cr=128"
	return "[0:v:0]" + strings.Join(pre, ",") + ",format=yuv420p,copy,split[frames][geometry];" +
		"[geometry]trim=end_frame=1," + gaussian + "[kernel];" +
		"[frames][kernel]deconvolve=planes=1:impulse=first:noise=0.015,"
}

func seconds(ms int64) string {
	return fmt.Sprintf("%d.%03d", ms/1000, ms%1000)
}

func run(ctx context.Context, program string, args []string, output *bytes.Buffer) error {
	return runCommand(ctx, exec.CommandContext(ctx, program, args...), output)
}

func runCommand(ctx context.Context, cmd *exec.Cmd, output *bytes.Buffer) error {
	var diagnostic bytes.Buffer
	cmd.Stderr = &limitedBuffer{buffer: &diagnostic, remaining: 4096}
	if output != nil {
		cmd.Stdout = &limitedBuffer{buffer: output, remaining: 256 << 10}
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %w: %s", cmd.Path, err, strings.TrimSpace(diagnostic.String()))
	}
	return nil
}

type limitedBuffer struct {
	buffer    *bytes.Buffer
	remaining int
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	n := min(len(p), w.remaining)
	w.buffer.Write(p[:n])
	w.remaining -= n
	return len(p), nil
}

// processLogTail retains the final diagnostics from a verbose tool within a
// fixed byte budget. The terminal error can follow minutes of progress logs.
type processLogTail []byte

func (log *processLogTail) Write(p []byte) (int, error) {
	const limit = 4096
	if len(p) >= limit {
		*log = append((*log)[:0], p[len(p)-limit:]...)
		return len(p), nil
	}
	if overflow := len(*log) + len(p) - limit; overflow > 0 {
		copy(*log, (*log)[overflow:])
		*log = (*log)[:len(*log)-overflow]
	}
	*log = append(*log, p...)
	return len(p), nil
}
