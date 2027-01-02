package ingress

import (
	"context"
	"errors"
	"fmt"
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/chain"
)

// DefaultExtractionWindowBytes is 1.5 s of canonical PCM (16 kHz · mono · s16le
// = 32_000 bytes/s). The speaker-verification resource requires at least 1 s
// of voiced audio to verify an extracted source. A shorter window is rejected
// before extraction, while a window with less than 1 s of actual voiced audio
// still cannot pass identity verification. The 500 ms margin accommodates
// pauses without making every default window fail the resource's duration
// guard. Target-speaker separation operates on windows, not continuous frames;
// callers may choose a larger WindowBytes when they prioritize context over
// latency (see docs/reference/configuration.md).
const DefaultExtractionWindowBytes = 16000 * 2 * 1500 / 1000

// TargetExtractor isolates the enrolled speaker's voice from a window of
// canonical PCM (s16le / 16 kHz / mono) and returns cleaned canonical PCM of
// the SAME format. It is the audio-domain identity primitive backing the
// ingress ExtractionEnhancer.
//
// If no enrolled speaker matches or the resource cannot serve the window,
// return an error so callers can report degradation. The stream enhancer
// passes the original window through unmodified in that case.
type TargetExtractor interface {
	Extract(ctx context.Context, pcm []byte) ([]byte, error)
}

// ExtractPCM preserves sample alignment when separation fails. Callers must
// retain the fallback flag even if the original mixture passes verification.
func ExtractPCM(ctx context.Context, extractor TargetExtractor, pcm []byte) ([]byte, bool) {
	return (&streamExtraction{target: extractor}).apply(ctx, pcm)
}

// NewSegmentExtraction binds the longer budget to a single VAD turn. Leave
// room for verification (3 s) and recognition in the usual 10 s stop window.
// A timeout suppresses further separation work on this turn only.
func NewSegmentExtraction(target TargetExtractor) func(context.Context, []byte) ([]byte, bool) {
	return (&streamExtraction{target: target, segment: true}).apply
}

// One third of a normal window leaves the rest of that interval for recognition
// and final verification. A slow separator can keep working after cancellation.
// Do not enqueue more work behind it on this turn.
const separationBudget = 500 * time.Millisecond

// ErrSeparationBudget distinguishes a full separation timeout from an
// earlier caller deadline or a cancelled recording.
var ErrSeparationBudget = fmt.Errorf("speaker separation window: %w", context.DeadlineExceeded)

type streamExtraction struct {
	target    TargetExtractor
	segment   bool
	exhausted bool
}

func (s *streamExtraction) apply(ctx context.Context, pcm []byte) ([]byte, bool) {
	// Silence has no source to separate. Preserve its full duration without
	// marking surrounding speech as a fallback to mixed audio.
	if audioformat.IsExactPCMSilence(pcm) {
		return pcm, false
	}
	if s.exhausted {
		return pcm, true
	}
	budget, cause := separationBudget, ErrSeparationBudget
	if s.segment {
		budget, cause = 6*time.Second, context.DeadlineExceeded
	}
	window, cancel := context.WithTimeoutCause(ctx, budget, cause)
	defer cancel()
	cleaned, err := s.target.Extract(window, pcm)
	if errors.Is(err, context.DeadlineExceeded) || window.Err() == context.DeadlineExceeded {
		s.exhausted = true
	}
	if err != nil || window.Err() != nil || len(cleaned) != len(pcm) {
		return pcm, true
	}
	return cleaned, false
}

// ExtractionEnhancer is the pre-recognition ingress stage that isolates the
// enrolled speaker BEFORE the VAD and recognizer run, so co-occurring voices
// (a second person, background speech) never reach transcription. Unlike the
// egress verification gate — which can only DROP a finished segment's text —
// extraction modifies the audio itself, removing the interfering speaker rather
// than just suppressing a mis-attributed transcript.
//
// It operates in the canonical-PCM audio domain, so like the denoise enhancer
// it is wired on the PCM-decode path (Whisper VAD/Overlap) in v1. Covering
// native-streaming engines (Kyutai and sherpa-onnx), which consume the raw stream rather than
// canonical PCM, would require normalize→extract→re-encode and is future work.
//
// seam: ExtractionEnhancer is an ingress audio-enhancement seam (SEAMS.md row
// "ingress.Enhancer" / TargetExtractor). Production wires the speaker-extraction
// adapter (handlers/stt) built from the live SpeakerConfig + the
// speaker-verification resource client; tests substitute a fake TargetExtractor.
type ExtractionEnhancer struct {
	Extractor TargetExtractor
	// WindowBytes overrides DefaultExtractionWindowBytes when > 0.
	WindowBytes int
}

// Name implements Enhancer.
func (ExtractionEnhancer) Name() string { return "target-extraction" }

// Process buffers canonical-PCM chunks into windows, runs each through the
// extractor, and emits the cleaned PCM. On clean input EOF it flushes the
// remaining tail through one final extraction. A per-window extractor error is
// non-fatal — the original window passes through — so a transient resource
// failure degrades quality, it does not lose the utterance.
func (e ExtractionEnhancer) Process(ctx context.Context, in <-chan sttchain.AudioChunk) (<-chan sttchain.AudioChunk, func(), error) {
	windowBytes := e.WindowBytes
	if windowBytes <= 0 {
		windowBytes = DefaultExtractionWindowBytes
	}

	out := make(chan sttchain.AudioChunk, 16)
	nctx, ncancel := context.WithCancel(ctx)

	turn := streamExtraction{target: e.Extractor}
	emit := func(pcm []byte) bool {
		cleaned, failed := turn.apply(nctx, pcm)
		select {
		case out <- sttchain.AudioChunk{Audio: cleaned, ExtractionFailed: failed}:
			return true
		case <-nctx.Done():
			return false
		}
	}

	go func() {
		defer close(out)
		var buf []byte
		for {
			select {
			case c, ok := <-in:
				if !ok {
					if len(buf) > 0 {
						emit(buf)
					}
					return
				}
				buf = append(buf, c.Audio...)
				for len(buf) >= windowBytes && !turn.exhausted {
					window := make([]byte, windowBytes)
					copy(window, buf[:windowBytes])
					if !emit(window) {
						return
					}
					buf = buf[windowBytes:]
				}
				if turn.exhausted && len(buf) > 0 {
					if !emit(buf) {
						return
					}
					buf = nil
				}
			case <-nctx.Done():
				return
			}
		}
	}()

	return out, func() { ncancel() }, nil
}

var _ Enhancer = ExtractionEnhancer{}
