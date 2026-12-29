package pipeline

import (
	"context"
	"errors"
	"sync"
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/backend"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// WhisperTranscriber owns the local Whisper batch transcription and recovery path.
// Stream, wake-word, and speaker configuration are owned by their repositories.
type WhisperTranscriber struct {
	capabilities *capabilities.Registry
	readiness    whisperReadiness

	whisperURL string
	httpClient HTTPDoer
	engine     *audioformat.Engine

	ordinaryRecordingHTTPClient HTTPDoer
	transport                   whisperTransport
	// ensurer brings the backing STT backend resource (backendResource) up on
	// demand when a transcribe hits a down backend (plan L1). nil disables
	// on-demand recovery (the existing behavior; tests leave it nil). autoEnsure
	// gates it at runtime (STT_AUTO_ENSURE).
	ensurer         sttbackend.Ensurer
	backendResource string
	autoEnsure      bool
	// whisperSem bounds concurrent Whisper /asr calls to the resource's
	// documented ceiling (5). Over-limit callers BLOCK on acquire (queue
	// with backpressure) — they never error. The cap is the real
	// multi-session ceiling, upstream of the audio-format layer; the format
	// substrate must not mask it. nil disables the bound.
	whisperSem chan struct{}

	// depMu guards the mutable runtime dependencies below. They are wired at
	// boot today, but SetWhisperConcurrency/SetEngine/SetHTTPClient are also
	// operator/test seams; a concurrent setter must not race a live request.
	depMu sync.RWMutex

	Logger logx.Logger
}

// runtimeDeps is a consistent snapshot of the mutable dependencies a request
// reads. Holding depMu across network I/O would serialize every stream, so
// callers snapshot once and use the values locally.
type runtimeDeps struct {
	whisperURL string
	httpClient HTTPDoer
	engine     *audioformat.Engine

	ensurer         sttbackend.Ensurer
	backendResource string
	autoEnsure      bool
	whisperSem      chan struct{}

	ordinaryRecordingHTTPClient HTTPDoer
	transport                   whisperTransport
}

func (s *WhisperTranscriber) snapshotDeps() runtimeDeps {
	s.depMu.RLock()
	defer s.depMu.RUnlock()
	return runtimeDeps{
		whisperURL:      s.whisperURL,
		httpClient:      s.httpClient,
		engine:          s.engine,
		ensurer:         s.ensurer,
		backendResource: s.backendResource,
		autoEnsure:      s.autoEnsure,
		whisperSem:      s.whisperSem,

		ordinaryRecordingHTTPClient: s.ordinaryRecordingHTTPClient,
		transport:                   s.transport,
	}
}

// UseMultipartPrompts opts an explicit ASR endpoint into the activity edge
// body format without changing its address or claiming a managed identity.
func (s *WhisperTranscriber) UseMultipartPrompts() {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.transport.multipartPrompts = true
}

func (s *WhisperTranscriber) SetManagedInferenceClient(client *activityedge.WhisperInferenceClient) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.transport.managed = client
}

// LiveWhisperIdentity is the managed launch observed at admission.
// Inference independently verifies each returned identity.
func (s *WhisperTranscriber) LiveWhisperIdentity() *activityedge.WhisperInferenceIdentity {
	if s == nil {
		return nil
	}
	owner, ok := s.snapshotDeps().transport.managed.LiveOwner()
	if !ok {
		return nil
	}
	identity := owner.Identity()
	return &identity
}

// log returns the injected Logger or falls back to logx.Std with the
// default *log.Logger. Tests inject mocks.FakeLogger via SetLogger.
func (s *WhisperTranscriber) log() logx.Logger {
	if s.Logger == nil {
		return logx.Std{}
	}
	return s.Logger
}

// SetLogger overrides the service's logger. Tests use this to swap
// in mocks.FakeLogger after construction without changing the
// NewService signature.
func (s *WhisperTranscriber) SetLogger(l logx.Logger) {
	s.Logger = l
}

