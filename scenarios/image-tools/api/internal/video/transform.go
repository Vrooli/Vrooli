package video

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	corestorage "github.com/vrooli/api-core/storage"
)

// ErrFrameCleanup means temporary video bytes could not be confirmed removed.
// Callers must not retry a render over uncertain scratch or publish its output.
var ErrFrameCleanup = errors.New("video frame render cleanup failed")

// TransformFrames runs one worker for a whole clip. The worker exchanges
// big-endian length-prefixed PNG frames, one output for each input. Input is
// normalized to the explicit output rate before inference. The caller owns
// model admission, source and output review, and publication.
func (t Tools) TransformFrames(ctx context.Context, input, output string, fps int, worker func(context.Context) *exec.Cmd) (Info, error) {
	return t.transformFrames(ctx, input, output, fps, clipBatch{}, worker)
}

// TransformFramesBounded limits the actual decoded frames without buffering the
// clip, even when container duration metadata is inaccurate.
func (t Tools) TransformFramesBounded(ctx context.Context, input, output string, fps, maxFrames int, worker func(context.Context) *exec.Cmd) (Info, error) {
	if maxFrames < 1 || maxFrames > maxStreamFrames {
		return Info{}, errors.New("invalid video streaming frame limit")
	}
	return t.transformFrames(ctx, input, output, fps, clipBatch{maxFrames: maxFrames}, worker)
}

// TransformFramesWithLookahead lets a streaming worker wait for the next
// input frame before emitting its current output. Closing input flushes the tail.
func (t Tools) TransformFramesWithLookahead(ctx context.Context, input, output string, fps int, worker func(context.Context) *exec.Cmd) (Info, error) {
	return t.transformFrames(ctx, input, output, fps, clipBatch{lookahead: 1}, worker)
}

// TransformClipBatch gives the worker the bounded clip before reading its
// output. Frame count, dimensions, timing and audio use the streaming checks.
func (t Tools) TransformClipBatch(ctx context.Context, input, output string, fps, maxFrames int, worker func(context.Context) *exec.Cmd) (Info, error) {
	if maxFrames < 1 || maxFrames > 49 {
		return Info{}, errors.New("invalid video batch frame limit")
	}
	return t.transformFrames(ctx, input, output, fps, clipBatch{limit: maxFrames}, worker)
}

type clipBatch struct {
	limit        int
	maxFrames    int
	appendFrames int
	lookahead    int
	mute         bool
}

func (t Tools) transformFrames(ctx context.Context, input, output string, fps int, batch clipBatch, worker func(context.Context) *exec.Cmd) (info Info, err error) {
	if fps < 1 || fps > 60 {
		return Info{}, errors.New("frame transform requires a rate between 1 and 60")
	}
	source, err := t.Probe(ctx, input)
	if err != nil {
		return Info{}, err
	}
	if batch.appendFrames > 0 && (source.DurationMS > 30_000 ||
		min(source.Width, source.Height) < 128 || max(source.Width, source.Height) > 832) {
		return Info{}, errors.New("continuation requires a clip up to 30 seconds with edges from 128 to 832 pixels")
	}

	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return Info{}, err
		}
		return Info{}, errors.New("frame transform requires an unused output path")
	}
	defer func() {
		if err != nil {
			if cleanupErr := corestorage.RemoveFile(output); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("%w: %w", ErrFrameCleanup, cleanupErr))
			}
		}
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	filter := fmt.Sprintf("fps=%d,pad=ceil(iw/2)*2:ceil(ih/2)*2", fps)
	processor := worker(ctx)
	var workerLog processLogTail
	processor.Stderr = &workerLog
	requests, err := processor.StdinPipe()
	if err != nil {
		return Info{}, err
	}
	responses, err := processor.StdoutPipe()
	if err != nil {
		_ = requests.Close()
		return Info{}, err
	}
	if err := processor.Start(); err != nil {
		return Info{}, err
	}
	defer stopProcess(cancel, processor)

	audio := source.HasAudio && !batch.mute
	videoOutput := output
	if audio {
		// The final frame count is only known after the worker finishes. Encode
		// video first so the audio mux can use its exact duration rather than
		// FFmpeg's -shortest packet boundary.
		dir, mkdirErr := corestorage.CreateTempDir(filepath.Dir(output), ".video-audio-")
		if mkdirErr != nil {
			return Info{}, mkdirErr
		}
		defer func() {
			if cleanupErr := corestorage.RemoveTree(dir); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("%w: %w", ErrFrameCleanup, cleanupErr))
			}
		}()
		videoOutput = filepath.Join(dir, "video.mp4")
	}
	encoder := t.frameEncoder(ctx, videoOutput, fps)
	var encoderLog bytes.Buffer
	encoder.Stderr = &limitedBuffer{buffer: &encoderLog, remaining: 4096}
	encodeInput, err := encoder.StdinPipe()
	if err != nil {
		return Info{}, err
	}
	if err := encoder.Start(); err != nil {
		return Info{}, err
	}
	defer stopProcess(cancel, encoder)

	var width, height, sent int
	var tail [continuationTail][]byte
	receiveFrame := func() error {
		processed, err := readPacket(responses)
		if err != nil {
			return fmt.Errorf("read frame from worker: %w", err)
		}
		geometry, err := png.DecodeConfig(bytes.NewReader(processed))
		if err != nil || geometry.Width != width || geometry.Height != height {
			return errors.New("worker returned an invalid PNG or changed frame geometry")
		}
		_, err = encodeInput.Write(processed)
		return err
	}
	count, err := t.visitFrames(ctx, input, filter, func(frame []byte) error {
		if width == 0 || batch.appendFrames > 0 {
			geometry, err := png.DecodeConfig(bytes.NewReader(frame))
			if err != nil {
				return err
			}
			if width != 0 && (geometry.Width != width || geometry.Height != height) {
				return errors.New("source geometry changed within the clip")
			}
			width, height = geometry.Width, geometry.Height
		}
		if batch.appendFrames > 0 {
			tail[sent%len(tail)] = frame
			sent++
			_, err := encodeInput.Write(frame)
			return err
		}
		sent++
		if batch.maxFrames > 0 && sent > batch.maxFrames {
			return fmt.Errorf("this clip profile accepts at most %d frames at the requested frame rate", batch.maxFrames)
		}
		if batch.limit > 0 && sent > batch.limit {
			return fmt.Errorf("this clip profile accepts at most %d frames at the requested frame rate", batch.limit)
		}
		if err := writePacket(requests, frame); err != nil {
			return fmt.Errorf("send frame to worker: %w", err)
		}
		if batch.limit > 0 || sent <= batch.lookahead {
			return nil
		}
		return receiveFrame()
	})
	if err == nil && batch.appendFrames > 0 {
		if count < len(tail) {
			err = fmt.Errorf("continuation needs at least %d frames at the selected frame rate", len(tail))
		} else {
			for i := range tail {
				if err = writePacket(requests, tail[(count+i)%len(tail)]); err != nil {
					break
				}
			}
		}
	}
	if err == nil {
		err = requests.Close()
	}
	pending := min(count, batch.lookahead)
	if batch.limit > 0 {
		pending = count
	}
	if batch.appendFrames > 0 {
		pending = batch.appendFrames
	}
	if err == nil {
		for range pending {
			if err = receiveFrame(); err != nil {
				break
			}
		}
	}
	if err != nil {
		cancel()
		_ = processor.Wait()
		_ = encoder.Wait()
		return Info{}, fmt.Errorf("transform frames: %w (worker: %s; encoder: %s)", err, string(workerLog), encoderLog.String())
	}
	var extra [1]byte
	if _, err := io.ReadFull(responses, extra[:]); !errors.Is(err, io.EOF) {
		return Info{}, errors.New("worker emitted excess or unreadable output")
	}
	if err := processor.Wait(); err != nil {
		return Info{}, fmt.Errorf("frame worker failed: %w: %s", err, string(workerLog))
	}

	if err := encodeInput.Close(); err != nil {
		return Info{}, err
	}
	if err := encoder.Wait(); err != nil {
		return Info{}, fmt.Errorf("encode processed clip: %w: %s", err, encoderLog.String())
	}
	if audio {
		if err := t.muxFrameAudio(ctx, videoOutput, input, output, count+batch.appendFrames, fps, 0, "aresample=async=1:first_pts=0,apad"); err != nil {
			return Info{}, err
		}
	}
	return t.verifyFrameRender(ctx, output, count+batch.appendFrames, fps, width, height, audio)
}

