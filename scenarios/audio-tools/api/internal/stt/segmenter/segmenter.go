// Package segmenter is the transport-free streaming STT orchestrator.
//
// One Segmenter is constructed per session by the transport adapter
// (Connect bidi handler, browser WS handler). It owns:
//
//   - session lifecycle (start, cancel, terminal Done)
//   - candidate-provider enumeration (via sttchain.Chain.StreamCandidates)
//   - strategy negotiation (via stt.Selector)
//   - chunks-in / events-out channel ownership (closes events on return)
//
// The Segmenter knows nothing about the wire shape on either side: the
// transport translates inbound frames into AudioChunks and outbound
// StreamEvents into wire messages.
package segmenter

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/catalog"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	voice "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/quality"
	"audio-tools/internal/stt/session"
	"audio-tools/internal/stt/strategy"
	"audio-tools/internal/text/normalizer"
)

// Deps is the long-lived dependency bundle held by a Segmenter
// factory. Transports build one Deps at startup and reuse it across
// sessions.
type Deps struct {
	Chain    *sttchain.Chain
	Selector *stt.Selector
	// Engine is the audio-format substrate. The Segmenter routes inbound
	// chunks through it to guarantee PCM-consuming strategies receive
	// canonical PCM. May be nil — a default Engine is built lazily.
	Engine *audioformat.Engine

	// Registry is the engine-capability manifest. When set, the egress gate's
	// stage set is derived from the active engine's manifest entry. nil falls
	// back to a direct cfg-driven gate (preserves pre-manifest test behavior).
	Registry       *catalog.EngineRegistry
	EngineResolver *catalog.LiveResolver

	// PrepareSpeaker captures the policy for this session. Only admission
	// invokes it. Route observation must never start a verification worker.
	PrepareSpeaker func(context.Context) (egress.SpeakerIsolation, ingress.TargetExtractor)
}

// Segmenter is the per-session orchestrator. Construct via New, call
// Run exactly once, then discard.
type Segmenter struct {
	deps      Deps
	isolation egress.SpeakerIsolation
	extractor ingress.TargetExtractor
}

// New constructs a Segmenter bound to the supplied dependencies.
func New(deps Deps) *Segmenter {
	return &Segmenter{deps: deps}
}

// ObserveRoute resolves admission for an ordinary stream without opening a
// provider stream or changing local resource lifecycle.
func (s *Segmenter) ObserveRoute(ctx context.Context, start sttchain.StreamStart, cfg stt.StreamConfig) (stt.Selection, string, error) {
	return s.selectRoute(ctx, start, cfg, true)
}

func (s *Segmenter) selectRoute(ctx context.Context, start sttchain.StreamStart, cfg stt.StreamConfig, observe bool) (stt.Selection, string, error) {
	if s == nil || s.deps.Chain == nil || s.deps.Selector == nil {
		return stt.Selection{}, "", fmt.Errorf("audio-tools/stt/segmenter: Segmenter requires a Chain and Selector")
	}
	// Resolve + stamp the active engine id onto the start so the chain can
	// pick the right Local-tier provider (Whisper vs Kyutai). Both are
	// Local-tier engines distinguished only by this id; resolving it here
	// (the single per-session orchestration point) keeps engine selection out
	// of the transports.
	engineID := cfg.EngineID
	if cfg.RequestEngineID != "" {
		if cfg.RequestEngineID != engineID {
			cfg.StrategyPreference = stt.PreferenceAuto
		}
		engineID = cfg.RequestEngineID
		start.LocalOnly = true
	}
	if engineID != "" || s.deps.Registry == nil {
		return s.selectEngine(ctx, start, cfg, engineID, observe)
	}
	resolution := s.resolveEngines(ctx, observe)
	if resolution.Selected == "" {
		for _, engine := range s.deps.Registry.Engines() {
			if engine.AttachOnly && cfg.Mode != stt.ModeOff {
				if err := s.deps.Chain.AttachedCompositionFailure(ctx, engine.ID); err != nil {
					return stt.Selection{}, engine.ID, err
				}
			}
		}
		return stt.Selection{}, "", catalog.ErrNoServiceableEngine
	}
	if cfg.Mode == stt.ModeOff {
		return s.selectEngine(ctx, start, cfg, resolution.Selected, observe)
	}

	// Model ranking applies only to new automatic turns. Resolve a local
	// provider before tier fallback and keep explicit or resumed routes fixed.
	localStart := start
	localStart.LocalOnly = true
	var firstErr error
	var firstEngine string
	models := catalog.DefaultModels()
	for _, id := range resolution.RankedEngineIDs {
		selection, _, err := s.selectEngine(ctx, localStart, cfg, id, observe)
		if err == nil {
			if model, known := models.ByEngineModelID(id, selection.Provider.Model()); known {
				if !model.Speaks(start.Language) {
					continue
				}
			} else if !models.EngineSupportsLanguage(id, start.Language) {
				continue
			}
			return selection, id, nil
		}
		if firstErr == nil {
			firstErr, firstEngine = err, id
		}
	}
	if firstErr != nil {
		// Preserve the established tier fallback for requests that already
		// carry an explicit BYOK key. It cannot outrank any eligible local model.
		if !start.LocalOnly && start.BYOKKey != "" {
			if selection, id, err := s.selectEngine(ctx, start, cfg, firstEngine, observe); err == nil {
				return selection, id, nil
			}
		}
		return stt.Selection{}, firstEngine, firstErr
	}
	return stt.Selection{}, "", stt.ErrNoEligibleProvider
}

