package strategy

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"

	"audio-tools/internal/logx"
	"audio-tools/internal/protoint"
	"audio-tools/internal/routejobs"
	"audio-tools/internal/stt/chain"
	voice "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/text/normalizer"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// VAD state-emission cadence. See VadStateEvent doc. Throttling lives
// here on the server (per plan §12); UI consumers must not add their
// own throttle layer.
const (
	vadEmitSilenceMinIntervalMs = 50  // ≤ ~20 Hz during sustained silence
	vadEmitVoicedMinIntervalMs  = 500 // ≤ ~2 Hz during sustained voiced
)

// VADSegmenter is the per-session VAD-bounded segment strategy. It
// buffers raw 16-bit PCM @ 16 kHz, detects sustained silence using a
// short-term RMS threshold, and calls Provider.Transcribe once per
// VAD-bounded segment.
//
// Inputs are raw little-endian 16-bit PCM. Transports that send
// container-framed audio (browser MediaRecorder → WebM/Opus) must
// transcode to PCM before pushing AudioChunks.
//
// Boundary accuracy is preserved via three coupled mechanisms (see
// docs/reference/streaming-tuning.md):
//
//   - PreRollMs: the next segment's start is rewound by this many ms of
//     PCM so Whisper has the same pre-word audio context a human would
//     hear before the first phoneme.
//   - TrailingPadMs: the cut keeps real silence after the last voiced
//     frame, instead of slicing flush against the silence boundary.
//   - InitialPromptWords: the last K words of the previous segment's
//     emitted text feed Whisper's initial_prompt for the next segment.
//
// Pre-roll duplicates words by design; emitted text is deduped against
// the per-session committed string via pipeline.DeduplicateOverlap so
// consumers never see the repeats.
type VADSegmenter struct {
	Provider sttchain.Provider
	// Separate applies only to complete spans. The returned audio belongs
	// to both recognition and identity verification. True marks fallback.
	Separate func(context.Context, []byte) ([]byte, bool)

	// SilenceMs is the minimum sustained silence window that closes a
	// segment. Matches StreamConfig.VADSilenceMs (default 1200).
	SilenceMs int
	// SpeechActivityThreshold overrides the neural cutoff for experiments.
	SpeechActivityThreshold    float64
	SpeechActivityThresholdSet bool

	// SampleRate of the inbound PCM. Default 16000.
	SampleRate int

	// SilenceRMS is the RMS amplitude threshold below which a frame is
	// considered silent. The low default preserves quiet speech after capture
	// attenuation; a VAD noise-floor estimate should replace fixed thresholds
	// before this is tuned further for noisy microphones.
	SilenceRMS float64

	// FrameMs is the frame size used for RMS evaluation. Default 20 ms.
	FrameMs int

	// PreRollMs (default 800) carries the trailing N ms of the previous
	// segment into the next, so Whisper has pre-word audio context.
	PreRollMs int

	// TrailingPadMs (default 200) is how much real silence to keep on
	// the trailing edge of an emitted segment.
	TrailingPadMs int

	// InitialPromptWords (default 20) is the count of previous-segment
	// words forwarded as the next request's initial_prompt.
	InitialPromptWords int

	// PreviewIntervalMs is the amount of new voiced audio required for
	// a preview. Repeated text and ongoing dictation can double fast
	// intervals up to 500 ms once an initial preview is available.
	// Zero disables the speculative lane.
	//
	// Previews are best-effort and strictly additive: they never advance
	// segStart, never touch the committed transcript, and never surface an
	// error. A preview that fails or returns nothing is simply not shown.
	PreviewIntervalMs int

	// PreviewWindowMs bounds how much trailing audio a preview
	// transcribes. Preview cost must not grow with segment length: during
	// continuous speech no segment commits, so the in-flight segment grows
	// without bound and previewing all of it would be quadratic in session
	// length — the exact failure this pipeline has been repaired for.
	// Clamped to the tail of the in-flight segment. 0 means no clamp.
	PreviewWindowMs int

	// MaxSegmentMs bounds a voiced segment when the speaker never produces
	// enough silence for VAD to cut it. Without this safety boundary a
	// continuous turn becomes one ever-growing Whisper request and the raw PCM
	// buffer retains the whole turn. The cut uses the same pre-roll and
	// bounded text deduplication as a normal silence boundary. Zero uses the
	// production default.
	MaxSegmentMs int

	// DecodePauseMs is an experimental energy-VAD replay setting. Zero keeps
	// the entire pause. It never changes recording or segment boundaries.
	DecodePauseMs int

	// ObserveSegment reports each final request's half-open source sample
	// range in stream order, before any decoder-only shortening.
	ObserveSegment func(start, end int64)
	// ObserveDecoderOmission receives half-open source sample ranges before
	// each compacted provider request. A retried range can appear again.
	ObserveDecoderOmission func(start, end int64)

	// Clock is the wall-clock seam used for per-segment latency
	// measurement. Defaults to schedule.System().
	Clock schedule.Clock
	// Logger records VAD lifecycle diagnostics through the scenario seam.
	Logger logx.Logger
	// SpeechActivityURL optionally enables neural speech likelihood scoring.
	// An empty or unavailable endpoint keeps the energy VAD path active.
	SpeechActivityURL string
}

