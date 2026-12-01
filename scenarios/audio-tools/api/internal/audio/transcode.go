// Package audio provides ffmpeg-backed transformations. All functions
// require ffmpeg on $PATH; when it's missing they return
// ErrFFmpegMissing so handlers can map to connect.CodeFailedPrecondition.
// No silent passthrough — greenfield contract.
package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// ErrFFmpegMissing is returned when the ffmpeg binary cannot be found.
var ErrFFmpegMissing = errors.New("audio: ffmpeg not installed")

// ErrFfmpegExec is returned when ffmpeg is present but exits non-zero —
// almost always because the caller-supplied audio is unsupported/corrupt
// or the requested output format is invalid. It lets handlers map the
// failure to an actionable client-facing code (InvalidArgument) rather
// than flattening every ffmpeg rejection to a server-side Internal error.
// The underlying exec error (with ffmpeg's stderr tail) is wrapped so the
// caller still sees the concrete cause.
var ErrFfmpegExec = errors.New("audio: ffmpeg execution failed")

// ErrInvalidArgument marks requests the caller can fix: negative or
// non-finite time windows, empty merge sources, unsorted split
// boundaries, and similar parameter mistakes. Handlers map it to
// connect.CodeInvalidArgument instead of the opaque Internal error.
var ErrInvalidArgument = errors.New("audio: invalid argument")

var (
	ffmpegOnce       sync.Once
	ffmpegAvailable  bool
	ffprobeOnce      sync.Once
	ffprobeAvailable bool
)

func hasFfmpeg() bool {
	ffmpegOnce.Do(func() {
		_, err := exec.LookPath("ffmpeg")
		ffmpegAvailable = err == nil
	})
	return ffmpegAvailable
}

func hasFfprobe() bool {
	ffprobeOnce.Do(func() {
		_, err := exec.LookPath("ffprobe")
		ffprobeAvailable = err == nil
	})
	return ffprobeAvailable
}

// HasFfmpeg reports whether the ffmpeg binary is available on $PATH.
// The result is cached. The audioformat substrate uses this to gate its
// capability matrix and to choose the PCM fast-path over an ffmpeg decode.
func HasFfmpeg() bool { return hasFfmpeg() }

// HasFfprobe reports whether the ffprobe binary is available on $PATH.
// The result is cached.
func HasFfprobe() bool { return hasFfprobe() }

// seam: Runner is the ffmpeg-process seam (SEAMS.md row "audio.Runner").
// Production wires audio.DefaultRunner; tests wire mocks.FakeRunner.
//
// Runner is the seam tests substitute for ffmpeg/ffprobe invocation.
// Production uses os/exec; tests inject a fake to capture argv and
// inject canned stdout/err pairs without depending on a binary.
type Runner interface {
	Run(ctx context.Context, name string, stdin []byte, args ...string) (stdout []byte, err error)
}

// StderrRunner is the optional Runner extension for invocations whose real
// output is diagnostic text on stderr (loudnorm reports its pass-1/pass-2
// measurements there). Runner's stdout-only contract would discard it, so
// runners that do not implement StderrRunner simply produce no measurement;
// normalization treats that as unknown rather than fatal.
type StderrRunner interface {
	RunWithStderr(ctx context.Context, name string, stdin []byte, args ...string) (stdout, stderr []byte, err error)
}

// writerRunner streams structured FFmpeg output without retaining the report.
type writerRunner interface {
	RunToWriter(ctx context.Context, name string, stdin []byte, stdout io.Writer, args ...string) error
}

type execRunner struct{}

func (r execRunner) Run(ctx context.Context, name string, stdin []byte, args ...string) ([]byte, error) {
	stdout, _, err := r.RunWithStderr(ctx, name, stdin, args...)
	return stdout, err
}