func (s *Segmenter) resolveEngines(ctx context.Context, observe bool) catalog.Resolution {
	if s.deps.EngineResolver != nil {
		resolution, err := s.deps.EngineResolver.ResolveForAdmission(ctx, s.deps.Registry)
		if err == nil || errors.Is(err, catalog.ErrNoServiceableEngine) {
			return resolution
		}
	}
	resolution, _ := s.deps.Registry.Resolve(func(id string) bool {
		engine, ok := s.deps.Registry.Engine(id)
		if !ok || engine.Kind != catalog.EngineKindLocalResource {
			return false
		}
		if observe {
			return s.deps.Chain.LocalEngineServiceable(ctx, id)
		}
		return s.deps.Chain.LocalEngineAvailable(ctx, id)
	})
	return resolution
}

func (s *Segmenter) selectEngine(ctx context.Context, start sttchain.StreamStart, cfg stt.StreamConfig, engineID string, observe bool) (stt.Selection, string, error) {
	start.EngineID = engineID
	cfg.EngineID = engineID

	candidates, err := s.deps.Chain.StreamCandidates(ctx, start, observe)
	if err != nil {
		var mismatch *sttchain.StreamCompositionError
		if cfg.Mode != stt.ModeOff || !errors.As(err, &mismatch) {
			return stt.Selection{}, engineID, err
		}
	}
	eligibility := make([]stt.ProviderEligibility, 0, len(candidates))
	for _, p := range candidates {
		eligibility = append(eligibility, stt.ProviderEligibility{
			Provider:  p,
			Tier:      p.Type(),
			Available: true,
		})
	}

	selection, err := s.deps.Selector.Select(ctx, cfg, start, eligibility)
	return selection, engineID, err
}

// Run drives the session: negotiates a strategy via the selector,
// invokes Strategy.Run, and closes events when the strategy returns
// (success or error). The strategy is responsible for emitting a
// terminal StreamEventDone; Run does not synthesize one.
//
// Run respects ctx cancellation: when ctx fires before the strategy
// returns, the strategy sees it via the same ctx and is expected to
// drain and exit promptly.
func (s *Segmenter) Run(
	ctx context.Context,
	start sttchain.StreamStart,
	cfg stt.StreamConfig,
	chunks <-chan sttchain.AudioChunk,
	events chan<- sttchain.StreamEvent,
) error {
	prepared, _ := s.Prepare(ctx, start, cfg)
	return prepared.Run(ctx, start, chunks, events)
}

var ErrSegmentSeparationUnavailable = errors.New("segment separation requires a new whisper-local VAD turn with active speaker filtering, enrolled profiles and a ready extraction model")

type PreparedStream struct {
	Run           func(context.Context, sttchain.StreamStart, <-chan sttchain.AudioChunk, chan<- sttchain.StreamEvent) error
	LocalEngineID string
	NativeRoute   session.NativeRoute
}