// Kind reports the strategy kind for selector enforcement.
func (v *VADSegmenter) Kind() sttchain.StrategyKind { return sttchain.StrategyVADSegment }

// Run consumes chunks until the channel closes (or ctx fires),
// emitting Segment + Done events.
func (v *VADSegmenter) Run(
	ctx context.Context,
	start sttchain.StreamStart,
	chunks <-chan sttchain.AudioChunk,
	events chan<- sttchain.StreamEvent,
	cursor *sttchain.ConsumptionCursor,
) error {
	if v.Provider == nil {
		err := fmt.Errorf("audio-tools/stt/strategy: VADSegmenter requires a Provider")
		events <- sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: err}
		events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{}}
		return err
	}
	// Resolve defaults on a private copy so concurrent runs never mutate the
	// reusable strategy configuration.
	resolved := *v
	resolved.applyDefaults()
	logger := resolved.Logger
	if logger == nil {
		logger = logx.Std{}
	}
	logger.Printf("[stt-vad] session start: silence_ms=%d silence_rms=%.0f sample_rate=%d frame_ms=%d preroll_ms=%d trailing_pad_ms=%d preview_interval_ms=%d preview_window_ms=%d",
		resolved.SilenceMs, resolved.SilenceRMS, resolved.SampleRate, resolved.FrameMs, resolved.PreRollMs, resolved.TrailingPadMs, resolved.PreviewIntervalMs, resolved.PreviewWindowMs)
	defer logger.Printf("[stt-vad] session end")

	s := newVADRunState(ctx, &resolved, start, chunks, events, cursor, logger)
	s.openNeuralScorer()
	defer s.closeNeuralScorer(context.Background())
	return s.run()
}

func (s *vadRunState) emitVad(voiced bool, silenceElapsedMs int64, frameIdx int, timedOut bool) {
	s.tickSeq++
	s.lastEmitFrameIdx = frameIdx
	s.lastEmittedVoiced = voiced
	s.anyTickEmitted = true
	s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventVadState, VadState: &sttchain.VadStateEvent{
		Voiced: voiced, SilenceElapsedMs: silenceElapsedMs, SilenceTimeoutMs: s.silenceTimeoutMs,
		TickSeq: s.tickSeq, SilenceTimedOut: timedOut,
	}}
}

// callerPromptMinSegmentMs is the minimum audio needed before a
// caller-supplied prompt (for example a technical glossary) reaches Whisper.
// Short noisy fragments are dominated by the prompt list: measured 10 dB
// noise at 1.6 s produced a wrong glossary swap ("with Siobhan" ->
// "With Sherpa ONNX"). Below this floor the rolling transcript tail (if any)
// still provides ordinary left context, but the glossary prompt is withheld.
const callerPromptMinSegmentMs = 2000

