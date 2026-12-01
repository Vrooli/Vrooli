package stt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"connectrpc.com/connect"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/logx"
	"audio-tools/internal/protomap"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/segmenter"
	"audio-tools/internal/stt/session"
	"audio-tools/internal/sttengine"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// Admission may need a real ASR readiness probe on CPU Whisper. The
// much shorter display-readiness deadline must not decide actual admission.
const streamAdmissionTimeout = 5 * time.Second

// reportStreamActive resolves the engine that will serve this stream to its
// backing local resource and marks that resource's capacity claim active for
// the session, returning the claim id to release on teardown. Returns "" (and
// reports nothing) when capacity reporting is not wired, the engine is not a
// local resource, or the registry is unavailable. Best-effort and advisory.
func (h *connectHandler) reportStreamActive(ctx context.Context, engineID string) string {
	if h.deps.Capacity == nil || h.deps.Registry == nil {
		return ""
	}
	if engineID == "" {
		if resolution, err := h.resolveEngine(ctx); err == nil {
			engineID = resolution.Selected
		}
	}
	engine, ok := h.deps.Registry.Engine(engineID)
	if !ok || engine.Kind != sttengine.KindLocalResource || engine.Resource == "" {
		return ""
	}
	return h.deps.Capacity.Active(ctx, engine.Resource)
}

// TranscribeStream is the native Connect bidi entry to the same admission,
// STT pipeline and session ledger used by the browser WebSocket.
//
// Wire shape on the Connect side:
//
//	Client → server:  StreamStart { ... }, then AudioChunk*, then StreamEnd
//	Server → client:  StreamPartial*, StreamSegment*, StreamWakeWord*,
//	                  StreamSpeakerRejection*, StreamError?, StreamDone
//
// The chain returns a typed `<-chan sttchain.StreamEvent`; this handler
// translates each event to its proto counterpart and forwards it.
//
// Provider and strategy admission precede PCM acceptance.
func (h *connectHandler) TranscribeStream(
	ctx context.Context,
	stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent],
) error {
	return h.transcribeStream(ctx, connectBidiStreamTransport{BidiStream: stream})
}