// Prepare resolves once and returns a runnable session. Transports must reject
// a preparation error before acknowledging PCM. Run retains terminal events
// for in-process callers.
func (s Segmenter) Prepare(ctx context.Context, start sttchain.StreamStart, cfg stt.StreamConfig) (PreparedStream, error) {
	// The local verifier and decoder have independent startup paths. Join
	// both before acknowledging PCM. The value receiver keeps the stage
	// instances on this prepared turn, including during retained replay.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var speaker sync.WaitGroup
	if load := s.deps.PrepareSpeaker; load != nil {
		speaker.Go(func() {
			s.isolation, s.extractor = load(ctx)
		})
	}
	selection, engineID, err := s.selectRoute(ctx, start, cfg, false)
	if err != nil {
		cancel()
	}
	speaker.Wait()
	cfg.EngineID = engineID
	gate := quality.New(cfg, s.deps.Registry, s.isolation).Gate()
	if err == nil {
		vad, ok := selection.Strategy.(*strategy.VADSegmenter)
		protected := !gate.AllowsUnmarkedText()
		if cfg.SegmentSeparation && (!ok || !protected || start.SkipSpeakerVerification || s.extractor == nil ||
			cfg.RequestEngineID != "whisper-local" || engineID != cfg.RequestEngineID || selection.Tier != sttchain.TierLocal) {
			err = ErrSegmentSeparationUnavailable
		} else if ok && protected {
			// Unverified previews cannot be published. Keep the selected
			// strategy immutable and separate just once, after segmentation.
			local := *vad
			local.PreviewIntervalMs = 0
			if cfg.SegmentSeparation {
				local.Separate = ingress.NewSegmentExtraction(s.extractor)
				s.extractor = nil
			}
			selection.Strategy = &local
		}
	}
	prepared := PreparedStream{}
	if err == nil && selection.Tier == sttchain.TierLocal && selection.Kind != sttchain.StrategyBuffered {
		prepared.LocalEngineID = engineID
		if selection.Kind == sttchain.StrategyPassthrough && engineID != "" && selection.Provider.Model() != "" {
			prepared.NativeRoute = session.NativeRoute{EngineID: engineID, ModelID: selection.Provider.Model()}
		}
	}
	prepared.Run = func(ctx context.Context, start sttchain.StreamStart, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent) error {
		defer close(events)
		if err != nil {
			emitTerminal(events, err)
			return err
		}
		return s.runAdmitted(ctx, start, cfg, selection, gate, chunks, events)
	}
	return prepared, err
}