func (execRunner) RunWithStderr(ctx context.Context, name string, stdin []byte, args ...string) ([]byte, []byte, error) {
	var stdout bytes.Buffer
	var stderr nativeDiagnostics
	var destination io.Writer = &stdout
	var capped *cappedOutput
	if budget := budgetFromContext(ctx); budget != nil {
		limit := int(budget.remaining.Load())
		if name == "ffprobe" {
			// Probe output is JSON metadata and has a separate allowance.
			const maxProbeBytes = 1 << 20
			limit = maxProbeBytes
		}
		var stop context.CancelFunc
		ctx, stop = context.WithCancel(ctx)
		defer stop()
		capped = &cappedOutput{budget: newOutputBudget(limit), stop: stop}
		destination = capped
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.Stdout, cmd.Stderr = destination, &stderr
	err := cmd.Run()
	output := stdout.Bytes()
	if capped != nil {
		if capped.err != nil {
			return nil, stderr.Bytes(), capped.err
		}
		output = capped.buffer
	}
	if err != nil {
		return output, stderr.Bytes(), fmt.Errorf("%s: %w: %s", name, err, stderr.String())
	}
	return output, stderr.Bytes(), nil
}

func (execRunner) RunToWriter(ctx context.Context, name string, stdin []byte, stdout io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr nativeDiagnostics
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", name, err, stderr.String())
	}
	return nil
}