func (h *connectHandler) transcribeStream(ctx context.Context, stream transcribeStreamTransport) error {
	startCfg, registry, ledger, resumed, releaseAdmission, err := h.openStreamSession(ctx, stream)
	if err != nil {
		return err
	}
	defer func() {
		logStreamHandlerFailure(h.deps.Logger, "park_native_replay", releaseAdmission())
	}()
	boundRoute := ledger.NativeRoute()
	actor := nativeStreamActor(ctx)
	if boundRoute.Actor != "" {
		if !nativeStartMatches(boundRoute, startCfg) {
			return connect.NewError(connect.CodeFailedPrecondition, session.ErrRouteConflict)
		}
		if turn := h.nativeTurns.find(ledger); turn != nil {
			return turn.attach(ctx, stream, startCfg)
		}
	}
	env := envelope.FromConnectStream(stream.RequestHeader())
	start := sttchain.StreamStart{
		ProtocolVersion:         startCfg.ProtocolVersion,
		SessionID:               startCfg.SessionId,
		Generation:              startCfg.Generation,
		ResumeToken:             startCfg.ResumeToken,
		Language:                startCfg.Language,
		InitialPrompt:           startCfg.InitialPrompt,
		SkipSpeakerVerification: startCfg.SkipSpeakerVerification,
		// input_format declares the inbound codec; empty proto enum maps to
		// "" so the Segmenter sniffs the first chunk.
		InputFormat:     protomap.AudioFormatFromProto(startCfg.GetInputFormat()),
		InputSampleRate: startCfg.GetInputSampleRateHz(),
		UserIdentity:    env.UserIdentity,
	}

	accepted := protoSessionStatus(&sttchain.SessionStatusEvent{
		SessionID: startCfg.SessionId, Generation: startCfg.Generation, State: "accepted",
	})
	if boundRoute != (session.NativeRoute{}) {
		state := ledger.MetadataSnapshot()
		if resumed && state.TerminalReason == session.TerminalCompleted && (state.CommittedCount > 0 || boundRoute.Actor != "") {
			if err := stream.Send(accepted); err != nil {
				return err
			}
			// Recover a lost final directly from its completed ledger. Opening
			// another recognizer would make an already-finished turn depend on
			// current provider availability.
			done := &sttchain.DoneEvent{LockedTier: sttchain.TierLocal, ProviderID: boundRoute.EngineID, ModelID: boundRoute.ModelID}
			return h.finishStream(ctx, stream, registry, ledger, start.Generation, make(map[string]struct{}), streamForwardResult{terminal: done}, nil)
		}
	}
	cfg, err := h.resolveStreamPipelineConfig(ctx)
	if err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	cfg.RequestEngineID = streamStartEngineID(startCfg)
	if boundRoute != (session.NativeRoute{}) {
		// The durable ledger, rather than a reconnect's parameters or the
		// current saved configuration, owns the native processing route.
		cfg.EngineID = boundRoute.EngineID
		cfg.RequestEngineID = boundRoute.EngineID
		cfg.StrategyPreference = sttpkg.PreferencePassthrough
	}
	if cfg.RequestEngineID == "" {
		start.BYOKProvider, start.BYOKKey = h.applyDefaultCredential(ctx, "stt", env.Provider, env.Key)
	}

	seg := segmenter.New(segmenter.Deps{Chain: h.deps.Chain, Selector: h.deps.Selector, Engine: h.deps.Engine, Registry: h.deps.Registry, EngineResolver: h.deps.EngineResolver, SpeakerIsolation: currentSpeakerIsolation(h.deps), SpeakerExtraction: currentSpeakerExtraction(h.deps)})
	admissionCtx, cancelAdmission := context.WithTimeout(ctx, streamAdmissionTimeout)
	run, selectedRoute, err := seg.Prepare(admissionCtx, start, cfg)
	admissionErr := admissionCtx.Err()
	cancelAdmission()
	var mismatch *sttchain.StreamCompositionError
	if errors.As(err, &mismatch) {
		return mapChainError(err)
	}
	if selectedRoute != (session.NativeRoute{}) && (boundRoute.Actor != "" || boundRoute == (session.NativeRoute{})) {
		selectedRoute = bindRetainedNativeRoute(selectedRoute, startCfg, actor)
	}
	if boundRoute != (session.NativeRoute{}) && selectedRoute != boundRoute {
		if selectedRoute == (session.NativeRoute{}) {
			return connect.NewError(connect.CodeUnavailable, sttchain.ErrNativeRecognizerInterrupted)
		}
		return connect.NewError(connect.CodeFailedPrecondition, session.ErrRouteConflict)
	}
	if err != nil {
		return mapChainError(err)
	}
	if admissionErr != nil {
		return connect.NewError(connect.CodeUnavailable, sttpkg.ErrNoEligibleProvider)
	}
	if selectedRoute != (session.NativeRoute{}) {
		newBinding, err := ledger.BindNativeRoute(selectedRoute)
		if errors.Is(err, session.ErrResourceExhausted) {
			if !resumed {
				_ = registry.RemoveContext(ctx, startCfg.SessionId)
			}
			return connect.NewError(connect.CodeResourceExhausted, err)
		}
		if err != nil {
			return connect.NewError(connect.CodeFailedPrecondition, err)
		}
		// Persist a retained authority before attaching any transport. Legacy
		// first-open routes still persist with the first PCM.
		if selectedRoute.Actor != "" || (newBinding && resumed) {
			if err := registry.PersistContext(ctx, ledger); err != nil {
				return connect.NewError(connect.CodeInternal, err)
			}
		}
	}
	runTurn := func(ownerCtx context.Context, ownerStream transcribeStreamTransport, retained bool) error {
		return h.runAdmittedStream(ownerCtx, ownerStream, registry, ledger, resumed, &start, cfg, run, accepted, retained)
	}
	if selectedRoute.Actor != "" {
		cfg.EngineID, cfg.RequestEngineID = selectedRoute.EngineID, selectedRoute.EngineID
		start.Generation = 0 // Segment identity is stable across owner recreation.
		start.AbortOnCancel = true
		start.BYOKProvider, start.BYOKKey, start.ResumeToken = "", "", ""
		start.UserIdentity = actor
		return h.nativeTurns.serve(ctx, stream, startCfg, registry, ledger, h.deps.StreamIdleTimeout, h.deps.NativeTurnLifetime, h.deps.Logger, runTurn)
	}
	ledger.ReleaseOpeningActor(actor)
	return runTurn(ctx, stream, false)
}