func (s *Segmenter) runAdmitted(ctx context.Context, start sttchain.StreamStart, cfg stt.StreamConfig, selection stt.Selection, gate *egress.Gate, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent) error {
	start.EngineID = cfg.EngineID
	// Native-streaming strategies retain the strict marker for any provider
	// adapter that re-enters Chain.Stream. The direct Passthrough strategy
	// already fails explicitly on provider startup errors.
	start.RequireStreaming = cfg.Mode != stt.ModeOff && selection.Kind == sttchain.StrategyPassthrough

	// PCM-consuming strategies (VADSegment, OverlapAgree) require canonical
	// PCM. Route the inbound chunks through the audioformat substrate here
	// — the single per-session injection point both transports inherit, so
	// the WS and Connect paths cannot drift. BufferedFallback and
	// Passthrough see the raw bytes. The batch or streaming adapter handles
	// its own container support.
	pcmChunks := chunks
	var timeline *AudioTimeline
	// captureFailure carries a terminal timeline-capture error to the egress
	// stage. It stays nil for the raw (non-normalized) path, which has no
	// timeline capture.
	var captureFailure <-chan error
	// A browser PCM stream already satisfies the manifest's
	// `requires.pcm16kMono` contract. Avoid inserting even the otherwise cheap
	// identity decoder: its extra goroutine/channel boundary delays the first
	// chunk reaching a native streaming provider. Non-canonical formats and
	// PCM-consuming VAD/overlap strategies still use the normal normalizer.
	normalizeInput := shouldNormalizeInput(selection.Kind, start.InputFormat, s, cfg.EngineID)
	var enhancement *ingress.Pipeline
	if requiresPCMDecode(selection.Kind) {
		enhancement = s.buildIngress(cfg)
	}
	var coverage *transformedCoverage
	trackCtx := ctx
	if normalizeInput || enhancement != nil {
		var stopTracking context.CancelFunc
		trackCtx, stopTracking = context.WithCancel(ctx)
		defer stopTracking()
		coverage = &transformedCoverage{}
		chunks, coverage.source = trackChunkDrain(trackCtx, chunks, nil)
		pcmChunks = chunks
	}
	if normalizeInput {
		normalized, nstart, cleanup, nerr := s.normalizeChunks(ctx, start, chunks, events)
		if nerr != nil {
			return nerr // error + Done already emitted
		}
		defer cleanup()
		timeline = NewAudioTimeline(0)
		pcmChunks, captureFailure = captureTimeline(ctx, timeline, normalized)
		start = nstart
	}

	// Pre-recognition ingress enhancement (denoise). Scoped to the Whisper
	// PCM-buffering strategies (VADSegment/OverlapAgree) — the streaming
	// Passthrough engines are validated separately — and gated on config +
	// ffmpeg availability inside buildIngress. Wraps the canonical-PCM stream
	// so both the server-side VAD and Whisper see the cleaned audio.
	if enhancement != nil {
		pcmChunks, coverage.beforeEnhancement = trackChunkDrain(trackCtx, pcmChunks, nil)
		enhanced, cleanup, ierr := enhancement.Process(ctx, pcmChunks)
		if ierr != nil {
			emitTerminal(events, ierr)
			return ierr
		}
		defer cleanup()
		pcmChunks, coverage.strategy = trackChunkDrain(trackCtx, enhanced, coverage)
	} else if coverage != nil {
		pcmChunks, coverage.strategy = trackChunkDrain(trackCtx, pcmChunks, nil)
	}

	// Stamp the session VAD-filter lever onto the start so every batch call
	// the strategy makes enables faster-whisper's silence filter.
	start.VADFilter = cfg.VADFilterEnabled
	start.SegmentSilenceMs = cfg.SegmentSilenceMs

	// Post-recognition egress gate: the single seam every SegmentEvent
	// passes through before the wire. The strategy writes to an internal
	// channel; the interceptor runs each segment through the gate and
	// forwards the surviving events. Strategies never see the gate.
	inner := make(chan sttchain.StreamEvent)
	forwardDone := make(chan error, 1)
	go runEgress(ctx, start.Dictation, gate, timeline, inner, events, captureFailure, coverage, forwardDone)
	cursor := sttchain.NewConsumptionCursor(func(ev sttchain.StreamEvent) {
		select {
		case inner <- ev:
		case <-ctx.Done():
		}
	}, 1600)

	if buffered, ok := selection.Strategy.(*strategy.BufferedFallback); ok && !start.SkipSpeakerVerification && audioformat.CodecFromString(start.InputFormat).IsCanonicalPCM() {
		local := *buffered
		local.Extractor = s.extractor
		selection.Strategy = &local
	}
	err := selection.Strategy.Run(ctx, start, pcmChunks, inner, cursor)
	cursor.Flush()
	close(inner)
	captureErr := <-forwardDone
	if coverage != nil && err == nil && captureErr == nil && ctx.Err() == nil {
		if ack := coverage.finalAcknowledgement(); ack != nil {
			select {
			case events <- sttchain.StreamEvent{Kind: sttchain.StreamEventAcknowledgement, Acknowledgement: ack}:
			case <-ctx.Done():
			}
		}
	}
	// Preserve both failures when both happened (for example ctx.Canceled plus
	// a rejected timeline range) so a caller cannot mistake a truncation for a
	// clean cancellation. errors.Is still matches either cause.
	if captureErr == nil {
		return err
	}
	return errors.Join(err, captureErr)
}

func shouldNormalizeInput(kind sttchain.StrategyKind, inputFormat string, s *Segmenter, engineID string) bool {
	if !s.requiresPCM(kind, engineID) {
		return false
	}
	// The browser voice provider declares canonical 16 kHz mono PCM. Re-running
	// that stream through ffmpeg adds a buffering boundary and can delay the
	// first VAD frame by seconds. The requirement gate above still controls
	// non-canonical formats and engine manifests; canonical input is already
	// satisfied for every PCM-consuming strategy.
	return !audioformat.CodecFromString(inputFormat).IsCanonicalPCM()
}

