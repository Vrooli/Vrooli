package recordingjobs

import (
	"context"
	"encoding/binary"
	"errors"
	"io"

	"audio-tools/internal/audioformat"
)

var (
	ErrNoQuietBoundary  = errors.New("no quiet checkpoint boundary before the segment limit")
	ErrRecordingLength  = errors.New("recording exceeds the two-hour decoded limit")
	ErrInvalidPCM       = errors.New("decoded recording ends inside a PCM sample")
	ErrEmptyRecording   = errors.New("recording decoded to no audio samples")
	ErrCheckpointOffset = errors.New("saved checkpoint is outside the canonical recording")
)

const (
	sampleRate          = audioformat.CanonicalSampleRate
	sampleBytes         = audioformat.CanonicalBytesPerSample
	maxRecordingSamples = 2 * 60 * 60 * sampleRate
	quietLevel          = 256
)

type Window struct {
	StartSample int64
	EndSample   int64
	Audio       []byte
}

// DecodeWindows normalizes media once and visits contiguous PCM intervals.
// Windows are borrowed until visit returns. A running worker retains only a
// segment, a limited decode queue, and its encrypted transcript checkpoint.
func DecodeWindows(ctx context.Context, engine *audioformat.Engine, codec audioformat.Codec, source io.Reader, visit func(Window) error) error {
	return decodeWindows(ctx, engine, codec, source, 0, -1, visit)
}

// DecodeIndexedPCMWindows decodes a suffix of a complete, immutable canonical
// PCM extent. The start point must have been committed by DecodeWindows or this
// function. Window positions and the recording limit use the original clock.
func DecodeIndexedPCMWindows(ctx context.Context, engine *audioformat.Engine, source *io.SectionReader, startSample int64, visit func(Window) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	size := source.Size()
	if size < 0 || size%sampleBytes != 0 {
		return ErrInvalidPCM
	}
	totalSamples := size / sampleBytes
	if totalSamples > maxRecordingSamples {
		return ErrRecordingLength
	}
	if startSample < 0 || startSample > totalSamples {
		return ErrCheckpointOffset
	}
	if startSample == totalSamples {
		if startSample == 0 {
			return ErrEmptyRecording
		}
		return nil
	}
	offset := startSample * sampleBytes
	return decodeWindows(ctx, engine, audioformat.CodecPCMS16LE, io.NewSectionReader(source, offset, size-offset), startSample, size-offset, visit)
}

func decodeWindows(ctx context.Context, engine *audioformat.Engine, codec audioformat.Codec, source io.Reader, startSample, expectedBytes int64, visit func(Window) error) error {
	if !codec.IsCanonicalPCM() {
		var err error
		source, err = audioformat.PreparePCMDecodeSource(source, nil, 0)
		if err != nil {
			return err
		}
	}
	decoder, err := engine.NewRecordingStreamDecoder(ctx, codec)
	if err != nil {
		return err
	}
	var writeErr error
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var written int64
		written, writeErr = io.Copy(decoderWriter{decoder}, struct{ io.Reader }{source})
		if writeErr == nil && expectedBytes >= 0 && written != expectedBytes {
			writeErr = io.ErrUnexpectedEOF
		}
		if err := decoder.CloseInput(); writeErr == nil {
			writeErr = err
		}
	}()
	defer func() {
		_ = decoder.Close()
		<-finished
	}()
	const segmentLimit = 75 * sampleRate
	cursor := startSample
	buffer := make([]byte, 0, (segmentLimit+1)*sampleBytes)
	produce := func(samples int) error {
		end := cursor + int64(samples)
		if err := visit(Window{StartSample: cursor, EndSample: end, Audio: buffer[:samples*sampleBytes]}); err != nil {
			return err
		}
		cursor = end
		buffer = buffer[:copy(buffer, buffer[samples*sampleBytes:])]
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case frame, ok := <-decoder.Frames():
			if !ok {
				<-finished
				if err := decoder.Err(); err != nil {
					return err
				}
				if writeErr != nil {
					return writeErr
				}
				if len(buffer)%sampleBytes != 0 {
					return ErrInvalidPCM
				}
				if len(buffer) > 0 {
					return produce(len(buffer) / sampleBytes)
				}
				if cursor == 0 {
					return ErrEmptyRecording
				}
				return nil
			}
			buffer = append(buffer, frame...)
			if cursor+int64(len(buffer)/sampleBytes) > maxRecordingSamples {
				return ErrRecordingLength
			}
			for len(buffer)/sampleBytes > segmentLimit {
				cut := quietCut(buffer, 45*sampleRate, 60*sampleRate, segmentLimit, 400*sampleRate/1000)
				if cut == 0 {
					return ErrNoQuietBoundary
				}
				if err := produce(cut); err != nil {
					return err
				}
			}
		}
	}
}

// quietCut returns the closest position to target with a full quiet interval
// on both sides combined. Every tested sample stays within the noise floor.
func quietCut(pcm []byte, from, target, limit, quietSamples int) int {
	quiet := 0
	best, bestDistance := 0, limit
	for sample := from; sample < limit; sample++ {
		value := int16(binary.LittleEndian.Uint16(pcm[sample*sampleBytes:]))
		if value < -quietLevel || value > quietLevel {
			quiet = 0
			continue
		}
		quiet++
		if quiet >= quietSamples {
			cut := sample + 1 - quietSamples/2
			distance := cut - target
			if distance < 0 {
				distance = -distance
			}
			if distance < bestDistance {
				best, bestDistance = cut, distance
			}
		}
	}
	return best
}

type decoderWriter struct{ audioformat.StreamDecoder }

func (w decoderWriter) Write(p []byte) (int, error) {
	if err := w.StreamDecoder.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}