// NewWhisperTranscriber constructs a WhisperTranscriber. engine may be nil — it then
// builds a default audioformat.Engine (production ffmpeg backends).
func NewWhisperTranscriber(
	caps *capabilities.Registry,
	whisperURL string,
	httpClient HTTPDoer,
	engine *audioformat.Engine,
) *WhisperTranscriber {
	if engine == nil {
		engine = audioformat.New()
	}
	return &WhisperTranscriber{
		whisperSem:   make(chan struct{}, DefaultWhisperConcurrency),
		capabilities: caps,
		whisperURL:   whisperURL,
		httpClient:   httpClient,
		engine:       engine,
	}
}

// SetWhisperURL is provided for tests that point the Service at an httptest server.
func (s *WhisperTranscriber) SetWhisperURL(u string) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.whisperURL = u
}

// SetHTTPClient is provided for tests that need to substitute outbound
// transcription transport.
func (s *WhisperTranscriber) SetHTTPClient(c HTTPDoer) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.httpClient = c
}

// SetOrdinaryRecordingHTTPClient wires the client governed by the durable
// worker's attempt deadline. Interactive and checkpoint requests keep the
// shared inference client.
func (s *WhisperTranscriber) SetOrdinaryRecordingHTTPClient(c HTTPDoer) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.ordinaryRecordingHTTPClient = c
}

// SetBackendEnsurer wires the on-demand recovery seam (plan L1): when a
// transcribe hits a down backend, the Service asks the ensurer to start
// `resource` once, then retries the request. Production wires
// sttbackend.NewCLIEnsurer() with "whisper"; tests inject a fake. A nil ensurer
// (the default) preserves the legacy behavior — a down backend returns the typed
// error without an auto-start.
func (s *WhisperTranscriber) SetBackendEnsurer(e sttbackend.Ensurer, resource string) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.ensurer = e
	s.backendResource = resource
}

// SetAutoEnsure toggles on-demand recovery at runtime (STT_AUTO_ENSURE). When
// false, a down backend returns the typed operator-action error immediately
// without attempting a `resource start`.
func (s *WhisperTranscriber) SetAutoEnsure(on bool) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.autoEnsure = on
}

// SetEngine overrides the audio-format engine. Tests use this to inject
// an Engine wired to a fake ffmpeg Runner / process.
func (s *WhisperTranscriber) SetEngine(e *audioformat.Engine) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	s.engine = e
}

// SetWhisperConcurrency resizes the Whisper concurrency bound. n<=0
// disables the bound. Intended for operator config and tests; existing
// in-flight calls keep their slot until they finish.
func (s *WhisperTranscriber) SetWhisperConcurrency(n int) {
	s.depMu.Lock()
	defer s.depMu.Unlock()
	if n <= 0 {
		s.whisperSem = nil
		return
	}
	s.whisperSem = make(chan struct{}, n)
}