// recognitionRequest shares caller vocabulary and credentials between
// previews and commits. Only forced continuous cuts can retry the exact
// window without rolling history. A short tail needs the previous context.
func (s *vadRunState) recognitionRequest(audio []byte, boundary segmentBoundary) sttchain.Request {
	caller := s.start.InitialPrompt
	if s.v.SampleRate > 0 && len(audio)*1000/(s.v.SampleRate*2) < callerPromptMinSegmentMs {
		caller = ""
	}
	req := sttchain.Request{
		Audio: audio, Format: s.start.InputFormat, Language: s.start.Language, InitialPrompt: caller,
		SkipSpeakerVerification: s.start.SkipSpeakerVerification, VADFilter: boundary != previewBoundary && s.start.VADFilter,
		BYOKProvider: s.start.BYOKProvider, BYOKKey: s.start.BYOKKey, LPBSToken: s.start.LPBSToken, UserIdentity: s.start.UserIdentity,
	}
	if boundary == previewBoundary {
		req.Phase = routejobs.PreviewInference
	} else if boundary == finalBoundary && s.start.Dictation {
		req.Phase = routejobs.FinalInference
	}
	if history := voice.PromptHistory(s.lastPromptText, s.v.InitialPromptWords); history != "" {
		req.InitialPrompt = strings.TrimSpace(caller + " " + history)
		if boundary == continuousBoundary {
			req.PromptWithoutHistory = &caller
		}
	}
	return req
}

type segmentBoundary uint8

const (
	pauseBoundary segmentBoundary = iota
	continuousBoundary
	finalBoundary
	previewBoundary
)

// The browser treats stream errors as terminal. While the segment is still
// buffered, expose a retry through the existing nonterminal status channel.
// Explicit configuration, authorization and transport controls retain their
// own error handling.
func (s *vadRunState) reportDecodeFailure(boundary segmentBoundary, err error) {
	var mismatch *sttchain.StreamCompositionError
	if boundary == finalBoundary || errors.As(err, &mismatch) || errors.Is(err, activityedge.ErrWhisperInferenceIdentity) ||
		errors.Is(err, sttchain.ErrNativeRecognizerInterrupted) ||
		errors.Is(err, sttchain.ErrInsufficientCredits) ||
		errors.Is(err, sttchain.ErrUnknownBYOKProvider) ||
		errors.Is(err, sttchain.ErrMissingBYOKProvider) {
		s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: err}
		return
	}
	if s.nextFlushAttempt == 0 {
		s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventSessionStatus, SessionStatus: &sttchain.SessionStatusEvent{
			SessionID: s.start.SessionID, Generation: s.start.Generation, State: "retrying",
			RecoveryGuidance: "Audio retained. Retrying transcription.",
		}}
	}
}

