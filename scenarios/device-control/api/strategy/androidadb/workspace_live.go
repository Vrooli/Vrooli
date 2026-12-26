package androidadb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidvideo"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var ErrWorkspaceLiveCaptureUnavailable = strategy.ErrWorkspaceLiveCaptureUnavailable

// WorkspaceH264Picture aliases the strategy contract type.
type WorkspaceH264Picture = strategy.WorkspaceH264Picture

// CaptureWorkspaceH264Pictures assembles complete pictures from a newly
// opened device encoder. It does not enforce workspace display or lease
// authority; the owning session must do so before exposing any bytes.
// Raw screenrecord provides no frame timestamps, and the final partial picture
// is intentionally discarded when capture stops or fails.
func (a *Adapter) CaptureWorkspaceH264Pictures(ctx context.Context, display WorkspaceDisplay, publish func(WorkspaceH264Picture) error) error {
	if publish == nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	identity := a.semanticIdentityKey()
	plan := a.captureProfiles.plan(identity, strategy.CaptureProfileRequest{Transport: a.transport, Guest: false, LowSDK: false})
	profile := plan.Selected
	if profile.Mode != strategy.CaptureModeH264 {
		profile, _ = strategy.CaptureProfileByID("h264-1080")
		if a.transport == "wireless" {
			profile, _ = strategy.CaptureProfileByID("h264-720")
		}
	}
	width, height := workspaceLiveSizeCapped(display, profile.MaxSide)
	if width < 2 || height < 2 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	frames, bytes := 0, int64(0)
	started := time.Now()
	countPublish := func(picture WorkspaceH264Picture) error {
		frames++
		bytes += int64(len(picture.AnnexB))
		return publish(picture)
	}
	if a.pinnedGuest() != nil && width == display.Width && height == display.Height {
		err := a.captureGuestVideo(ctx, display, countPublish)
		a.captureProfiles.record(identity, profile.ID, frames, bytes, time.Since(started), 0, err != nil && ctx.Err() == nil)
		return err
	}
	raw, stop, err := a.startWorkspaceRecorder(ctx, "h264", width, height, profile.Bitrate)
	if err != nil {
		a.captureProfiles.record(identity, profile.ID, 0, 0, time.Since(started), 0, true)
		return err
	}
	defer stop()
	input, err := workspaceRecorderOutput(raw)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a.captureProfiles.record(identity, profile.ID, 0, 0, time.Since(started), 0, true)
		return err
	}
	err = assembleWorkspaceH264(ctx, input, display, countPublish)
	a.captureProfiles.record(identity, profile.ID, frames, bytes, time.Since(started), 0, err != nil && ctx.Err() == nil)
	return err
}

func assembleWorkspaceH264(ctx context.Context, input io.Reader, display WorkspaceDisplay, publish func(WorkspaceH264Picture) error) error {
	// The recorder writes each picture whole and is then silent until the
	// display changes. See NewLiveAnnexBReader for why that ends a picture.
	reader, release := androidvideo.NewLiveAnnexBReader(input, 4<<20, workspaceH264Quiet)
	defer release()
	assembler := androidvideo.NewAccessUnitAssembler(8 << 20)
	for {
		unit, err := assembler.ReadPicture(reader)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if err := publish(WorkspaceH264Picture{AnnexB: unit.AnnexB, Keyframe: unit.Keyframe, ReceivedAt: time.Now().UTC(), Width: display.Width, Height: display.Height}); err != nil {
			return err
		}
	}
}

const (
	workspaceLiveBoundary = "vrooli-android-live"
	workspaceLiveJPEGMax  = 8 << 20
	workspaceLiveMaxSide  = 1080
	workspaceLiveInterval = 85 * time.Millisecond
	// Longer than the gap between two pictures of a changing display at any
	// supported rate, and short enough that a still screen appears at once.
	workspaceH264Quiet            = 150 * time.Millisecond
	workspaceRecorderVendorPrefix = "Init wrapper sys mutex successful. Pid:"
)