func (h *connectHandler) runAdmittedStream(
	ctx context.Context, stream transcribeStreamTransport, registry *session.Registry, ledger *session.Ledger,
	resumed bool, start *sttchain.StreamStart, cfg sttpkg.StreamConfig,
	run func(context.Context, sttchain.StreamStart, <-chan sttchain.AudioChunk, chan<- sttchain.StreamEvent) error,
	accepted *sttv1.TranscribeStreamEvent, retained bool,
) error {
	// Confirm admission before the client starts sending PCM. Browser consumers
	// use this response as the server-side readiness boundary; without it, a
	// client that correctly waits for admission before sending would deadlock.
	if err := stream.Send(accepted); err != nil {
		return err
	}
	// A processed acknowledgement may have compacted the PCM that produced a
	// committed segment before the browser received that segment. On resume,
	// replay the durable commits from the ledger before processing any retained
	// audio. Consumers deduplicate these stable segment IDs across reconnects.
	delivered := make(map[string]struct{})
	if resumed {
		if _, err := replayCommittedSegments(stream, ledger, start.Generation, delivered); err != nil {
			return err
		}
	}

	chunkCh := make(chan sttchain.AudioChunk, 16)
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	idleTimeout := h.deps.StreamIdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = defaultStreamIdleTimeout
	}
	timerFactory := h.deps.StreamIdleTimerFactory
	if timerFactory == nil {
		timerFactory = newWallStreamIdleTimer
	}
	// Report transcription activity to the capacity broker for the whole session
	// (advisory, best-effort): mark the backing local resource active now and
	// idle when the session ends. Bracketing the session — not each segment —
	// avoids active/idle thrash from the per-segment Transcribe calls. Idle uses
	// a detached context because streamCtx is cancelled on session teardown.
	activeEngine := cfg.EngineID
	if cfg.RequestEngineID != "" {
		activeEngine = cfg.RequestEngineID
	}
	if claimID := h.reportStreamActive(ctx, activeEngine); claimID != "" {
		defer h.deps.Capacity.Idle(context.WithoutCancel(ctx), claimID)
	}

	events := make(chan sttchain.StreamEvent, 16)
	runErrCh := make(chan error, 1)
	runDone := make(chan struct{})
	var releaseNativeRun func() error
	if !retained && ledger.NativeRoute() != (session.NativeRoute{}) {
		// A transport-owned native fallback has no detached grace owner,
		// but its decoder can still outlive the HTTP handler on cancellation.
		var err error
		releaseNativeRun, err = registry.PinNativeReplay(ctx, ledger)
		if err != nil {
			return connect.NewError(connect.CodeUnavailable, err)
		}
	}
	go func() {
		defer close(runDone)
		if releaseNativeRun != nil {
			defer func() {
				logStreamHandlerFailure(h.deps.Logger, "park_native_replay", releaseNativeRun())
			}()
		}
		runErrCh <- run(streamCtx, *start, chunkCh, events)
	}()

	if retained {
		defer func() {
			cancel()
			<-runDone
		}()
	}

	forwarded := make(chan streamForwardResult, 1)
	go func() {
		forwarded <- h.forwardStreamEvents(ctx, streamCtx, stream, registry, ledger, start, events, resumed, delivered)
	}()

	// The server ledger is authoritative for any audio that remains unprocessed
	// after a disconnect. Feed that retained prefix into the new pipeline before
	// accepting new client data; on resume the browser may already have compacted
	// these chunks after receiving an adapter-acceptance acknowledgement. Client
	// retries of the same sequence are then deduplicated by the ledger.
	if resumed {
		if replay := ledger.Snapshot().Replay; len(replay) > 0 {
			replayCtx, stopReplay := context.WithCancel(streamCtx)
			progress := make(chan struct{}, 1)
			replayWatch := watchStreamIdle(replayCtx, timerFactory(idleTimeout), idleTimeout, progress, nil, cancel)
			err := feedStreamReplay(streamCtx, replay, chunkCh, progress, runDone, runErrCh, forwarded)
			stopReplay()
			<-replayWatch.stopped
			if replayWatch.timedOut() {
				// Replay has no new client input to fail. Its original audio
				// and backfilled commits remain available to the next attempt.
				err := connect.NewError(connect.CodeUnavailable, errStreamReplayStalled)
				logStreamHandlerFailure(h.deps.Logger, "replay_stalled", err)
				return err
			}
			if errors.Is(err, sttchain.ErrNativeRecognizerInterrupted) {
				return retainNativeInterruption(ctx, registry, ledger)
			}
			if err != nil {
				return err
			}
		}
	}
	activity := make(chan struct{}, 1)
	inputDone := make(chan struct{})
	// Receive can block on the transport. Cancel the pipeline on an idle
	// client so the handler can return and tear down the pending Receive.
	var inputWatch streamIdleWatch
	if !retained {
		inputWatch = watchStreamIdle(streamCtx, timerFactory(idleTimeout), idleTimeout, activity, inputDone, cancel)
	}
	pumpErr := h.pumpStreamChunks(streamCtx, cancel, stream, registry, ledger, chunkCh, activity, inputDone)

	result := <-forwarded
	err := result.err
	if err != nil {
		logStreamHandlerFailure(h.deps.Logger, "forward_events", err)
		return err
	}
	if !retained && inputWatch.timedOut() {
		// Do not join the input pump: its synchronous Receive may still be
		// blocked. Returning tears down the Connect transport and unblocks it.
		cancel()
		ledger.Fail(session.TerminalReason("input_idle_timeout"))
		if err := registry.PersistContext(ctx, ledger); err != nil {
			logStreamHandlerFailure(h.deps.Logger, "idle_persist", err)
			return connect.NewError(connect.CodeInternal, err)
		}
		return nil
	}

	var pumpFailure error
	select {
	case pumpFailure = <-pumpErr:
	case <-runDone:
		// A provider can fail before the client sends StreamEnd. In that case
		// Receive may remain blocked for the lifetime of the request. Once the
		// pipeline has stopped, only join the pump if it has already observed
		// the end of input; otherwise close the stream promptly and preserve the
		// unprocessed ledger as a failed, resumable turn.
		select {
		case <-inputDone:
			pumpFailure = <-pumpErr
		default:
			// The pump publishes its result before closing chunkCh. A runner
			// that finished because input failed may win the outer select, so
			// prefer an already-published receive/validation error here.
			pumpFinished := false
			select {
			case pumpFailure = <-pumpErr:
				pumpFinished = true
			default:
			}
			if !pumpFinished {
				runErr := <-runErrCh
				cancel()
				if errors.Is(runErr, sttchain.ErrNativeRecognizerInterrupted) {
					return retainNativeInterruption(ctx, registry, ledger)
				}
				if ctx.Err() != nil || errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
					// Client disconnects can cancel the pipeline before the receive
					// pump has delivered its transport error. Keep that turn resumable.
					if err := registry.PersistContext(context.WithoutCancel(ctx), ledger); err != nil {
						logStreamHandlerFailure(h.deps.Logger, "early_interruption_persist", err)
						return connect.NewError(connect.CodeInternal, err)
					}
					return nil
				}
				if runErr != nil {
					logPostDoneStreamError(h.deps.Logger, start.Language, runErr)
				}
				markStreamPipelineFailure(ledger)
				if err := h.finishStream(ctx, stream, registry, ledger, start.Generation, delivered, result, nil); err != nil {
					logStreamHandlerFailure(h.deps.Logger, "early_pipeline_finish", err)
					return err
				}
				return nil
			}
		}
	}
	runErr := <-runErrCh
	if errors.Is(runErr, sttchain.ErrNativeRecognizerInterrupted) {
		return retainNativeInterruption(ctx, registry, ledger)
	}
	interrupted := ctx.Err() != nil || isStreamTransportInterruption(pumpFailure)
	if runErr != nil && !interrupted {
		logPostDoneStreamError(h.deps.Logger, start.Language, runErr)
		markStreamPipelineFailure(ledger)
	}
	if interrupted {
		if err := registry.PersistContext(context.WithoutCancel(ctx), ledger); err != nil {
			logStreamHandlerFailure(h.deps.Logger, "interruption_persist", err)
			return connect.NewError(connect.CodeInternal, err)
		}
		return nil
	}
	if err := h.finishStream(ctx, stream, registry, ledger, start.Generation, delivered, result, pumpFailure); err != nil {
		logStreamHandlerFailure(h.deps.Logger, "finish", err)
		return err
	}
	return nil
}