// flushSegment emits one committed segment and compacts its consumed PCM.
// continuousBoundary carries PreRollMs of the emitted segment into the next segment.
// Continuous speech (a forced max-length cut) needs that overlap so a word
// straddling the boundary is not clipped. A silence boundary does not: the
// trailing silence already gives the next segment its pre-roll, and carrying
// the previous utterance's tail across a pause makes Whisper emit only that
// leading tail (silently dropping the speech after the pause) and produces
// duplicate boundary words.
func (s *vadRunState) flushSegment(callCtx context.Context, end int, boundary segmentBoundary) error {
	const sampleBytes = 2
	s.retirePreview()
	if !s.hasVoiced || end-s.segStart <= 0 {
		s.segStart = end
		s.hasVoiced = false
		s.resetSegmentPreview()
		return nil
	}
	seg := make([]byte, end-s.segStart)
	copy(seg, s.buf[s.segStart:end])
	fallback := false
	if s.v.Separate != nil {
		seg, fallback = s.v.Separate(callCtx, seg)
	}
	req := s.recognitionRequest(seg, boundary)
	startSample := s.bufStartSample + int64(s.segStart/sampleBytes)
	endSample := s.bufStartSample + int64(end/sampleBytes)
	if observe := s.v.ObserveSegment; observe != nil {
		observe(startSample, endSample)
	}
	shortened, cuts := s.shortenPauses(seg)
	req.Audio = shortened
	t0 := s.clk.Now()
	res, err := s.v.Provider.Transcribe(callCtx, req)
	latency := s.clk.Now().Sub(t0)
	if res == nil && err == nil {
		err = fmt.Errorf("stt-vad: provider returned no result for %d bytes", len(seg))
	}
	if err != nil {
		s.reportDecodeFailure(boundary, err)
		return err
	}
	// A successful decoder call identifies the route even when the words
	// cannot be committed. Preserve it for exact-model recovery on stop.
	s.lastTier, s.lastProviderID, s.lastModelID = res.Tier, res.ProviderID, res.ModelID
	s.totalLatencyMs += float64(latency.Milliseconds())
	if strings.TrimSpace(res.Text) == "" {
		// Low-context or noise-heavy windows commonly produce no text. Keep the
		// audio buffered and retry with more context; surfacing an error here
		// makes streaming clients terminate before that retry can happen.
		return sttchain.ErrUncommittedAudio
	}
	if len(cuts) > 0 {
		mapped := *res
		mapped.Words = restoreWordClock(res.Words, cuts)
		mapped.PartialWords = restoreWordClock(res.PartialWords, cuts)
		mapped.WordTimingsPartial = res.WordTimingsPartial || len(mapped.Words) != len(res.Words)
		res = &mapped
	}
	merged := s.mergeSegment(startSample, endSample, res)
	s.committedEndSample = endSample
	newTail := strings.TrimSpace(strings.TrimPrefix(merged, s.committed))
	s.committed, s.lastPromptText = merged, res.Text
	if newTail != "" {
		s.segmentOrdinal++
		s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{
			Text: newTail, SegmentID: fmt.Sprintf("%s:%d:vad:%d", s.start.SessionID, s.start.Generation, s.segmentOrdinal),
			Generation: s.start.Generation, StartSample: startSample, EndSample: endSample,
			Words:            timedWordsForCommittedTail(newTail, res.Words),
			DetectedLanguage: res.DetectedLanguage, ProviderTier: res.Tier, ProviderID: res.ProviderID, ModelID: res.ModelID,
			LatencyMs: float64(latency.Milliseconds()), Confidence: res.Confidence, Audio: seg, ExtractionFailed: fallback,
		}}
	}
	nextStart := end
	if boundary == continuousBoundary {
		nextStart = advanceWithPreRoll(end, s.preRollBytes)
	}
	s.hasVoiced = false
	s.resetSegmentPreview()
	if nextStart > 0 {
		prefix := nextStart
		copy(s.buf, s.buf[prefix:])
		s.buf = s.buf[:len(s.buf)-prefix]
		s.bufStartSample += int64(prefix / sampleBytes)
		s.nextFrame -= prefix
		if s.nextFrame < 0 {
			s.nextFrame = 0
		}
		s.lastEmitFrameIdx -= prefix / s.frameBytes
		if s.lastEmitFrameIdx < 0 {
			s.lastEmitFrameIdx = 0
		}
	}
	s.segStart = 0
	return nil
}

// A dictation pause can leave no shared audio even with pre-roll enabled.
// Only samples sent to both decodes can justify removing repeated words.
// Legacy conversational streams also suppress partial prompt echoes.
func (s *vadRunState) mergeSegment(startSample, endSample int64, result *sttchain.Result) string {
	text := result.Text
	shared := s.committedEndSample - startSample
	limit := s.maxTextOverlapWords
	if s.start.Dictation {
		rate := int64(s.v.SampleRate)
		// Cap the overlap at one word per started 100 ms. Timing may
		// narrow that bound, never extend it or advance the audio cursor.
		limit = int((shared*10 + rate - 1) / rate)
		if shared > 0 {
			boundary := float64(shared) / float64(rate)
			for i, w := range completeWordTimings(result, float64(endSample-startSample)/float64(rate)) {
				if w.Start >= boundary {
					limit = min(limit, i)
					break
				}
			}
		}
		if limit <= 0 {
			return normalizer.JoinSegments(s.committed, text)
		}
	}
	merged := voice.DeduplicateOverlapBounded(s.committed, text, limit)
	if shared <= 0 && merged == s.committed {
		return normalizer.JoinSegments(s.committed, text)
	}
	return merged
}