func (s *WhisperTranscriber) transcribe(ctx context.Context, audio []byte, format, language, initialPrompt string, vadFilter bool) (TranscriptionResult, error) {
	d := s.snapshotDeps()

	// Bound concurrent Whisper calls to the resource cap; block (queue),
	// never error, when full. ctx-aware so a cancelled session releases its
	// place in line instead of deadlocking.
	if d.whisperSem != nil {
		select {
		case d.whisperSem <- struct{}{}:
			defer func() { <-d.whisperSem }()
		case <-ctx.Done():
			return TranscriptionResult{}, ctx.Err()
		}
	}

	doer := d.httpClient
	if isOrdinaryRecording(ctx) && d.ordinaryRecordingHTTPClient != nil {
		doer = d.ordinaryRecordingHTTPClient
	}
	call := func() (TranscriptionResult, error) {
		if err := ctx.Err(); err != nil {
			return TranscriptionResult{}, err
		}
		return transcribeBytes(ctx, d.whisperURL, doer, d.transport, d.engine, audio, format, language, initialPrompt, vadFilter)
	}
	res, err := call()
	if ctx.Err() != nil {
		return TranscriptionResult{}, ctx.Err()
	}
	if err == nil {
		return res, nil
	}
	var failure *whisperRequestError
	requestFailed := errors.As(err, &failure)
	if requestFailed && d.transport.managed != nil {
		// A new managed launch needs its own admission. Even a successful
		// resource start cannot bind it to the turn already in progress.
		s.readiness.invalidate()
	}
	if isBackendTimeout(err) {
		resource := d.backendResource
		if resource == "" {
			resource = "whisper"
		}
		s.log().Printf("event=stt_backend_degraded resource=%q error_type=%T", resource, err)
		return TranscriptionResult{}, newBackendDegraded(resource)
	}
	if !requestFailed || !failure.retryDial || d.transport.managed != nil {
		return res, err
	}

	// Only an undispatched request to a fixed endpoint can be retried.
	// The ensurer owns single-flight, cooldown and resource authorization.
	resource := d.backendResource
	if d.ensurer == nil || !d.autoEnsure || resource == "" {
		s.log().Printf("event=stt_backend_down resource=%q auto_ensure=%t recovered=false error_type=%T", resource, d.autoEnsure, err)
		return TranscriptionResult{}, newBackendNeedsOperator(resource)
	}

	s.log().Printf("event=stt_backend_down resource=%q action=ensure error_type=%T", resource, err)
	ensureErr := d.ensurer.EnsureRunning(ctx, resource)
	if err := ctx.Err(); err != nil {
		return TranscriptionResult{}, err
	}
	if ensureErr != nil {
		s.log().Printf("event=stt_backend_ensure_failed resource=%q error_type=%T", resource, ensureErr)
		return TranscriptionResult{}, newBackendNeedsOperator(resource)
	}

	res, err = call()
	if ctx.Err() != nil {
		return TranscriptionResult{}, ctx.Err()
	}
	if err == nil {
		s.log().Printf("event=stt_backend_recovered resource=%q", resource)
		return res, nil
	}
	if errors.As(err, &failure) && failure.retryDial && !isBackendTimeout(err) {
		// Ensured, but the backend is not serving yet — report transient so the UI
		// shows a "starting…" state and the user retries shortly.
		s.log().Printf("event=stt_backend_starting resource=%q error_type=%T", resource, err)
		return TranscriptionResult{}, newBackendStarting(resource)
	}
	if isBackendTimeout(err) {
		s.log().Printf("event=stt_backend_degraded_after_ensure resource=%q error_type=%T", resource, err)
		return TranscriptionResult{}, newBackendDegraded(resource)
	}
	return res, err
}

type whisperAvailability uint8

const (
	whisperUnavailable whisperAvailability = iota
	whisperReady
	whisperRetryLater
)

type whisperProbe struct {
	owner       activityedge.WhisperInferenceOwner
	done        chan struct{}
	result      whisperAvailability
	invalidated bool
}

// Only successful ASR checks on the same live, managed worker are reusable.
// A control-plane force refresh always runs the full inference probe.
type whisperReadiness struct {
	sync.Mutex
	owner   activityedge.WhisperInferenceOwner
	expires time.Time
	pending *whisperProbe
}

// A transport failure supersedes both cached and in-flight readiness checks.
// Keep the pending probe in place until it exits to preserve single-flight.
func (r *whisperReadiness) invalidate() {
	r.Lock()
	defer r.Unlock()
	r.expires = time.Time{}
	if r.pending != nil {
		r.pending.invalidated = true
	}
}

func (s *WhisperTranscriber) WhisperAvailable(ctx context.Context) bool {
	return s.whisperAvailability(ctx) == whisperReady
}

func (s *WhisperTranscriber) whisperAvailability(ctx context.Context) whisperAvailability {
	if s.capabilities == nil || ctx.Err() != nil {
		return whisperUnavailable
	}
	client := s.snapshotDeps().transport.managed
	owner, managed := client.LiveOwner()
	if !managed {
		return s.probeWhisper(ctx)
	}
	return s.readiness.check(ctx, owner, client.LiveOwner, s.probeWhisper)
}