var errStreamReplayStalled = errors.New("retained audio replay stalled")
var errStreamReplayEnded = errors.New("stream ended before retained audio replay completed")

func feedStreamReplay(ctx context.Context, replay []session.Chunk, chunks chan<- sttchain.AudioChunk, progress chan<- struct{}, runDone <-chan struct{}, runErrCh <-chan error, forwarded <-chan streamForwardResult) error {
	for _, chunk := range replay {
		select {
		case chunks <- sttchain.AudioChunk{Audio: chunk.Audio, Sequence: chunk.Sequence, StartSample: chunk.StartSample, EndSample: chunk.EndSample}:
			// After the fixed-depth queue fills, only the running pipeline
			// freeing space can make replay progress.
			signalStreamActivity(progress)
		case <-ctx.Done():
			return ctx.Err()
		case <-runDone:
			runErr := <-runErrCh
			if errors.Is(runErr, sttchain.ErrNativeRecognizerInterrupted) {
				if result := <-forwarded; result.err != nil {
					return result.err
				}
				return runErr
			}
			if runErr == nil {
				runErr = errStreamReplayEnded
			}
			return connect.NewError(connect.CodeInternal, runErr)
		case result := <-forwarded:
			if result.err != nil {
				return result.err
			}
			if result.recognizerInterrupted {
				return sttchain.ErrNativeRecognizerInterrupted
			}
			return connect.NewError(connect.CodeInternal, errStreamReplayEnded)
		}
	}
	return nil
}