// trimSilentPrefix bounds storage during long leading or inter-segment silence.
func (s *vadRunState) trimSilentPrefix() {
	const sampleBytes = 2
	if s.hasVoiced || s.nextFrame <= 0 {
		return
	}
	keep := s.preRollBytes + s.frameBytes
	if keep < 2*s.frameBytes {
		keep = 2 * s.frameBytes
	}
	prefix := s.nextFrame - keep
	if prefix < s.v.SampleRate*sampleBytes {
		return
	}
	prefix -= prefix % sampleBytes
	remaining := len(s.buf) - prefix
	compacted := make([]byte, remaining)
	copy(compacted, s.buf[prefix:])
	s.buf = compacted
	s.bufStartSample += int64(prefix / sampleBytes)
	s.nextFrame -= prefix
	if s.nextFrame < 0 {
		s.nextFrame = 0
	}
	s.segStart -= prefix
	if s.segStart < 0 {
		s.segStart = 0
	}
	s.lastEmitFrameIdx -= prefix / s.frameBytes
	if s.lastEmitFrameIdx < 0 {
		s.lastEmitFrameIdx = 0
	}
}

func (s *vadRunState) emitDone(completed bool) {
	s.events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{
		NoSpeechDetected: completed && s.scannedFromStart && !s.sawVoice,
		FinalText:        s.committed, LockedTier: s.lastTier, ProviderID: s.lastProviderID, ModelID: s.lastModelID, LatencyMs: s.totalLatencyMs,
	}}
}

// scan evaluates all complete frames currently buffered and applies cuts.
func (s *vadRunState) scan() {
	for s.nextFrame+s.frameBytes <= len(s.buf) {
		if s.bufStartSample == 0 && s.nextFrame == 0 {
			s.scannedFromStart = true
		}
		rms := frameRMS(s.buf[s.nextFrame : s.nextFrame+s.frameBytes])
		isSilent := rms < s.v.SilenceRMS
		if s.neural != nil {
			start := s.bufStartSample + int64(s.nextFrame/2)
			probability, ready := s.neural.probability(start, start+int64(s.frameBytes/2))
			if !ready && !s.neuralFinalDrain {
				break
			}
			if ready {
				isSilent = probability < s.v.neuralThreshold()
			}
		}
		if isSilent {
			s.silentFrames++
		} else {
			// At the size limit a completed quiet gap can separate two
			// decodes if both sides keep their padding. Remember the cut
			// without shortening the silence timeout or flushing early.
			paddedGap := s.neural == nil && s.trailingPadBytes > 0 && s.silentFrames*s.frameBytes >= 2*s.trailingPadBytes
			if s.start.Dictation && s.hasVoiced && (s.silentFrames >= s.silenceFramesNeeded || paddedGap) {
				s.lastPauseCut = min(s.nextFrame, s.nextFrame-s.silentFrames*s.frameBytes+s.trailingPadBytes)
			}
			if !s.hasVoiced && s.preRollBytes > 0 {
				// Pre-roll begins PreRollMs before the first voiced frame of the
				// new segment, never earlier than its start. After a silence cut
				// this is silence only (no previous-utterance audio).
				start := s.nextFrame - s.preRollBytes
				if start < 0 {
					start = 0
				}
				if start > s.segStart {
					s.segStart = start
				}
			}
			s.silentFrames = 0
			s.hasVoiced = true
			s.previewVoicedBytes += s.frameBytes
		}
		currentFrameIdx := s.nextFrame / s.frameBytes
		if !isSilent && !s.sawVoice {
			s.sawVoice = true
			s.logger.Printf("[stt-vad] first voiced frame sample=%d rms=%.0f", currentFrameIdx*s.v.SampleRate*s.v.FrameMs/1000, rms)
		}
		voicedNow := !isSilent
		silenceElapsedMs := int64(s.silentFrames) * int64(s.v.FrameMs)
		timedOut := s.silentFrames >= s.silenceFramesNeeded
		s.emitVadTick(voicedNow, silenceElapsedMs, currentFrameIdx, timedOut)
		s.applySegmentCut(isSilent, rms)
		s.nextFrame += s.frameBytes
		if s.neural != nil {
			s.neural.discardBefore(s.bufStartSample + int64(s.nextFrame/2))
		}
	}
	s.trimSilentPrefix()
}

