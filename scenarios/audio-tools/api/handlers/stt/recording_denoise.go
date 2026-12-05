package stt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/stt/ingress"
)

// denoiseRecordingSource decodes one recording to canonical PCM, runs the
// shared ingress denoiser as a continuous stream, and spools its output. The
// denoiser must preserve the decoded byte count so saved checkpoint offsets,
// word times, and diarization turns remain on the source timeline.
func denoiseRecordingSource(ctx context.Context, engine *audioformat.Engine, codec audioformat.Codec, source io.Reader, indexed io.ReaderAt, size int64) (*os.File, int64, error) {
	if engine == nil {
		engine = audioformat.New()
	}
	prepared, err := audioformat.PreparePCMDecodeSource(source, indexed, size)
	if err != nil {
		return nil, 0, err
	}
	spool, err := os.CreateTemp("", "audio-tools-denoised-recording-*.pcm")
	if err != nil {
		return nil, 0, fmt.Errorf("create denoised recording spool: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = spool.Close()
			_ = os.Remove(spool.Name())
		}
	}()

	in := make(chan sttchain.AudioChunk, 2)
	out, cleanup, err := ingress.NewPipeline(ingress.DenoiseEnhancer{Runner: engine}).Process(ctx, in)
	if err != nil {
		return nil, 0, err
	}
	defer cleanup()
	type drainResult struct {
		bytes int64
		err   error
	}
	drained := make(chan drainResult, 1)
	go func() {
		var total int64
		var drainErr error
		for chunk := range out {
			if drainErr != nil {
				continue
			}
			written, writeErr := spool.Write(chunk.Audio)
			total += int64(written)
			if writeErr != nil {
				drainErr = writeErr
				continue
			}
			if written != len(chunk.Audio) {
				drainErr = io.ErrShortWrite
			}
		}
		drained <- drainResult{bytes: total, err: drainErr}
	}()

	var inputBytes int64
	decodeErr := recordingjobs.DecodeWindows(ctx, engine, codec, prepared, func(window recordingjobs.Window) error {
		inputBytes += int64(len(window.Audio))
		chunk := sttchain.AudioChunk{Audio: append([]byte(nil), window.Audio...)}
		select {
		case in <- chunk:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	close(in)
	drain := <-drained
	if decodeErr != nil {
		return nil, 0, decodeErr
	}
	if drain.err != nil {
		return nil, 0, fmt.Errorf("write denoised recording: %w", drain.err)
	}
	if inputBytes == 0 || inputBytes%audioformat.CanonicalBytesPerSample != 0 || drain.bytes != inputBytes {
		return nil, 0, errors.New("denoiser changed canonical PCM sample count")
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, 0, err
	}
	keep = true
	return spool, inputBytes, nil
}