// The shared probe has a bounded lifetime independent of any one caller's
// admission budget. A cold timeout can therefore warm the next attempt.
func (r *whisperReadiness) check(ctx context.Context, owner activityedge.WhisperInferenceOwner, live func() (activityedge.WhisperInferenceOwner, bool), probe func(context.Context) whisperAvailability) whisperAvailability {
	r.Lock()
	if owner == r.owner && time.Now().Before(r.expires) {
		r.Unlock()
		if ctx.Err() != nil {
			return whisperUnavailable
		}
		return whisperReady
	}
	if r.pending == nil {
		flight := &whisperProbe{owner: owner, done: make(chan struct{})}
		r.pending = flight
		go func() {
			probeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			result := probe(probeCtx)
			current, ok := live()
			r.Lock()
			defer r.Unlock()
			r.owner = activityedge.WhisperInferenceOwner{}
			if !flight.invalidated && ok && current == owner && probeCtx.Err() == nil {
				flight.result = result
				if result == whisperReady {
					r.owner = owner
					r.expires = time.Now().Add(2 * time.Minute)
				}
			}
			close(flight.done)
			r.pending = nil
		}()
	}
	flight := r.pending
	r.Unlock()
	select {
	case <-ctx.Done():
		return whisperUnavailable
	case <-flight.done:
		current, ok := live()
		if !ok || flight.owner != owner || current != owner || ctx.Err() != nil {
			return whisperUnavailable
		}
		return flight.result
	}
}

func (s *WhisperTranscriber) probeWhisper(ctx context.Context) whisperAvailability {
	state, ok := s.capabilities.ResolveOne(ctx, "whisper-stt")
	if ok && state.Status == capabilities.StatusAvailable {
		return whisperReady
	}
	if ok && state.ReasonCode == capabilities.WhisperRetryLater {
		return whisperRetryLater
	}
	return whisperUnavailable
}

// EnsureWhisperAvailable retries only silent readiness checks after an explicit
// Retry-After. A busy worker needs no start. Ordinary down-backend recovery
// still belongs to the resource ensurer.
func (s *WhisperTranscriber) EnsureWhisperAvailable(ctx context.Context) bool {
	result := s.whisperAvailability(ctx)
	if result == whisperRetryLater {
		s.log().Printf("event=stt_backend_retry_later resource=whisper action=wait_for_admission")
		for range 3 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(activityedge.ResidentRetryAfter):
			}
			if result = s.whisperAvailability(ctx); result != whisperRetryLater {
				break
			}
		}
	}
	if result != whisperUnavailable {
		return result == whisperReady
	}
	d := s.snapshotDeps()
	resource := d.backendResource
	if ctx.Err() != nil || s.capabilities == nil || d.ensurer == nil || !d.autoEnsure || resource == "" {
		return false
	}
	s.log().Printf("event=stt_backend_unavailable resource=%q action=ensure_probe", resource)
	if err := d.ensurer.EnsureRunning(ctx, resource); err != nil {
		s.log().Printf("event=stt_backend_ensure_probe_failed resource=%q error_type=%T", resource, err)
		return false
	}
	recovered := s.WhisperAvailable(ctx)
	s.log().Printf("event=stt_backend_ensure_probe_result resource=%q recovered=%t", resource, recovered)
	return recovered
}

// Transcribe sends audio to Whisper. format is the audioformat codec
// vocabulary describing the bytes ("webm", "pcm_s16le", "wav", ...);
// empty means "sniff". The audioformat substrate wraps canonical PCM in a
// WAV header and passes real containers straight to Whisper's own decoder.
// vadFilter enables faster-whisper's silence filter on the request. The
// returned TranscriptionResult carries the text plus the per-segment
// confidence signals the egress gate's signal-domain stage consumes.
func (s *WhisperTranscriber) Transcribe(ctx context.Context, audio []byte, format, language, initialPrompt string, vadFilter bool) (TranscriptionResult, error) {
	return s.transcribe(ctx, audio, format, language, initialPrompt, vadFilter)
}