func (v *VADSegmenter) neuralThreshold() float64 {
	if v != nil && v.SpeechActivityThresholdSet {
		return v.SpeechActivityThreshold
	}
	return speechActivityThreshold
}

func (s *vadRunState) emitVadTick(voiced bool, silenceElapsedMs int64, frameIdx int, timedOut bool) {
	if timedOut {
		s.emitVad(voiced, silenceElapsedMs, frameIdx, true)
		if !s.hasVoiced {
			s.silentFrames = 0
		}
		return
	}
	if !s.hasVoiced {
		return
	}
	shouldEmit := !s.anyTickEmitted || voiced != s.lastEmittedVoiced
	if !shouldEmit {
		minIntervalMs := vadEmitVoicedMinIntervalMs
		if !voiced {
			minIntervalMs = vadEmitSilenceMinIntervalMs
		}
		elapsedMs := (frameIdx - s.lastEmitFrameIdx) * s.v.FrameMs
		shouldEmit = elapsedMs >= minIntervalMs
	}
	if shouldEmit {
		s.emitVad(voiced, silenceElapsedMs, frameIdx, false)
	}
}

func (s *vadRunState) applySegmentCut(isSilent bool, rms float64) {
	const sampleBytes = 2
	// A dictation pause is observable without committing punctuation. Keep
	// context until release, preferring a quiet boundary in the last silence
	// window before a forced cut. Other streams keep their normal VAD cuts.
	limit := s.v.SampleRate * s.v.MaxSegmentMs / 1000 * sampleBytes
	remaining := limit - (s.nextFrame + s.frameBytes - s.segStart)
	canCommitPause := !s.start.Dictation || remaining <= s.silenceFramesNeeded*s.frameBytes
	if canCommitPause && isSilent && s.hasVoiced && s.silentFrames >= s.silenceFramesNeeded {
		silenceStart := s.nextFrame + s.frameBytes - s.silentFrames*s.frameBytes
		cut := silenceStart + s.trailingPadBytes
		if cut > s.nextFrame+s.frameBytes {
			cut = s.nextFrame + s.frameBytes
		}
		if cut < s.segStart+s.frameBytes {
			cut = s.segStart + s.frameBytes
		}
		s.logger.Printf("[stt-vad] segment cut: silence_ms=%d threshold_ms=%d segment_bytes=%d segment_ms=%d rms=%.0f silence_rms=%.0f",
			s.silentFrames*s.v.FrameMs, s.v.SilenceMs, cut-s.segStart,
			(cut-s.segStart)/(s.v.SampleRate*sampleBytes/1000), rms, s.v.SilenceRMS)
		s.finishSegmentCut(cut, pauseBoundary)
	} else if s.hasVoiced && s.v.MaxSegmentMs > 0 &&
		remaining <= 0 &&
		(s.nextFlushAttempt == 0 || s.nextFrame+s.frameBytes >= s.nextFlushAttempt) {
		// Prefer a completed pause in the latter half of the window.
		// The suffix has already passed VAD and contains resumed speech.
		if s.lastPauseCut > s.segStart && s.lastPauseCut-s.segStart >= limit/2 {
			s.finishSegmentCut(s.lastPauseCut, pauseBoundary)
			s.hasVoiced = true
			return
		}
		cut := s.nextFrame + s.frameBytes
		s.logger.Printf("[stt-vad] forced segment cut: max_segment_ms=%d segment_bytes=%d segment_ms=%d",
			s.v.MaxSegmentMs, cut-s.segStart, (cut-s.segStart)/(s.v.SampleRate*sampleBytes/1000))
		s.finishSegmentCut(cut, continuousBoundary)
	}
}

func (s *vadRunState) finishSegmentCut(cut int, boundary segmentBoundary) {
	if s.flushSegment(s.ctx, cut, boundary) != nil {
		s.nextFlushAttempt = s.nextFrame + s.frameBytes + s.retryStepBytes
	} else {
		s.nextFlushAttempt = 0
	}
	// Consume the boundary even on failure. Audio is retained, but retrying
	// this same cut would exclude all the speech that prompted the retry.
	s.lastPauseCut = 0
	s.silentFrames = 0
}