func runFfmpegToWriter(ctx context.Context, stdin []byte, stdout io.Writer, args ...string) error {
	if !hasFfmpeg() {
		return ErrFFmpegMissing
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	full := append(ffmpegBaseArgsAt("error"), args...)
	var err error
	if r, ok := DefaultRunner.(writerRunner); ok {
		err = r.RunToWriter(ctx, "ffmpeg", stdin, stdout, full...)
	} else {
		var report []byte
		report, err = DefaultRunner.Run(ctx, "ffmpeg", stdin, full...)
		if err == nil {
			_, err = stdout.Write(report)
		}
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w: %w", ErrFfmpegExec, err)
	}
	return nil
}

// DefaultRunner is the production Runner used by every Transcode/Trim/
// Volume/etc. call. Tests overwrite it (via t.Cleanup) to substitute a
// fake without touching the real ffmpeg binary.
var DefaultRunner Runner = execRunner{}

// SetFfmpegAvailableForTest seeds the package-private ffmpeg/ffprobe
// presence cache. Tests in other packages can use this together with
// swapping DefaultRunner to exercise runFfmpeg/runFfprobe paths without
// requiring the binaries on $PATH. Returns a restorer the caller must
// invoke (typically via t.Cleanup) to put the cache back.
//
// This is the documented seam referenced from docs/internal/SEAMS.md
// under "audio handler tests".
//
// The capability cache is force-detected before snapshotting so the
// restorer returns the host's real binaries. Consuming the sync.Once
// without probing would pin "missing" for every later real-binary test.
func SetFfmpegAvailableForTest(ffmpeg, ffprobe bool) func() {
	_ = hasFfmpeg()
	_ = hasFfprobe()
	prevFfmpeg, prevFfprobe := ffmpegAvailable, ffprobeAvailable
	ffmpegAvailable = ffmpeg
	ffprobeAvailable = ffprobe
	return func() {
		ffmpegAvailable = prevFfmpeg
		ffprobeAvailable = prevFfprobe
	}
}

// ffmpegBaseArgs are the global flags every invocation carries:
//
//   - -nostdin keeps ffmpeg from competing with `-i pipe:0` for the
//     process's standard input (interactive command parsing). Required
//     for pipe-driven use on headless hosts and Windows.
//   - -hide_banner suppresses the build banner so headless/CI logs (and
//     the stderr tail we attach to errors) stay readable.
//   - -y overwrites outputs without prompting (defensive: today we write
//     to pipe:1, but any future temp-file output path must not block on a
//     TTY question).
//   - -loglevel error keeps the captured stderr terse.
var ffmpegBaseArgs = []string{"-nostdin", "-hide_banner", "-y", "-loglevel", "error"}

// runFfmpeg runs ffmpeg with the given args; stdin is the input payload.
// Returns stdout (the transformed audio) or an error joining the exit
// status and stderr tail.
//
// A transform that exits 0 but emits nothing is a failure: some ffmpeg
// filter graphs (notably an acrossfade longer than the source) report
// success while writing an empty stream. Returning that as a successful
// transform would hand the caller silent data loss.
func runFfmpeg(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	out, stderr, err := runFfmpegAt(ctx, input, "error", args...)
	if err != nil {
		return out, err
	}
	if len(out) == 0 {
		detail := strings.TrimSpace(string(stderr))
		if detail == "" {
			detail = "no diagnostic output"
		}
		return nil, fmt.Errorf("%w: ffmpeg produced empty audio (%s)", ErrFfmpegExec, detail)
	}
	return out, nil
}

// runFfmpegCapture is runFfmpeg plus ffmpeg's stderr, which loudnorm uses
// for its measurement report. Runners that do not implement StderrRunner
// yield a nil stderr instead of an error; callers treat measurement as
// best-effort.
func runFfmpegCapture(ctx context.Context, input []byte, args ...string) ([]byte, []byte, error) {
	// loudnorm/ebur128 emit their reports at info level, which the default
	// error level would suppress.
	return runFfmpegAt(ctx, input, "info", args...)
}

func runFfmpegAt(ctx context.Context, input []byte, logLevel string, args ...string) ([]byte, []byte, error) {
	if !hasFfmpeg() {
		return nil, nil, ErrFFmpegMissing
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	full := append(ffmpegBaseArgsAt(logLevel), args...)
	var stdout, stderr []byte
	var err error
	if r, ok := DefaultRunner.(StderrRunner); ok {
		stdout, stderr, err = r.RunWithStderr(ctx, "ffmpeg", input, full...)
	} else {
		stdout, err = DefaultRunner.Run(ctx, "ffmpeg", input, full...)
	}
	if err != nil {
		// Cancellation/deadline is the caller's own signal, not an ffmpeg
		// rejection. Surface it as such so handlers map it to
		// Canceled/DeadlineExceeded rather than InvalidArgument.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, stderr, fmt.Errorf("%w: %w", ctxErr, err)
		}
		// ffmpeg is installed but rejected the job. Wrap with the
		// ErrFfmpegExec sentinel (keeping the underlying cause in the
		// chain) so handlers can surface an actionable InvalidArgument
		// instead of a bare Internal error.
		return nil, stderr, fmt.Errorf("%w: %w", ErrFfmpegExec, err)
	}
	if budget := budgetFromContext(ctx); budget != nil {
		if err := budget.use(len(stdout)); err != nil {
			return nil, stderr, err
		}
	}
	if err := CompleteStreamedWAV(stdout); err != nil {
		return nil, stderr, err
	}
	return stdout, stderr, nil
}

// ffmpegBaseArgsAt copies the global flags with the log level replaced.
// ffmpeg honours the last -loglevel it parses, so callers that need logs
// (measurement passes) override rather than duplicate the flag.
func ffmpegBaseArgsAt(level string) []string {
	out := append([]string{}, ffmpegBaseArgs...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "-loglevel" {
			out[i+1] = level
			break
		}
	}
	return out
}

// Transcode pipes audio through ffmpeg to produce the requested
// sample rate / channels / format. Sensible defaults: 16 kHz mono WAV.
func Transcode(ctx context.Context, audio []byte) ([]byte, error) {
	return runFfmpeg(ctx, audio,
		"-i", "pipe:0",
		"-ar", "16000",
		"-ac", "1",
		"-f", "wav",
		"pipe:1",
	)
}

// TranscodeOpts lets handlers parameterise sample-rate/channels/bitrate.
// The input format is auto-detected by ffmpeg; use TranscodeWithInput when
// the caller declares it explicitly.
func TranscodeOpts(ctx context.Context, audio []byte, format string, sampleRate, channels, bitrate int) ([]byte, error) {
	return TranscodeWithInput(ctx, audio, "", format, sampleRate, channels, bitrate)
}

// TranscodeWithInput is TranscodeOpts plus a declared input format.
// inFormat is an AudioFormat short-code ("" = let ffmpeg probe the
// bytes). When set, the matching demuxer is forced ahead of `-i pipe:0`
// so formats ffmpeg cannot reliably probe from a pipe (e.g. raw ADTS
// AAC) still decode.
func TranscodeWithInput(ctx context.Context, audio []byte, inFormat, outFormat string, sampleRate, channels, bitrate int) ([]byte, error) {
	switch {
	case sampleRate < 0 || sampleRate > 768000:
		return nil, fmt.Errorf("%w: sample_rate must be between 0 (passthrough) and 768000", ErrInvalidArgument)
	case channels < 0 || channels > 64:
		return nil, fmt.Errorf("%w: channels must be between 0 (passthrough) and 64", ErrInvalidArgument)
	case bitrate < 0 || bitrate > 1_000_000_000:
		return nil, fmt.Errorf("%w: bitrate must be between 0 (format default) and 1000000000", ErrInvalidArgument)
	}
	if outFormat == "" {
		outFormat = "wav"
	}
	args := append(inputFormatArgs(inFormat), "-i", "pipe:0")
	if sampleRate > 0 {
		args = append(args, "-ar", fmt.Sprint(sampleRate))
	}
	if channels > 0 {
		args = append(args, "-ac", fmt.Sprint(channels))
	}
	if bitrate > 0 {
		args = append(args, "-b:a", fmt.Sprint(bitrate))
	}
	args = append(args, "-f", muxerFor(outFormat), "pipe:1")
	return runFfmpeg(ctx, audio, args...)
}

// ChangeSpeed applies pitch-preserving audio tempo adjustment and returns WAV.
// This is used when a local synthesis backend has no native speed parameter.
func ChangeSpeed(ctx context.Context, audio []byte, speed float64) ([]byte, error) {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.5 || speed > 4 {
		return nil, fmt.Errorf("%w: speed must be between 0.5 and 4", ErrInvalidArgument)
	}
	if speed == 1 {
		return append([]byte(nil), audio...), nil
	}
	remaining := speed
	filters := make([]string, 0, 2)
	for remaining > 2 {
		filters = append(filters, "atempo=2")
		remaining /= 2
	}
	filters = append(filters, "atempo="+strconv.FormatFloat(remaining, 'f', -1, 64))
	return runFfmpeg(ctx, audio,
		"-i", "pipe:0",
		"-map", "0:a:0",
		"-filter:a", strings.Join(filters, ","),
		"-f", "wav",
		"pipe:1",
	)
}

// CompleteStreamedWAV replaces the open-ended RIFF lengths ffmpeg and PyAV
// use for pipes. Other formats and finite WAV files pass through.
func CompleteStreamedWAV(wav []byte) error {
	if !isRIFFWAV(wav) || binary.LittleEndian.Uint32(wav[4:8]) != math.MaxUint32 {
		return nil
	}
	if uint64(len(wav)-8) > math.MaxUint32 {
		return fmt.Errorf("%w: transformed WAV exceeds RIFF size limit", ErrFfmpegExec)
	}
	data, err := findWAVData(wav)
	if err != nil {
		return err
	}
	available := uint64(len(wav) - data.offset - 8)
	if available == 0 || data.size == 0 {
		return fmt.Errorf("%w: WAV has no audio samples", ErrFfmpegExec)
	}
	if data.size == math.MaxUint32 {
		binary.LittleEndian.PutUint32(wav[data.offset+4:data.offset+8], uint32(available))
	} else if uint64(data.size) > available {
		return fmt.Errorf("%w: invalid WAV data chunk size", ErrFfmpegExec)
	}
	binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
	return nil
}

func isRIFFWAV(wav []byte) bool {
	return len(wav) >= 12 && string(wav[:4]) == "RIFF" && string(wav[8:12]) == "WAVE"
}

type wavData struct {
	offset     int
	size       uint32
	sampleRate uint32
	blockAlign uint16
}

func findWAVData(wav []byte) (wavData, error) {
	var data wavData
	for offset := 12; offset+8 <= len(wav); {
		tag := string(wav[offset : offset+4])
		chunkSize := binary.LittleEndian.Uint32(wav[offset+4 : offset+8])
		if tag == "data" {
			data.offset, data.size = offset, chunkSize
			return data, nil
		}
		if chunkSize == math.MaxUint32 {
			return wavData{}, fmt.Errorf("%w: unknown size in WAV %q chunk", ErrFfmpegExec, tag)
		}
		next := offset + 8 + int(chunkSize) + int(chunkSize&1)
		if next <= offset || next > len(wav) {
			return wavData{}, fmt.Errorf("%w: invalid WAV %q chunk size", ErrFfmpegExec, tag)
		}
		if tag == "fmt " && chunkSize >= 16 {
			data.sampleRate = binary.LittleEndian.Uint32(wav[offset+12 : offset+16])
			data.blockAlign = binary.LittleEndian.Uint16(wav[offset+20 : offset+22])
		}
		offset = next
	}
	return wavData{}, fmt.Errorf("%w: transformed WAV has no data chunk", ErrFfmpegExec)
}