func retainNativeInterruption(ctx context.Context, registry *session.Registry, ledger *session.Ledger) error {
	if err := registry.PersistContext(context.WithoutCancel(ctx), ledger); err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewError(connect.CodeUnavailable, sttchain.ErrNativeRecognizerInterrupted)
}

func replayCommittedSegments(stream transcribeStreamTransport, ledger *session.Ledger, generation uint64, delivered map[string]struct{}) ([]session.Segment, error) {
	segments := ledger.CommittedSegments()
	for _, committed := range segments {
		if _, seen := delivered[committed.ID]; seen {
			continue
		}
		if err := stream.Send(protoNativeCommit(committed, generation)); err != nil {
			return nil, err
		}
		delivered[committed.ID] = struct{}{}
	}
	return segments, nil
}

func protoNativeCommit(committed session.Segment, generation uint64) *sttv1.TranscribeStreamEvent {
	var tier sttchain.ProviderTier
	if committed.ModelID != "" {
		tier = sttchain.TierLocal
	}
	return protoSegment(&sttchain.SegmentEvent{
		SegmentID:        committed.ID,
		Generation:       generation,
		Text:             committed.Text,
		StartSample:      committed.StartSample,
		EndSample:        committed.EndSample,
		StartMs:          committed.StartSample * 1000 / int64(audioformat.CanonicalSampleRate),
		EndMs:            committed.EndSample * 1000 / int64(audioformat.CanonicalSampleRate),
		SpeakerPolicy:    committed.SpeakerPolicy,
		DetectedLanguage: committed.Language,
		ModelID:          committed.ModelID,
		AlignmentQuality: committed.AlignmentQuality,
		LatencyMs:        committed.LatencyMS,
		ProviderTier:     tier,
	})
}

