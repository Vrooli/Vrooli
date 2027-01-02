package video

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os/exec"
	"strconv"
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
	return t.transformFrames(ctx, input, output, fps, clipBatch{maxFrames: maxFrames, lookahead: maxFrames}, worker)
}

type clipBatch struct {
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

	var audio string
	if source.HasAudio && !batch.mute {
		audio = "aresample=async=1:first_pts=0,apad"
	}
	return t.renderFrames(ctx, input, output, fps, 0, audio, func(s *frameStream) (int, error) {
		if err := s.start(t.frameEncoder(s.ctx, s.path, fps)); err != nil {
			return 0, err
		}
		x := frameExchange{clipBatch: batch, frameStream: s}
		return x.run(t, input, fps, worker(s.ctx))
	})
}

type frameExchange struct {
	clipBatch
	*frameStream
	requests  io.WriteCloser
	responses io.Reader
	tail      [continuationTail][]byte
	sent      int
}

func (x *frameExchange) run(t Tools, input string, fps int, worker *exec.Cmd) (count int, err error) {
	var log processLogTail
	worker.Stderr = &log
	if x.requests, err = worker.StdinPipe(); err != nil {
		return 0, err
	}
	defer x.requests.Close()
	if x.responses, err = worker.StdoutPipe(); err != nil {
		return 0, err
	}
	if err = worker.Start(); err != nil {
		return 0, err
	}
	defer func() {
		stopProcess(x.cancel, worker)
		if err != nil {
			err = fmt.Errorf("transform frames: %w (worker: %s)", err, log)
		}
	}()
	filter := fmt.Sprintf("fps=%d,pad=ceil(iw/2)*2:ceil(ih/2)*2", fps)
	count, err = t.visitFrames(x.ctx, input, filter, x.send)
	if err != nil {
		return 0, err
	}
	if err = x.flush(); err != nil {
		return 0, err
	}
	if err = finishFrameWorker(worker, x.responses); err != nil {
		return 0, fmt.Errorf("frame worker failed: %w", err)
	}
	return count + x.appendFrames, nil
}

func (x *frameExchange) send(frame []byte) error {
	if x.sent == 0 || x.appendFrames > 0 {
		geometry, err := png.DecodeConfig(bytes.NewReader(frame))
		if err != nil {
			return err
		}
		size := image.Pt(geometry.Width, geometry.Height)
		if x.sent != 0 && size != x.size {
			return errors.New("source geometry changed within the clip")
		}
		x.size = size
	}
	if x.appendFrames > 0 {
		// Pass the source through and retain only the tail needed by continuation.
		x.tail[x.sent%len(x.tail)] = frame
		x.sent++
		_, err := x.pipe.Write(frame)
		return err
	}
	x.sent++
	if x.maxFrames > 0 && x.sent > x.maxFrames {
		return fmt.Errorf("this clip profile accepts at most %d frames at the requested frame rate", x.maxFrames)
	}
	if err := writePacket(x.requests, frame); err != nil {
		return fmt.Errorf("send frame to worker: %w", err)
	}
	if x.sent <= x.lookahead {
		return nil
	}
	return x.receive()
}

func readWorkerFrame(r io.Reader, size image.Point) ([]byte, error) {
	frame, err := readPacket(r)
	if err != nil {
		return nil, fmt.Errorf("read frame from worker: %w", err)
	}
	g, err := png.DecodeConfig(bytes.NewReader(frame))
	if err != nil || image.Pt(g.Width, g.Height) != size {
		return nil, errors.New("worker returned an invalid PNG or changed frame geometry")
	}
	return frame, nil
}

func (x *frameExchange) receive() error {
	frame, err := readWorkerFrame(x.responses, x.size)
	if err != nil {
		return err
	}
	_, err = x.pipe.Write(frame)
	return err
}

func (x *frameExchange) flush() error {
	pending := min(x.sent, x.lookahead)
	if x.appendFrames > 0 {
		if x.sent < len(x.tail) {
			return fmt.Errorf("continuation needs at least %d frames at the selected frame rate", len(x.tail))
		}
		for i := range x.tail {
			if err := writePacket(x.requests, x.tail[(x.sent+i)%len(x.tail)]); err != nil {
				return err
			}
		}
		pending = x.appendFrames
	}
	if err := x.requests.Close(); err != nil {
		return err
	}
	for range pending {
		if err := x.receive(); err != nil {
			return err
		}
	}
	return nil
}

func finishFrameWorker(worker *exec.Cmd, responses io.Reader) error {
	var extra [1]byte
	if _, err := io.ReadFull(responses, extra[:]); !errors.Is(err, io.EOF) {
		return errors.New("worker emitted excess or unreadable output")
	}
	return worker.Wait()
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
