package androidadb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"mime/multipart"
	"os/exec"
	"strconv"
	"time"

	"device-control/strategy"
)

var ErrWorkspaceLiveCaptureUnavailable = errors.New("Android live encoder is unavailable")

const (
	workspaceLiveBoundary = "vrooli-android-live"
	workspaceLiveJPEGMax  = 8 << 20
	workspaceLiveMaxSide  = 1080
	workspaceLiveInterval = 85 * time.Millisecond
)

// CaptureWorkspaceLive observes Android's standard non-secure screen mirror.
// This path leaves device power, settings, and the input lease untouched.
func (a *Adapter) CaptureWorkspaceLive(ctx context.Context, display WorkspaceDisplay, publish func(strategy.Frame)) error {
	runner, ok := a.runner.(streamingRunner)
	if !ok || (a.serial == "" && a.endpoint == "") {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	width, height := workspaceLiveSize(display)
	if width < 2 || height < 2 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	size := strconv.Itoa(width) + "x" + strconv.Itoa(height)

	// Keep the shell's stdin attached. EOF asks the shell to interrupt only
	// its child recorder. The stock limit is a second cleanup bound if ADB
	// loses the shell without delivering EOF.
	recorder := fmt.Sprintf(`exec 3<&0
screenrecord --output-format=h264 --bit-rate 3000000 --time-limit 120 --size %s - &
child=$!
trap 'kill -INT "$child" 2>/dev/null' EXIT
( read -r _ <&3; kill -INT "$child" 2>/dev/null ) &
watchdog=$!
wait "$child"
status=$?
kill "$watchdog" 2>/dev/null
exit "$status"`, size)
	adbContext, stopADB := context.WithCancel(context.WithoutCancel(ctx))
	defer stopADB()
	adb, err := runner.stream(adbContext, "adb", a.args("shell", "-T", recorder)...)
	if err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	stdin, err := adb.StdinPipe()
	if err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer stdin.Close()
	raw, err := adb.StdoutPipe()
	if err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer raw.Close()

	decoderArgs := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "h264", "-probesize", "32", "-analyzeduration", "0",
		"-flags", "low_delay", "-threads", "1", "-i", "pipe:0",
		"-an",
	}
	contentWidth, contentHeight := workspaceLiveContentSize(width, height, display)
	if contentWidth < 2 || contentHeight < 2 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	if contentWidth != width || contentHeight != height {
		crop := fmt.Sprintf("crop=%d:%d:%d:%d:exact=1", contentWidth, contentHeight, (width-contentWidth)/2, (height-contentHeight)/2)
		decoderArgs = append(decoderArgs, "-vf", crop)
	}
	decoderArgs = append(decoderArgs, "-c:v", "mjpeg", "-threads", "2", "-q:v", "5",
		"-flush_packets", "1", "-f", "mpjpeg", "-boundary_tag", workspaceLiveBoundary, "pipe:1")
	decoder := exec.CommandContext(ctx, "ffmpeg", decoderArgs...)
	decoder.Stdin = raw
	output, err := decoder.StdoutPipe()
	if err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer output.Close()
	if err := decoder.Start(); err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer func() {
		_ = decoder.Process.Kill()
		_ = decoder.Wait()
	}()
	if err := adb.Start(); err != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	adbExited := make(chan struct{})
	defer func() {
		_ = stdin.Close()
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
	longest := max(display.Width, display.Height)
	if longest <= 0 {
		return 0, 0
	}
	capped := min(longest, workspaceLiveMaxSide)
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
	aspect := float32(display.Height) / float32(display.Width)
	if contentHeight := int(float32(width) * aspect); height > contentHeight {
		return width, contentHeight
	}
	return min(width, int(float32(height)/aspect)), height
}