func logStreamHandlerFailure(lg logx.Logger, stage string, err error) {
	if lg == nil || err == nil {
		return
	}
	cause := err
	for depth := 0; depth < 8; depth++ {
		unwrapped := errors.Unwrap(cause)
		if unwrapped == nil {
			break
		}
		cause = unwrapped
	}
	class := "other"
	switch {
	case errors.Is(err, session.ErrSegmentConflict):
		class = "segment_conflict"
	case errors.Is(err, session.ErrTerminal):
		class = "terminal_ledger"
	case errors.Is(err, session.ErrResourceExhausted):
		class = "ledger_capacity"
	}
	lg.Printf("event=stt_stream_handler_failure stage=%s code=%s error_class=%s error_type=%T cause_type=%T", stage, connect.CodeOf(err), class, err, cause)
}

func isStreamTransportInterruption(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errStreamTransportInterrupted) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pumpErr *streamPumpError
	return errors.As(err, &pumpErr) && pumpErr.stage == "receive" && errors.Is(pumpErr.cause, io.ErrUnexpectedEOF)
}

func markStreamPipelineFailure(ledger *session.Ledger) {
	ledger.Fail(session.TerminalReason("pipeline_failed"))
}

type streamForwardResult struct {
	recognizerInterrupted bool
	terminal              *sttchain.DoneEvent
	coverage              *sttchain.AcknowledgementEvent
	err                   error
}

// forwardStreamEvents translates chain events and commits segments before sending them.
func (h *connectHandler) forwardStreamEvents(
	ctx context.Context,
	streamCtx context.Context,
	stream transcribeStreamTransport,
	registry *session.Registry,
	ledger *session.Ledger,
	start *sttchain.StreamStart,
	events <-chan sttchain.StreamEvent,
	resumed bool,
	delivered map[string]struct{},
) streamForwardResult {
	var result streamForwardResult
	segmentOrdinal := 0
	for ev := range events {
		if streamCtx.Err() != nil {
			continue
		}
		if ev.Kind == sttchain.StreamEventError && errors.Is(ev.Error, sttchain.ErrNativeRecognizerInterrupted) {
			result.recognizerInterrupted = true
			continue
		}
		if ev.Kind == sttchain.StreamEventError && errors.Is(ev.Error, audioformat.ErrStreamDecode) {
			ledger.Fail(session.TerminalReason("input_decode_failed"))
		}
		if ev.Kind == sttchain.StreamEventDone {
			result.terminal = ev.Done
			continue
		}
		if ev.Kind == sttchain.StreamEventAcknowledgement {
			ack := ev.Acknowledgement
			if ack == nil || !ledger.MatchesRetained(ack.ProcessedSequence, ack.ProcessedEndSample) {
				continue
			}
			if result.coverage == nil || ack.ProcessedSequence > result.coverage.ProcessedSequence {
				result.coverage = ack
			}
		}
		if ev.Kind == sttchain.StreamEventSegment && ev.Segment != nil {
			committed, err := commitStreamSegment(ctx, registry, ledger, start, ev.Segment, segmentOrdinal, resumed)
			if err != nil {
				return streamForwardResult{err: err}
			}
			segmentOrdinal++
			if !committed {
				continue
			}
		}
		if out := protoForEvent(ev); out != nil {
			if err := stream.Send(out); err != nil {
				return streamForwardResult{err: err}
			}
			if ev.Kind == sttchain.StreamEventSegment && ev.Segment != nil {
				delivered[ev.Segment.SegmentID] = struct{}{}
			}
		}
	}
	return result
}

