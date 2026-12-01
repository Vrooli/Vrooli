package audioformat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"audio-tools/internal/audio"
)

// canonicalDecodeArgs builds the ffmpeg argv that decodes ANY container
// (ffmpeg auto-detects the input format from the byte stream) into the
// canonical STT representation written to stdout. Decode-only: no filters,
// to keep the untrusted-input attack surface minimal.
func canonicalDecodeArgs() []string {
	return []string{
		"-y", "-loglevel", "error",
		"-i", "pipe:0",
		"-f", "s16le",
		"-ar", fmt.Sprint(CanonicalSampleRate),
		"-ac", fmt.Sprint(CanonicalChannels),
		"pipe:1",
	}
}

// Normalize converts a whole-file (batch) audio buffer to the canonical
// STT representation (16-bit LE PCM, mono, 16 kHz).
//
//   - codec==CodecPCMS16LE → fast-path: the bytes are already canonical,
//     returned unchanged with no ffmpeg invocation.
//   - any other codec → one-shot ffmpeg decode via the Runner seam.
//   - ffmpeg absent for a non-PCM codec → ErrFfmpegRequired (the caller
//     turns this into a capability decision; the substrate never returns
//     undecoded bytes pretending to be PCM).
func (e *Engine) Normalize(ctx context.Context, codec Codec, in []byte) ([]byte, error) {
	return e.normalize(ctx, codec, in, 0)
}

// NormalizeBounded decodes a complete short upload or fails when its PCM
// exceeds maxPCMBytes. It prepares indexed containers for a nonseekable pipe
// and cancels FFmpeg instead of retaining oversized output.
func (e *Engine) NormalizeBounded(ctx context.Context, codec Codec, in []byte, maxPCMBytes int) ([]byte, error) {
	return e.normalize(ctx, codec, in, maxPCMBytes)
}

func (e *Engine) normalize(ctx context.Context, codec Codec, in []byte, maxPCMBytes int) ([]byte, error) {
	if codec.IsCanonicalPCM() {
		if maxPCMBytes > 0 && len(in) > maxPCMBytes {
			return nil, ErrPCMOutputLimit
		}
		return in, nil
	}
	if codec == CodecUnknown {
		return nil, ErrUnknownFormat
	}
	if !e.hasFfmpeg() {
		return nil, ErrFfmpegRequired
	}
	args := canonicalDecodeArgs()
	if maxPCMBytes > 0 {
		if isISOBaseMedia(in) {
			indexed := bytes.NewReader(in)
			prepared, err := PreparePCMDecodeSource(indexed, indexed, indexed.Size())
			if err != nil {
				return nil, err
			}
			in, err = io.ReadAll(prepared)
			if err != nil {
				return nil, fmt.Errorf("audio-tools/audioformat: read prepared source: %w", err)
			}
		}
		ctx = audio.WithOutputLimit(ctx, maxPCMBytes)
		args = append([]string{"-nostdin", "-xerror", "-protocol_whitelist", "pipe"}, args...)
	}
	out, err := e.runner.Run(ctx, "ffmpeg", in, args...)
	if maxPCMBytes > 0 && (errors.Is(err, audio.ErrOutputLimit) || len(out) > maxPCMBytes) {
		return nil, ErrPCMOutputLimit
	}
	if err != nil {
		return nil, fmt.Errorf("audio-tools/audioformat: normalize %s: %w", codec, err)
	}
	return out, nil
}