func (s *vadRunState) run() error {
	for {
		select {
		case preview := <-s.previewResult:
			s.acceptPreview(preview)
		case <-s.ctx.Done():
			s.neuralFinalDrain = true
			s.scan()
			if flushCtx, cancel, ok := bestEffortTailContext(s.ctx); ok {
				s.flushSegment(flushCtx, len(s.buf), finalBoundary)
				cancel()
			}
			s.drainPreviews()
			s.emitDone(false)
			return s.ctx.Err()
		case ch, ok := <-s.chunks:
			if !ok {
				// A complete decision frame can straddle the final neural
				// window. Pad only the scorer, never the decoder or cursor.
				if s.neural != nil && s.nextFrame+s.frameBytes <= len(s.buf) {
					if err := s.neural.finish(s.ctx); err != nil {
						s.logger.Printf("[stt-vad] final neural score unavailable, using energy for unscored frames: %v", err)
					}
				}
				s.neuralFinalDrain = true
				s.scan()
				err := s.flushSegment(s.ctx, len(s.buf), finalBoundary)
				s.drainPreviews()
				s.emitDone(err == nil && s.ctx.Err() == nil)
				return err
			}
			s.chunkCount++
			if s.chunkCount <= 8 {
				s.logger.Printf("[stt-vad] chunk_received n=%d bytes=%d buffered_bytes=%d", s.chunkCount, len(ch.Audio), len(s.buf)+len(ch.Audio))
			}
			s.cursor.Observe(ch)
			if s.chunkCount == 1 && len(s.buf) == 0 {
				s.bufStartSample = ch.StartSample
			}
			if s.neural != nil {
				if err := s.neural.add(s.ctx, ch.Audio, ch.StartSample); err != nil {
					s.logger.Printf("[stt-vad] neural VAD unavailable; using energy fallback: %v", err)
					s.closeNeuralScorer(context.Background())
				}
			}
			s.buf = append(s.buf, ch.Audio...)
			s.scan()
			s.maybePreview()
		}
	}
}

// advanceWithPreRoll rewinds the next-segment start by preRollBytes so
// the new segment overlaps the trailing audio of the one just emitted.
// Clamped to 0 to avoid underflow.
func advanceWithPreRoll(end, preRollBytes int) int {
	if preRollBytes <= 0 {
		return end
	}
	start := end - preRollBytes
	if start < 0 {
		start = 0
	}
	return start
}

func (v *VADSegmenter) applyDefaults() {
	if v.SampleRate == 0 {
		v.SampleRate = 16000
	}
	if v.SilenceMs == 0 {
		// Defensive self-default for direct test construction. In production the
		// selector always supplies SilenceMs from cfg.VADSilenceMs, which derives
		// from stt.DefaultVADSilenceMs — keep this literal equal to it. It cannot
		// import internal/stt here: strategy is imported BY that package (cycle).
		v.SilenceMs = 1200
	}
	if v.SilenceRMS == 0 {
		v.SilenceRMS = 8
	}
	if v.FrameMs == 0 {
		v.FrameMs = 20
	}
	if v.PreviewWindowMs == 0 {
		// Long enough for Whisper to have useful context while keeping the
		// first preview responsive and the per-call cost bounded.
		v.PreviewWindowMs = 3000
	}
	if v.MaxSegmentMs == 0 {
		// Keep the native batch request comfortably below Whisper's fixed
		// audio context while still giving it enough speech context to decode
		// natural phrases. This is a boundedness default, not a latency claim.
		v.MaxSegmentMs = 15000
	}
	// PreRollMs/TrailingPadMs/InitialPromptWords are additive — zero is
	// a valid "disable" value for each. Operator config supplies real
	// defaults at the selector layer.
}

func frameRMS(frame []byte) float64 {
	if len(frame) < 2 {
		return 0
	}
	var sum float64
	n := len(frame) / 2
	for i := 0; i < n; i++ {
		s := protoint.PCMInt16(binary.LittleEndian.Uint16(frame[i*2:]))
		f := float64(s)
		sum += f * f
	}
	return math.Sqrt(sum / float64(n))
}
