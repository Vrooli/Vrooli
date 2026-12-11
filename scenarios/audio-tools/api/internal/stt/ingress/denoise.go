package ingress

import (
	"context"
	"errors"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
)

// DefaultDenoiseFilter is the graph for canonical 16 kHz PCM. afftdn uses
// two analysis hops of lookahead (2 × sample_rate / 80 = 400 samples). Padding at
// EOF releases the delayed tail, and trimming the startup samples keeps
// the result on the original audio timeline. The deliberately low -70 dBFS
// noise floor preserves attenuated speech better than the FFmpeg default;
// denoising remains opt-in because it can still alter speech.
const DefaultDenoiseFilter = "apad=pad_len=400,afftdn=nf=-70,atrim=start_sample=400"

// FilterRunner is the substrate seam the DenoiseEnhancer drives: a per-session
// canonical-PCM→canonical-PCM streaming filter. Production wires
// *audioformat.Engine (NewStreamFilter); tests substitute a fake.
type FilterRunner interface {
	NewStreamFilter(ctx context.Context, filter string) (audioformat.StreamDecoder, error)
}

// DenoiseEnhancer applies FFT noise suppression to canonical PCM before VAD
// and recognition. A per-session FFmpeg process uses the audioformat stream
// decoder lifecycle.
type DenoiseEnhancer struct {
	Runner FilterRunner
	// Filter overrides DefaultDenoiseFilter when non-empty.
	Filter string
}

// Name implements Enhancer.
func (DenoiseEnhancer) Name() string { return "denoise" }

// Process starts the ffmpeg filter process and pumps in→stdin, stdout→out,
// mirroring segmenter.normalizeChunks. A start error (e.g. ErrFfmpegRequired)
// is returned to the caller; the Segmenter only adds this enhancer when ffmpeg
// is available, so a start error here is a genuine session failure.
func (d DenoiseEnhancer) Process(ctx context.Context, in <-chan sttchain.AudioChunk) (<-chan sttchain.AudioChunk, func(), error) {
	filter := d.Filter
	if filter == "" {
		filter = DefaultDenoiseFilter
	}
	dec, err := d.Runner.NewStreamFilter(ctx, filter)
	if err != nil {
		return nil, nil, err
	}

	out := make(chan sttchain.AudioChunk, 16)
	nctx, ncancel := context.WithCancel(ctx)

	// Feeder: inbound PCM chunks → filter stdin. CloseInput on clean EOF so
	// ffmpeg flushes its tail; exit on cancel.
	go func() {
		for {
			select {
			case c, ok := <-in:
				if !ok {
					_ = dec.CloseInput()
					return
				}
				if err := dec.Write(c.Audio); err != nil {
					return
				}
			case <-nctx.Done():
				return
			}
		}
	}()

	// Adapter: filter stdout PCM frames → out. Closes out when the filter's
	// Frames channel closes (clean EOF / process death) or on cancel.
	go func() {
		defer close(out)
		for {
			select {
			case f, ok := <-dec.Frames():
				if !ok {
					return
				}
				select {
				case out <- sttchain.AudioChunk{Audio: f}:
				case <-nctx.Done():
					return
				}
			case <-nctx.Done():
				return
			}
		}
	}()

	cleanup := func() {
		ncancel()
		_ = dec.Close()
	}
	return out, cleanup, nil
}

// DenoisePCM applies the same ingress denoiser to one canonical-PCM file
// request. It is intentionally separate from stream configuration: callers
// must opt in on the request. The output must preserve byte/sample count so
// transcript and diarization offsets remain on the source timeline.
func DenoisePCM(ctx context.Context, runner FilterRunner, pcm []byte) ([]byte, error) {
	if len(pcm)%audioformat.CanonicalBytesPerSample != 0 {
		return nil, errors.New("denoise input ends inside a canonical PCM sample")
	}
	if len(pcm) == 0 {
		return nil, errors.New("denoise input is empty")
	}
	in := make(chan sttchain.AudioChunk, 1)
	in <- sttchain.AudioChunk{Audio: pcm}
	close(in)
	out, cleanup, err := (DenoiseEnhancer{Runner: runner}).Process(ctx, in)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	var result []byte
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case chunk, ok := <-out:
			if !ok {
				if len(result) != len(pcm) {
					return nil, errors.New("denoiser changed canonical PCM sample count")
				}
				return result, nil
			}
			result = append(result, chunk.Audio...)
		}
	}
}

var (
	_ Enhancer     = DenoiseEnhancer{}
	_ FilterRunner = (*audioformat.Engine)(nil)
)
