package audio

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	crossfadePreflightTimeout = 30 * time.Second
	microsPerSecond           = int64(time.Second / time.Microsecond)
	// Match the maximum accepted by FFmpeg 6's acrossfade nb_samples option.
	maxCrossfadeSamples = 214748364
)

// crossfadeSamples proves every source has decoded audio beyond the requested
// overlap. FFmpeg's container durations can be absent or include padding.
func crossfadeSamples(ctx context.Context, paths, formats []string, seconds float64) (int64, error) {
	rounded := math.Round(seconds * float64(microsPerSecond))
	if rounded < 1 || rounded > float64(math.MaxInt64/int64(time.Microsecond)-microsPerSecond) {
		return 0, fmt.Errorf("%w: crossfade_seconds is outside the supported time range", ErrInvalidArgument)
	}
	fade := int64(rounded)
	ctx, cancel := context.WithTimeout(ctx, crossfadePreflightTimeout)
	defer cancel()

	var mixRate, overlap int64
	for i, path := range paths {
		var format string
		if i < len(formats) {
			format = formats[i]
		}
		frames, rate, err := decodedAudioPrefix(ctx, path, format, fade+microsPerSecond)
		if err != nil {
			return 0, fmt.Errorf("validate crossfade source %d: %w", i, err)
		}
		if i == 0 {
			mixRate = rate
			n := math.Round(float64(fade) * float64(rate) / float64(microsPerSecond))
			if n < 1 || n > maxCrossfadeSamples {
				return 0, fmt.Errorf("%w: crossfade_seconds is outside the supported sample range at %d Hz", ErrInvalidArgument, rate)
			}
			overlap = int64(n)
		}
		duration := float64(frames) / float64(rate)
		effective := float64(overlap) / float64(mixRate)
		if duration <= math.Max(seconds, effective) {
			return 0, fmt.Errorf("%w: crossfade_seconds (%g) must be shorter than source %d (%g s decoded)",
				ErrInvalidArgument, seconds, i, duration)
		}
	}
	return overlap, nil
}

// decodedAudioPrefix counts native PCM samples from short frame reports. Only
// the prefix can reach the report muxer. Restamping from sample count excludes
// gaps and offsets in the container timeline from the proof.
func decodedAudioPrefix(ctx context.Context, path, format string, maxMicros int64) (samples, rate int64, err error) {
	filter := fmt.Sprintf("%s,atrim=end=%dus,asetnsamples=n=4096:p=0", decodedSampleClock, maxMicros)
	args := append(inputFormatArgs(format), "-protocol_whitelist", "file", "-xerror", "-i", path,
		"-map", "0:a:0")
	return readDecodedAudioClock(ctx, nil, args, filter)
}

const decodedSampleClock = "asettb=1/sr,asetpts=N"

// readDecodedAudioClock streams small packet reports instead of buffering
// decoded audio or depending on container duration metadata.
func readDecodedAudioClock(ctx context.Context, input []byte, inputArgs []string, filter string) (samples, rate int64, err error) {
	args := append(inputArgs, "-af", filter, "-c:a", "pcm_s16le", "-f", "framecrc", "pipe:1")
	runCtx, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = writer.CloseWithError(runFfmpegToWriter(runCtx, input, writer, args...))
	}()
	defer func() {
		cancel()
		_ = reader.Close()
		<-done
	}()

	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := scanner.Text()
		if value, ok := strings.CutPrefix(line, "#sample_rate 0: "); ok {
			rate, err = strconv.ParseInt(value, 10, 64)
			if err != nil || rate <= 0 {
				return 0, 0, fmt.Errorf("%w: ffmpeg reported an invalid sample rate", ErrFfmpegExec)
			}
		} else if strings.HasPrefix(line, "0,") {
			fields := strings.SplitN(line, ",", 5)
			if len(fields) < 5 {
				return 0, 0, fmt.Errorf("%w: ffmpeg reported an incomplete audio frame", ErrFfmpegExec)
			}
			pts, err := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
			if err != nil || pts != samples {
				return 0, 0, fmt.Errorf("%w: decoded audio changed sample geometry or did not have a continuous sample clock", ErrInvalidArgument)
			}
			count, err := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64)
			if err != nil || count <= 0 || count > math.MaxInt64-samples {
				return 0, 0, fmt.Errorf("%w: ffmpeg reported an invalid audio frame duration", ErrFfmpegExec)
			}
			samples += count
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}
	if rate == 0 || samples == 0 {
		return 0, 0, fmt.Errorf("%w: ffmpeg decoded no audio samples", ErrInvalidArgument)
	}
	return samples, rate, nil
}