func commitStreamSegment(ctx context.Context, registry *session.Registry, ledger *session.Ledger, start *sttchain.StreamStart, segment *sttchain.SegmentEvent, ordinal int, resumed bool) (bool, error) {
	if segment.SegmentID == "" {
		segment.SegmentID = fmt.Sprintf("%s:%d:%d:%d", start.SessionID, ordinal, segment.StartSample, segment.EndSample)
	}
	segment.Generation = start.Generation
	committed := session.Segment{ID: segment.SegmentID, Text: segment.Text, StartSample: segment.StartSample, EndSample: segment.EndSample, SpeakerPolicy: segment.SpeakerPolicy}
	if ledger.NativeRoute().Actor != "" {
		committed.Language = segment.DetectedLanguage
		committed.ModelID = segment.ModelID
		committed.AlignmentQuality = segment.AlignmentQuality
		committed.LatencyMS = segment.LatencyMs
	}
	created, err := ledger.Commit(committed)
	if err != nil {
		if resumed && errors.Is(err, session.ErrSegmentConflict) {
			// The first durable segment owns this identity. A retry can
			// revise its wording or boundaries, so keep the original.
			return false, nil
		}
		ledger.Fail(session.TerminalReason("commit_conflict"))
		return false, connect.NewError(connect.CodeInternal, err)
	}
	if !created {
		return false, nil
	}
	if err := registry.PersistContext(ctx, ledger); err != nil {
		ledger.Fail(session.TerminalReason("persistence_failed"))
		return false, connect.NewError(connect.CodeInternal, err)
	}
	return true, nil
}

// finishStream reconciles both workers, persists the ledger, and emits the
// final acknowledgement and Done event in protocol order.
func (h *connectHandler) finishStream(
	ctx context.Context,
	stream transcribeStreamTransport,
	registry *session.Registry,
	ledger *session.Ledger,
	generation uint64,
	delivered map[string]struct{},
	result streamForwardResult,
	pumpFailure error,
) error {
	if pumpFailure != nil && !errors.Is(pumpFailure, io.EOF) {
		ledger.Fail(session.TerminalReason("input_failed"))
	}
	state := ledger.MetadataSnapshot()
	terminal := result.terminal
	if state.TerminalReason == session.TerminalNone {
		coverage := result.coverage
		switch {
		case terminal == nil:
			ledger.Fail(session.TerminalIncompleteCoverage)
		case terminal.TerminalReason != "" && terminal.TerminalReason != string(session.TerminalCompleted):
			markStreamPipelineFailure(ledger)
		case state.ReceivedSequence == state.ProcessedSequence:
			_ = ledger.Complete()
		case coverage == nil || coverage.ProcessedSequence != state.ReceivedSequence || coverage.ProcessedEndSample != state.ReceivedEndSample:
			ledger.Fail(session.TerminalIncompleteCoverage)
		case ledger.AcknowledgeProcessed(uint64(coverage.ProcessedSequence)) != nil:
			ledger.Fail(session.TerminalReason("processed_ack_failed"))
		default:
			_ = ledger.Complete()
		}
	}
	state = ledger.MetadataSnapshot()
	if err := registry.PersistContext(ctx, ledger); err != nil {
		logStreamHandlerFailure(h.deps.Logger, "finish_persist", err)
		return connect.NewError(connect.CodeInternal, err)
	}
	// The previous transport can finish a durable commit after the initial
	// backfill snapshot. Make sure it appears once on this transport as well.
	segments, err := replayCommittedSegments(stream, ledger, generation, delivered)
	if err != nil {
		logStreamHandlerFailure(h.deps.Logger, "final_backfill", err)
		return err
	}
	ack := &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Acknowledgement{Acknowledgement: &sttv1.StreamAcknowledgement{
		ReceivedSequence: state.ReceivedSequence, ProcessedSequence: state.ProcessedSequence,
		ReceivedEndSample: state.ReceivedEndSample, ProcessedEndSample: state.ProcessedEndSample,
		DeliveryClass: sttv1.StreamDeliveryClass_STREAM_DELIVERY_CLASS_DURABLE,
	}}}
	if err := stream.Send(ack); err != nil {
		logStreamHandlerFailure(h.deps.Logger, "send_ack", err)
		return err
	}
	if terminal == nil {
		terminal = &sttchain.DoneEvent{}
	}
	if len(segments) != 0 {
		var text strings.Builder
		for _, segment := range segments {
			if text.Len() > 0 {
				text.WriteByte(' ')
			}
			text.WriteString(segment.Text)
		}
		terminal.FinalText = text.String()
	}
	terminal.ProcessedSequence = state.ProcessedSequence
	terminal.ProcessedEndSample = state.ProcessedEndSample
	terminal.TerminalReason = string(state.TerminalReason)
	if err := stream.Send(protoDone(terminal)); err != nil {
		logStreamHandlerFailure(h.deps.Logger, "send_done", err)
		return err
	}
	return nil
}