// buildIngress constructs the per-session pre-recognition enhancement pipeline,
// composing (in order) denoise then target-speaker extraction. Both stages are
// engine-agnostic (they operate on canonical PCM upstream of recognition), so
// they are gated here on capability + config rather than via a per-engine
// manifest flag. Returns nil when no stage applies (the Pipeline is then never
// wired — zero overhead).
//
//   - Denoise: enabled in config AND ffmpeg available. "config on but no ffmpeg"
//     degrades to a no-op (mirrors the selector's BufferedFallback downgrade).
//   - Extraction: a SpeakerExtraction extractor was built for the session (the
//     transport builds it only when extraction is enabled + a profile is bound).
//
// Ordering: denoise first, then extraction (isolate the target speaker from
// any remaining co-occurring voices). Denoising is opt-in because its effect
// varies by noise type and can lower recognition accuracy.
func (s *Segmenter) buildIngress(cfg stt.StreamConfig) *ingress.Pipeline {
	var enhancers []ingress.Enhancer

	if cfg.DenoiseEnabled {
		eng := s.deps.Engine
		if eng == nil {
			eng = audioformat.New()
		}
		if eng.HasFfmpeg() {
			enhancers = append(enhancers, ingress.DenoiseEnhancer{Runner: eng})
		}
	}

	if s.extractor != nil {
		enhancers = append(enhancers, ingress.ExtractionEnhancer{Extractor: s.extractor})
	}

	if len(enhancers) == 0 {
		return nil
	}
	return ingress.NewPipeline(enhancers...)
}

// runEgress reads events from the strategy's inner channel, runs each
// SegmentEvent through the gate, and forwards survivors to out. Dropped
// segments are suppressed; rejected segments become a speaker-rejection
// event. When any segment was suppressed, the terminal Done's FinalText is
// rebuilt from the surviving segment texts so the final transcript matches
// what the consumer actually saw.
//
// captureFailure reports a terminal timeline-capture error. The capture
// goroutine closes the strategy's input after reporting it, so the strategy
// sees EOF and emits its usual Done. A rejected range must not look like a
// clean end-of-stream, so an Error event is inserted immediately before that
// Done. runEgress reports the error on done (buffered, so Run can join it into
// the returned error) after in is drained.
func runEgress(ctx context.Context, dictation bool, gate *egress.Gate, timeline *AudioTimeline, in <-chan sttchain.StreamEvent, out chan<- sttchain.StreamEvent, captureFailure <-chan error, coverage *transformedCoverage, done chan<- error) {
	emit := func(ev sttchain.StreamEvent) {
		if ctx.Err() != nil {
			return
		}
		select {
		case out <- ev:
		case <-ctx.Done():
		}
	}
	// Terminal events remain useful after cancellation: callers still need to
	// observe why the stream ended. Prefer delivery when possible, but never
	// let a canceled transport hold teardown open if it stopped receiving.
	emitTerminal := func(ev sttchain.StreamEvent) {
		select {
		case out <- ev:
		case <-ctx.Done():
			select {
			case out <- ev:
			default:
			}
		}
	}
	var captureErr error
	// captureError latches the first capture failure. It never blocks: the
	// capture goroutine buffers the error before closing the chunk channel.
	captureError := func() error {
		if captureErr != nil {
			return captureErr
		}
		select {
		case captureErr = <-captureFailure:
		default:
		}
		return captureErr
	}
	var finalParts []string
	var review string
	var segments int
	gatedAny := false
	sawDone := false
	requiresSegmentPolicy := !gate.AllowsUnmarkedText()
	for ev := range in {
		switch ev.Kind {
		case sttchain.StreamEventAcknowledgement:
			if coverage != nil {
				coverage.ack = ev.Acknowledgement
			} else {
				emit(ev)
			}
		case sttchain.StreamEventSegment:
			segments++
			seg := ev.Segment
			if seg == nil {
				emit(ev)
				continue
			}
			if len(seg.Audio) == 0 && timeline != nil && seg.EndSample > seg.StartSample {
				bound := timeline.Lookup(seg.StartSample, seg.EndSample)
				if bound.Status == AudioRangeAttached {
					seg.Audio = bound.PCM
				}
			}
			seg.Text = voice.NormalizeTranscriptText(seg.Text)
			dec := gate.Apply(ctx, egress.SegmentDecision{
				FallbackUsed:     seg.ExtractionFailed || coverage.extractionFailed(seg.StartSample, seg.EndSample),
				ReviewablePhrase: dictation && voice.IsAmbiguousPhrase(seg.Text),
				Text:             seg.Text,
				Language:         seg.DetectedLanguage,
				Confidence:       seg.Confidence,
				Audio:            seg.Audio,
			})
			switch dec.Outcome {
			case egress.Review:
				gatedAny = true
				review = dec.Text
			case egress.Drop:
				gatedAny = true
			case egress.Reject:
				gatedAny = true
				emit(sttchain.StreamEvent{
					Kind: sttchain.StreamEventSpeakerRejection,
					SpeakerRejection: &sttchain.SpeakerRejectionEvent{
						Reason:             dec.Reason,
						SpeakerPolicyCause: dec.SpeakerPolicyCause,
						FallbackUsed:       dec.FallbackUsed,
						Score:              dec.Score,
						Threshold:          dec.Threshold,
					},
				})
			default: // Emit
				// Strip gate-only fields so they never reach the wire.
				seg.Text = dec.Text
				seg.SpeakerPolicy = dec.SpeakerPolicy
				seg.SpeakerPolicyCause = dec.SpeakerPolicyCause
				seg.Confidence = nil
				seg.Audio = nil
				finalParts = append(finalParts, seg.Text)
				emit(ev)
			}
		case sttchain.StreamEventPartial:
			// The preview event carries no source range to verify. The
			// completed segment still goes through the exact audio gate.
			if !requiresSegmentPolicy {
				if ev.Partial != nil {
					ev.Partial.Text = voice.NormalizeTranscriptText(ev.Partial.Text)
				}
				emit(ev)
			}
		case sttchain.StreamEventDone:
			sawDone = true
			if err := captureError(); err != nil {
				emitTerminal(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: err})
			}
			if ev.Done != nil {
				ev.Done.ReviewText = ""
				if segments == 1 && len(finalParts) == 0 && captureErr == nil {
					ev.Done.ReviewText = review
				}
				if gatedAny || requiresSegmentPolicy {
					ev.Done.FinalText = normalizer.JoinSegments(finalParts...)
				} else {
					ev.Done.FinalText = voice.NormalizeTranscriptText(ev.Done.FinalText)
				}
			}
			emitTerminal(ev)
		default:
			if ev.Kind == sttchain.StreamEventError {
				emitTerminal(ev)
			} else {
				emit(ev)
			}
		}
	}
	// Strategies always emit Done, but a strategy that returned an error
	// without one must still surface a truncation rather than ending silently.
	if !sawDone {
		if err := captureError(); err != nil {
			emitTerminal(sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: err})
		}
	}
	done <- captureErr
}