// CaptureWorkspaceLive observes Android's standard non-secure screen mirror.
// This path leaves device power, settings, and the input lease untouched.
func (a *Adapter) CaptureWorkspaceLive(ctx context.Context, display WorkspaceDisplay, tv bool, publish func(strategy.Frame)) error {
	// Idle displays can emit a single H.264 access unit and then wait for
	// the screen to change. Use the adaptive planner: older routes prefer
	// framed pixels, modern routes prefer H.264, and measured pressure steps
	// down to a lower profile while retaining the last healthy choice.
	lowSDK := a.useFramedWorkspaceCapture(ctx)
	identity := a.semanticIdentityKey()
	plan := a.captureProfiles.plan(identity, strategy.CaptureProfileRequest{
		Transport: a.transport, TV: tv, Guest: a.pinnedGuest() != nil, LowSDK: lowSDK,
	})
	candidates := append([]strategy.CaptureProfile{plan.Selected}, plan.Fallbacks...)
	var lastErr error
	for _, profile := range candidates {
		if profile.Mode != strategy.CaptureModeFramed && profile.Mode != strategy.CaptureModeH264 {
			continue
		}
		frames, bytes := 0, int64(0)
		startedAt := time.Now()
		countPublish := func(frame strategy.Frame) {
			frames++
			bytes += int64(len(frame.Bytes))
			publish(frame)
		}
		if profile.Mode == strategy.CaptureModeFramed {
			started, err := a.captureFramedWorkspace(ctx, display, tv, profile, countPublish)
			failed := err != nil && ctx.Err() == nil
			if started || err == nil || ctx.Err() != nil {
				a.captureProfiles.record(identity, profile.ID, frames, bytes, time.Since(startedAt), 0, failed)
			}
			if started || ctx.Err() != nil {
				return err
			}
			if err != nil {
				a.captureProfiles.record(identity, profile.ID, 0, 0, time.Since(startedAt), 0, true)
				lastErr = err
			}
			continue
		}
		err := a.captureWorkspaceH264(ctx, display, profile, countPublish)
		if err == nil || ctx.Err() != nil {
			a.captureProfiles.record(identity, profile.ID, frames, bytes, time.Since(startedAt), 0, err != nil && ctx.Err() == nil)
			return err
		}
		a.captureProfiles.record(identity, profile.ID, frames, bytes, time.Since(startedAt), 0, err != nil && errors.Is(err, ErrWorkspaceLiveCaptureUnavailable))
		lastErr = err
		if !errors.Is(err, ErrWorkspaceLiveCaptureUnavailable) {
			return err
		}
	}
	if lastErr != nil {
		return lastErr
	}
	return ErrWorkspaceLiveCaptureUnavailable
}

func (a *Adapter) useFramedWorkspaceCapture(ctx context.Context) bool {
	// The private Android 36 guest can stall on its launcher when a new
	// decoder waits for the next access unit. Its local ADB pipe can carry
	// framed pixels at full guest resolution without a second video codec.
	if runner, ok := a.runner.(avdRunner); ok {
		return runner.pinnedTransport != "" && runnerGuest(runner.Runner) != nil
	}
	if (a.serial == "" && a.endpoint == "") || (a.transport != "usb" && a.transport != "wireless") {
		return false
	}
	// A TV's first shell transaction after wireless idle can need close to
	// a second. Keep the SDK check within the capture startup budget.
	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	output, err := a.runner.Run(probeCtx, "adb", a.args("shell", "getprop", "ro.build.version.sdk")...)
	sdk, parseErr := strconv.Atoi(strings.TrimSpace(string(output)))
	return err == nil && parseErr == nil && sdk > 0 && sdk <= 30
}