// logStreamPumpFailure records only safe, payload-free stream metadata. The
// underlying error string is intentionally omitted because transport errors
// can include caller-controlled values.
func logStreamPumpFailure(lg logx.Logger, err error, state session.MetadataSnapshot) {
	if lg == nil || err == nil {
		return
	}
	stage, causeKind, connectCode, outcome := streamPumpFailureMetadata(err)
	lastEndSample := int64(-1)
	if state.ReceivedSequence >= 0 {
		lastEndSample = state.ReceivedEndSample
	}
	lg.Printf("event=stt_stream_input_failure stage=%s cause_kind=%s connect_code=%s outcome=%s received_sequence=%d processed_sequence=%d retained_bytes=%d received_end_sample=%d committed_segments=%d",
		stage, causeKind, connectCode, outcome, state.ReceivedSequence, state.ProcessedSequence,
		state.RetainedBytes, lastEndSample, state.CommittedCount)
}

// openStreamSession validates the handshake and opens its durable session ledger.
func (h *connectHandler) openStreamSession(
	ctx context.Context,
	stream transcribeStreamTransport,
) (*sttv1.StreamStart, *session.Registry, *session.Ledger, bool, func() error, error) {
	if h.deps.Chain == nil || h.deps.Selector == nil {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("stt streaming pipeline not configured"))
	}
	first, err := stream.Receive()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, nil, false, nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("client closed before StreamStart"))
		}
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeInternal, err)
	}
	startPayload, ok := first.GetPayload().(*sttv1.TranscribeStreamRequest_Start)
	if !ok {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("first message must be StreamStart"))
	}
	startCfg := startPayload.Start
	if startCfg.ProtocolVersion != 2 || startCfg.SessionId == "" || startCfg.ResumeToken == "" {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("TranscribeStream requires protocol_version=2, session_id, and resume_token"))
	}
	if err := validateStreamStartEngine(startCfg, h.deps.Registry); err != nil {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	registry := h.deps.Sessions
	if registry == nil {
		registry = session.NewRegistry(0)
	}
	ledger, resumed, unpin, err := registry.OpenPinnedStreamContext(ctx, startCfg.SessionId, startCfg.ResumeToken, nativeStreamActor(ctx))
	if errors.Is(err, session.ErrResourceExhausted) {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeResourceExhausted, err)
	}
	if err != nil {
		return nil, nil, nil, false, nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return startCfg, registry, ledger, resumed, unpin, nil
}

// streamStartEngineID returns only the explicit per-session engine selection.
// The rest of StreamConfig remains operator-owned until the proto grows field
// presence for request-level overrides; engine identity is special because a
// transport must never silently replace the engine the caller selected.
func streamStartEngineID(start *sttv1.StreamStart) string {
	if start == nil || start.GetConfig() == nil {
		return ""
	}
	return strings.TrimSpace(start.GetConfig().GetEngineId())
}

func validateStreamStartEngine(start *sttv1.StreamStart, registry *sttengine.Registry) error {
	engineID := streamStartEngineID(start)
	if engineID == "" || registry == nil {
		return nil
	}
	if _, ok := registry.Engine(engineID); !ok {
		return fmt.Errorf("unknown engine_id %q (see ListEngines)", engineID)
	}
	return nil
}

// logPostDoneStreamError records a Segmenter/Selector error that surfaced
// after the events channel closed — i.e. after the stream already emitted a
// Done event. Per the streaming parity contract the Connect handler must NOT
// return a hard Connect error once Done was sent, so the error is logged-and-
// swallowed here rather than returned. context.Canceled is normal teardown
// and is ignored. lg is a required seam (NewConnectHandler guarantees non-nil).
func logPostDoneStreamError(lg logx.Logger, language string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	mapped := mapChainError(err)
	lg.Printf("event=stt_stream_post_done_error language=%q code=%s err=%v",
		language, connect.CodeOf(mapped), err)
}