// captureTimeline appends canonical PCM before any strategy or ingress stage
// consumes it. Provider adapters only translate recognition output; they never
// own a duplicate cross-cutting audio buffer.
//
// The returned failure channel carries at most one terminal error (a range
// rejected by AudioTimeline) and is closed when capture stops. A rejected range
// stops the stream; silently closing the chunk channel, as the previous
// signature did, made a truncated tail indistinguishable from a clean
// end-of-stream. Callers that genuinely want best-effort capture may ignore the
// channel, but must then accept that a rejected range is invisible.
func captureTimeline(ctx context.Context, timeline *AudioTimeline, in <-chan sttchain.AudioChunk) (<-chan sttchain.AudioChunk, <-chan error) {
	out := make(chan sttchain.AudioChunk, 16)
	failure := make(chan error, 1)
	go func() {
		defer close(out)
		defer close(failure)
		for {
			select {
			case chunk, ok := <-in:
				if !ok {
					return
				}
				if err := timeline.Append(chunk); err != nil {
					// Buffered: this must not block teardown if the strategy
					// has already stopped reading events.
					failure <- fmt.Errorf("audio-tools/stt/segmenter: capture canonical audio timeline: %w", err)
					return
				}
				select {
				case out <- chunk:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, failure
}

// requiresPCMDecode mirrors stt.Selector's gate: only VADSegment and
// OverlapAgree consume canonical PCM frames client-side.
func requiresPCMDecode(kind sttchain.StrategyKind) bool {
	return kind == sttchain.StrategyVADSegment || kind == sttchain.StrategyOverlapAgree
}

// requiresPCM decides whether inbound chunks must be normalized to canonical
// PCM before the strategy runs. VADSegment/OverlapAgree always need it (they
// slice PCM client-side). Passthrough needs it ONLY when the active engine
// declares requires.pcm16kMono in the manifest (Kyutai does; a Passthrough
// BYOK vendor that decodes for itself does not). BufferedFallback hands the
// original bytes to the batch route. Manifest-driven — no engine id
// branching here.
func (s *Segmenter) requiresPCM(kind sttchain.StrategyKind, engineID string) bool {
	if requiresPCMDecode(kind) {
		return true
	}
	if kind == sttchain.StrategyPassthrough && s.deps.Registry != nil {
		return s.deps.Registry.RequiresPCM(engineID)
	}
	return false
}

func emitTerminal(events chan<- sttchain.StreamEvent, err error) {
	events <- sttchain.StreamEvent{Kind: sttchain.StreamEventError, Error: err}
	events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{}}
}