func (a *Adapter) startWorkspaceRecorder(ctx context.Context, format string, width, height, bitrate int) (io.ReadCloser, func(), error) {
	runner, ok := a.runner.(streamingRunner)
	if !ok || (a.serial == "" && a.endpoint == "") {
		return nil, nil, ErrWorkspaceLiveCaptureUnavailable
	}

	// EOF interrupts the shell's own recorder. Android's framed loop
	// ignores the time-limit flag, so bound it from the shell as well.
	watch := `read -r _ <&3; kill -INT "$child" 2>/dev/null`
	if format == "frames" {
		watch = `read -r -t 120 _ <&3; kill -INT "$child" 2>/dev/null; sleep 0.3; kill -KILL "$child" 2>/dev/null`
	}
	recorder := fmt.Sprintf(`exec 3<&0
screenrecord --output-format=%s --bit-rate 3000000 --time-limit 120 --size %dx%d - &
child=$!
trap 'kill -INT "$child" 2>/dev/null' EXIT
( %s ) &
watchdog=$!
wait "$child"
status=$?
kill "$watchdog" 2>/dev/null
exit "$status"`, format, width, height, watch)
	adbContext, stopADB := context.WithCancel(context.WithoutCancel(ctx))
	adb, err := runner.stream(adbContext, "adb", a.args("shell", "-T", recorder)...)
	if err != nil {
		stopADB()
		return nil, nil, ErrWorkspaceLiveCaptureUnavailable
	}
	stdin, err := adb.StdinPipe()
	if err != nil {
		stopADB()
		return nil, nil, ErrWorkspaceLiveCaptureUnavailable
	}
	raw, err := adb.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		stopADB()
		return nil, nil, ErrWorkspaceLiveCaptureUnavailable
	}
	if err := adb.Start(); err != nil {
		_ = stdin.Close()
		_ = raw.Close()
		stopADB()
		return nil, nil, ErrWorkspaceLiveCaptureUnavailable
	}
	stopOnCancel := context.AfterFunc(ctx, func() {
		_ = stdin.Close()
		_ = raw.Close()
	})
	return raw, func() {
		defer stopADB()
		stopOnCancel()
		_ = stdin.Close()
		_ = raw.Close()
		adbExited := make(chan struct{})
		go func() {
			_ = adb.Wait()
			close(adbExited)
		}()
		timer := time.NewTimer(500 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-adbExited:
		case <-timer.C:
			stopADB()
			<-adbExited
		}
	}, nil
}