// muxFrameAudio uses the number of frames actually emitted by the worker.
// The copied video is not encoded a second time.
func (t Tools) muxFrameAudio(ctx context.Context, video, source, output string, count, fps int, startMS int64, audioFilter string) error {
	duration := strconv.FormatFloat(float64(count)/float64(fps), 'f', 9, 64)
	args := []string{"-v", "error", "-nostdin", "-n", "-xerror", "-max_alloc", "67108864", "-i", video}
	args = append(args, editInput(source, startMS)...)
	args = append(args, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy",
		"-af", audioFilter, "-c:a", "aac", "-ac", "2", "-b:a", "160k", "-t", duration)
	if err := runCommand(ctx, t.ffmpegCommand(ctx, appendMP4Output(args, output)...), nil); err != nil {
		return fmt.Errorf("mux processed clip audio: %w", err)
	}
	return nil
}

func (t Tools) verifyFrameRender(ctx context.Context, output string, count, fps, width, height int, audio bool) (Info, error) {
	result, err := t.probeRender(ctx, output)
	if err != nil {
		return Info{}, err
	}
	// Allow one frame of rounding and AAC priming around the container duration.
	expected := int64(count) * 1000 / int64(fps)
	tolerance := int64(1000/fps + 25)
	if result.DurationMS < expected-tolerance || result.DurationMS > expected+tolerance ||
		result.Frames != count || result.Width != width || result.Height != height || result.HasAudio != audio {
		return Info{}, errors.New("encoded clip does not match the processed frames")
	}
	return result, nil
}

func stopProcess(cancel context.CancelFunc, cmd *exec.Cmd) {
	if cmd.ProcessState == nil {
		cancel()
		_ = cmd.Wait()
	}
}

func (t Tools) frameEncoder(ctx context.Context, output string, fps int) *exec.Cmd {
	args := []string{"-v", "error", "-nostdin", "-n", "-xerror", "-max_alloc", "67108864",
		"-f", "image2pipe", "-framerate", strconv.Itoa(fps), "-c:v", "png", "-threads", "1", "-i", "pipe:0"}
	args = append(args, "-map", "0:v:0", "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2")
	args = appendVideoEncoding(args)
	return exec.CommandContext(ctx, t.ffmpeg, appendMP4Output(args, output)...)
}

func writePacket(w io.Writer, data []byte) error {
	if len(data) == 0 || len(data) > maxFrameBytes {
		return errors.New("invalid frame packet size")
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func readPacket(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || size > maxFrameBytes {
		return nil, errors.New("invalid frame packet size")
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return data, err
}