func (a *Adapter) captureFramedWorkspace(ctx context.Context, display WorkspaceDisplay, tv bool, profile strategy.CaptureProfile, publish func(strategy.Frame)) (bool, error) {
	maxSide, bytesPerSecond := profile.MaxSide, profile.MaxBytesPerSecond
	if maxSide <= 0 {
		maxSide = 720
	}
	if bytesPerSecond <= 0 {
		bytesPerSecond = 8 << 20
	}
	quality := profile.JPEGQuality
	if quality <= 0 {
		quality = 75
	}
	width, height := workspaceLiveSizeCapped(display, maxSide)
	contentWidth, contentHeight := workspaceLiveContentSize(width, height, display)
	if contentWidth < 2 || contentHeight < 2 {
		return false, ErrWorkspaceLiveCaptureUnavailable
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	startup := time.AfterFunc(3*time.Second, cancel)
	defer startup.Stop()
	raw, stop, err := a.startWorkspaceRecorder(streamCtx, "frames", width, height, 3000000)
	if err != nil {
		return false, err
	}
	defer stop()
	reader, err := workspaceRecorderOutput(raw)
	if err != nil {
		return false, err
	}

	pixels := make([]byte, width*height*3)
	interval := max(workspaceLiveInterval, time.Duration(len(pixels))*time.Second/time.Duration(bytesPerSecond))
	content := image.NewRGBA(image.Rect(0, 0, contentWidth, contentHeight))
	offsetX, offsetY := (width-contentWidth)/2, (height-contentHeight)/2
	sent := false
	for streamCtx.Err() == nil {
		started := time.Now()
		if err := readWorkspaceRGBFrame(reader, width, height, pixels); err != nil {
			return sent, err
		}
		// Freshness must include conversion and JPEG encoding time, not just
		// the time spent waiting for the display guard after encoding.
		capturedAt := time.Now().UTC()
		startup.Stop()
		for y := 0; y < contentHeight; y++ {
			src := ((y+offsetY)*width + offsetX) * 3
			dst := y * content.Stride
			for range contentWidth {
				copy(content.Pix[dst:dst+3], pixels[src:src+3])
				content.Pix[dst+3] = 255
				src += 3
				dst += 4
			}
		}
		var jpegFrame bytes.Buffer
		if err := jpeg.Encode(&jpegFrame, content, &jpeg.Options{Quality: quality}); err != nil {
			return sent, ErrWorkspaceLiveCaptureUnavailable
		}
		if err := streamCtx.Err(); err != nil {
			return sent, err
		}
		publish(strategy.Frame{Width: display.Width, Height: display.Height, Scale: 1, Timestamp: capturedAt, MediaType: "image/jpeg", Bytes: jpegFrame.Bytes()})
		sent = true

		// Pace reads as well as JPEG encoding so the ADB pipe applies
		// backpressure when the display is changing quickly.
		if waiting := interval - time.Since(started); waiting > 0 {
			timer := time.NewTimer(waiting)
			select {
			case <-timer.C:
			case <-streamCtx.Done():
				timer.Stop()
			}
		}
	}
	return sent, streamCtx.Err()
}

// Some TV firmware emits a log line on the recorder's binary stdout. Strip
// only that bounded prefix and keep the first payload byte buffered.
func workspaceRecorderOutput(raw io.Reader) (*bufio.Reader, error) {
	reader := bufio.NewReaderSize(raw, 128)
	first, err := reader.Peek(1)
	if err != nil {
		return nil, ErrWorkspaceLiveCaptureUnavailable
	}
	if first[0] != workspaceRecorderVendorPrefix[0] {
		return reader, nil
	}
	line, err := reader.ReadSlice('\n')
	text := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
	pid, ok := strings.CutPrefix(text, workspaceRecorderVendorPrefix)
	if err != nil || !ok || len(line) > 64 || pid == "" || strings.Trim(pid, "0123456789") != "" {
		return nil, ErrWorkspaceLiveCaptureUnavailable
	}
	return reader, nil
}

func readWorkspaceRGBFrame(raw io.Reader, width, height int, pixels []byte) error {
	// AOSP screenrecord's framed output uses five little-endian uint32s:
	// remaining packet length, width, height, byte stride, and RGB_888 (3).
	var header [20]byte
	if _, err := io.ReadFull(raw, header[:]); err != nil ||
		binary.LittleEndian.Uint32(header[0:4]) != uint32(len(pixels)+16) ||
		binary.LittleEndian.Uint32(header[4:8]) != uint32(width) ||
		binary.LittleEndian.Uint32(header[8:12]) != uint32(height) ||
		binary.LittleEndian.Uint32(header[12:16]) != uint32(width*3) ||
		binary.LittleEndian.Uint32(header[16:20]) != 3 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	if _, err := io.ReadFull(raw, pixels); err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	return nil
}

func (a *Adapter) captureWorkspaceH264(ctx context.Context, display WorkspaceDisplay, profile strategy.CaptureProfile, publish func(strategy.Frame)) error {
	maxSide := profile.MaxSide
	if maxSide <= 0 {
		maxSide = workspaceLiveMaxSide
	}
	width, height := workspaceLiveSizeCapped(display, maxSide)
	contentWidth, contentHeight := workspaceLiveContentSize(width, height, display)
	if contentWidth < 2 || contentHeight < 2 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	bitrate := profile.Bitrate
	if bitrate <= 0 {
		bitrate = 3000000
	}
	raw, stop, err := a.startWorkspaceRecorder(ctx, "h264", width, height, bitrate)
	if err != nil {
		return err
	}
	defer stop()
	input, err := workspaceRecorderOutput(raw)
	if err != nil {
		return err
	}

	decoderArgs := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "h264", "-probesize", "32", "-analyzeduration", "0",
		"-flags", "low_delay", "-threads", "1", "-i", "pipe:0",
		"-an",
	}
	if contentWidth != width || contentHeight != height {
		crop := fmt.Sprintf("crop=%d:%d:%d:%d:exact=1", contentWidth, contentHeight, (width-contentWidth)/2, (height-contentHeight)/2)
		decoderArgs = append(decoderArgs, "-vf", crop)
	}
	decoderArgs = append(decoderArgs, "-c:v", "mjpeg", "-threads", "2", "-q:v", "5",
		"-flush_packets", "1", "-f", "mpjpeg", "-boundary_tag", workspaceLiveBoundary, "pipe:1")
	decoder := exec.CommandContext(ctx, hosttools.Binary("ffmpeg"), decoderArgs...)
	decoder.Stdin = input
	output, err := decoder.StdoutPipe()
	if err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer output.Close()
	if err := decoder.Start(); err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer func() {
		_ = raw.Close()
		_ = decoder.Process.Kill()
		_ = decoder.Wait()
	}()
	reader := multipart.NewReader(output, workspaceLiveBoundary)
	var last time.Time
	for ctx.Err() == nil {
		part, err := reader.NextRawPart()
		if err != nil {
			return ErrWorkspaceLiveCaptureUnavailable
		}
		// Drain unneeded encoder frames without allocating an image or
		// applying backpressure to the decoder during busy animations.
		if time.Since(last) < workspaceLiveInterval {
			n, err := io.Copy(io.Discard, io.LimitReader(part, workspaceLiveJPEGMax+1))
			if err != nil || n > workspaceLiveJPEGMax {
				return ErrWorkspaceLiveCaptureUnavailable
			}
			continue
		}
		frame, err := readWorkspaceLiveJPEG(part, contentWidth, contentHeight, display)
		if err != nil {
			return err
		}
		last = time.Now()
		publish(frame)
	}
	return ctx.Err()
}

func readWorkspaceLiveJPEG(part *multipart.Part, width, height int, display WorkspaceDisplay) (strategy.Frame, error) {
	if part.Header.Get("Content-Type") != "image/jpeg" {
		return strategy.Frame{}, ErrWorkspaceLiveCaptureUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(part, workspaceLiveJPEGMax+1))
	if err != nil || len(data) > workspaceLiveJPEGMax {
		return strategy.Frame{}, ErrWorkspaceLiveCaptureUnavailable
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != width || config.Height != height {
		return strategy.Frame{}, ErrWorkspaceLiveCaptureUnavailable
	}
	return strategy.Frame{Width: display.Width, Height: display.Height, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/jpeg", Bytes: data}, nil
}

func workspaceLiveSize(display WorkspaceDisplay) (int, int) {
	return workspaceLiveSizeCapped(display, workspaceLiveMaxSide)
}

func workspaceLiveSizeCapped(display WorkspaceDisplay, maxSide int) (int, int) {
	longest := max(display.Width, display.Height)
	if longest <= 0 {
		return 0, 0
	}
	capped := min(longest, maxSide)
	// Screenrecord's AVC encoder needs even dimensions. The closest even
	// pixel dimensions preserve the original aspect to within one pixel.
	round := func(side int) int {
		return int(2 * ((int64(side)*int64(capped) + int64(longest)) / (2 * int64(longest))))
	}
	return round(display.Width), round(display.Height)
}

// AOSP screenrecord centers an aspect-fit projection in the even AVC
// surface. Its single-precision arithmetic can leave a row or column of
// padding. Crop away that padding before mapping the canvas to Android input.
func workspaceLiveContentSize(width, height int, display WorkspaceDisplay) (int, int) {
	if width < 2 || height < 2 || display.Width < 1 || display.Height < 1 {
		return 0, 0
	}
	aspect := float32(display.Height) / float32(display.Width)
	if contentHeight := int(float32(width) * aspect); height > contentHeight {
		return width, contentHeight
	}
	return min(width, int(float32(height)/aspect)), height
}
