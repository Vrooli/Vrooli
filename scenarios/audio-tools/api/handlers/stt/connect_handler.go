// Package stt hosts the STTService Connect-RPC handler.
package stt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"audio-tools/internal/ai/chains/tiered"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/byok/envelope"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/evidence"
	"audio-tools/internal/logx"
	"audio-tools/internal/protomap"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"
	"audio-tools/internal/store"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/capacity"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	"audio-tools/internal/stt/native"
	sttpipeline "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/quality"
	"audio-tools/internal/stt/session"
	sttspeaker "audio-tools/internal/stt/speaker"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"

	"audio-tools/internal/catalog"
	"audio-tools/internal/stt/streamidle"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

type Deps struct {
	Chain *sttchain.Chain
	// EvidenceRouter selects the automatic dictation route from the checked
	// evidence store. nil preserves explicit/legacy routing (tests without a store).
	EvidenceRouter *evidence.Router
	Selector       *sttpkg.Selector
	Registry       *catalog.EngineRegistry
	// SpeakerResource is the speaker-verification resource client used for
	// enrollment + streaming verification. nil means the resource is not
	// wired (enrollment fails FailedPrecondition; isolation falls back).
	SpeakerResource *sttpipeline.SpeakerClient
	Engine          *audioformat.Engine
	Logger          logx.Logger
	Clock           schedule.Clock
	Usage           UsageRecorder
	StreamConfig    STTStreamConfigRepository
	SpeakerConfig   SpeakerConfigRepository
	Wakeword        WakewordRepository
	Speaker         SpeakerRepository
	// Capacity reports streaming transcription activity to the platform capacity
	// broker so the backing local resource (whisper/kyutai-stt) is marked active
	// (protected from idle reclaim) while a session is live. nil = no reporting.
	Capacity          sttcapacity.Reporter
	DefaultCredential DefaultCredentialResolver
	EngineResolver    *catalog.LiveResolver
	// Sessions is the server-owned replay ledger registry for Connect streams.
	Sessions           *session.Registry
	NativeTurnLifetime *native.Lifetime
	RecordingJobs      *recordingjobs.Runtime
	RecordingUploads   *recordinguploads.Service
	Diarization        diarization.Client
	// StreamIdleTimeout bounds periods with no inbound audio after the stream
	// handshake. Zero selects the conservative default.
	StreamIdleTimeout time.Duration
	// StreamIdleTimerFactory is an injectable timer seam for stream lifecycle tests.
	StreamIdleTimerFactory func(time.Duration) streamidle.Timer
}

// isNilDependency reports whether an optional dependency is absent, including a
// typed nil pointer stored in an interface. Optional repositories are commonly
// wired as (*store.T)(nil); the interface comparison alone would be non-nil and
// the first method call would panic.
func isNilDependency(dep any) bool {
	if dep == nil {
		return true
	}
	value := reflect.ValueOf(dep)
	switch value.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return value.IsNil()
	default:
		return false
	}
}

func (h *connectHandler) applyDefaultCredential(ctx context.Context, capability, provider, key string) (string, string) {
	if key != "" || h.deps.DefaultCredential == nil {
		return provider, key
	}
	defaultProvider, defaultKey, ok := h.deps.DefaultCredential(ctx, capability)
	if ok {
		return defaultProvider, defaultKey
	}
	return provider, key
}

// UsageRecorder is the handler-owned port for non-blocking usage submission.
// The usage domain supplies the concrete asynchronous implementation.
type UsageRecorder interface{ Enqueue(store.UsageRow) }

type connectHandler struct {
	deps        Deps
	nativeTurns nativeTurnRegistry
}

// NewConnectHandler builds the Connect handler. Deps.Logger and
// Deps.Clock are required seams; nil values panic.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		panic("stt.NewConnectHandler requires Deps.Logger")
	}
	if d.Clock == nil {
		panic("stt.NewConnectHandler requires Deps.Clock")
	}
	if d.NativeTurnLifetime == nil {
		d.NativeTurnLifetime = native.NewLifetime(context.Background())
	}
	if d.Sessions == nil {
		d.Sessions = session.NewRegistry(0)
	}
	// Hydrate the in-process speaker-config cell from its persisted row so the
	// mode/threshold/profile bindings survive a restart (profiles always
	// persisted; bindings used to be lost). Best-effort: a missing/corrupt row
	// leaves the documented defaults in place.
	// A nil *store assigned to the interface is a non-nil interface holding a
	// nil pointer (typed nil). Treat it as unconfigured rather than letting the
	// first method call panic during construction.
	if !isNilDependency(d.SpeakerConfig) {
		loadPersistedSpeakerCfg(context.Background(), d.SpeakerConfig, d.Logger)
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) Transcribe(ctx context.Context, req *connect.Request[sttv1.TranscribeRequest]) (*connect.Response[sttv1.TranscribeResponse], error) {
	if h.deps.Chain == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("stt chain not configured"))
	}
	if len(req.Msg.Audio) > sttpipeline.MaxAudioSize {
		return nil, connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("audio exceeds maximum size of %d bytes", sttpipeline.MaxAudioSize))
	}
	headers := req.Header()
	modelID := strings.TrimSpace(headers.Get("X-Audio-Model-ID"))
	providerTier := strings.TrimSpace(headers.Get("X-Audio-Provider-Tier"))
	hasProvider := len(headers.Values("X-Audio-Provider-Tier")) > 0 || len(headers.Values("X-Audio-Provider-ID")) > 0
	hasModel := len(headers.Values("X-Audio-Model-ID")) > 0
	if ((hasModel || hasProvider) && modelID == "") || (hasProvider && providerTier != "local") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("retained transcription requires an exact local model"))
	}
	env := envelope.FromConnectRequest(req)
	opID := req.Header().Get("X-Audio-Operation-ID")
	hostedBatch := false
	switch req.Header().Get(envelope.HeaderProcessingDestination) {
	case "":
		env.LPBSToken = ""
	case "vrooli":
		hostedBatch = true
		if modelID != "" || env.Provider != "" || env.Key != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("hosted transcription cannot be combined with a local model or BYOK provider"))
		}
		var err error
		env.LPBSToken, env.UserIdentity, err = envelope.HostedBatchIdentity(ctx, req.Header(), opID)
		if err != nil {
			return nil, err
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown transcription processing destination"))
	}
	cfg, err := h.resolveStreamPipelineConfig(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if modelID == "" && !hostedBatch {
		env.Provider, env.Key = h.applyDefaultCredential(ctx, "stt", env.Provider, env.Key)
	}
	if opID == "" {
		opID = uuid.NewString()
	}
	format, _ := audioformat.FromProto(req.Msg.GetFormat())
	inputAudio := req.Msg.Audio
	if hostedBatch {
		if req.Msg.GetDenoiseEnabled() {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("file denoising is available only on the standard transcription route"))
		}
		inputAudio, err = h.normalizeHostedAudio(ctx, format, inputAudio)
		if err != nil {
			return nil, err
		}
		format = audioformat.CodecPCMS16LE
	}
	if req.Msg.GetDenoiseEnabled() {
		engine := h.deps.Engine
		if engine == nil {
			engine = audioformat.New()
		}
		pcm, normalizeErr := engine.NormalizeBounded(ctx, format, inputAudio, sttpipeline.MaxAudioSize)
		if normalizeErr != nil {
			return nil, mapChainError(normalizeErr)
		}
		inputAudio, err = ingress.DenoisePCM(ctx, engine, pcm)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("file denoising unavailable: %w", err))
		}
		format = audioformat.CodecPCMS16LE
	}
	chainReq := sttchain.Request{
		Audio:                   inputAudio,
		Format:                  format.String(),
		Language:                req.Msg.Language,
		SkipSpeakerVerification: skipSpeakerVerification(req.Msg),
		InitialPrompt:           req.Msg.InitialPrompt,
		Model:                   modelID,
		VADFilter:               cfg.VADFilterEnabled,
		BYOKProvider:            env.Provider,
		BYOKKey:                 env.Key,
		LPBSToken:               env.LPBSToken,
		UserIdentity:            env.UserIdentity,
		HostedBatch:             hostedBatch,
		OperationID:             opID,
	}
	var speakerBatch *batchSpeakerOutcome
	if !chainReq.SkipSpeakerVerification {
		var policyErr error
		chainReq.Audio, speakerBatch, policyErr = h.applyBatchSpeakerPolicy(ctx, chainReq.Audio, format)
		if policyErr != nil {
			if errors.Is(policyErr, audioformat.ErrPCMOutputLimit) {
				return nil, mapChainError(policyErr)
			}
			return nil, connect.NewError(connect.CodeFailedPrecondition, policyErr)
		}
		if speakerBatch != nil {
			chainReq.Format = audioformat.CodecPCMS16LE.String()
		}
		if speakerBatch != nil && !speakerBatch.Allowed {
			response := connect.NewResponse(&sttv1.TranscribeResponse{Filtered: true, FilterReason: speakerBatch.Reason})
			h.addBatchSpeakerPolicy(response.Msg, speakerBatch)
			return response, nil
		}
	}
	evidenceDecision := evidenceRouteDecision{}
	automaticEvidenceRoute := !hostedBatch && modelID == "" && env.Provider == "" && env.Key == ""
	if automaticEvidenceRoute && h.deps.EvidenceRouter != nil {
		evidenceDecision, err = h.resolveEvidenceRoute(ctx, &chainReq)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
	}
	start := h.deps.Clock.Now()
	resp := connect.NewResponse(&sttv1.TranscribeResponse{})
	fallbackReason := ""
	ctx = tiered.WithOnFallback(ctx, func(ev tiered.FallbackEvent) {
		fallbackReason = fmt.Sprintf("%s_to_%s:%s", ev.From.String(), ev.To.String(), ev.Reason)
		resp.Header().Set("x-audio-tools-fallback",
			fmt.Sprintf("from=%s;to=%s;reason=%s", ev.From.String(), ev.To.String(), ev.Reason))
	})
	res, err := h.executeEvidenceRoute(ctx, &chainReq, &evidenceDecision)
	row := store.UsageRow{
		OperationID:  opID,
		EmittedAt:    h.deps.Clock.Now().UTC(),
		Capability:   "stt",
		Operation:    "transcribe",
		LatencyMs:    float64(h.deps.Clock.Now().Sub(start).Milliseconds()),
		UserIdentity: chainReq.UserIdentity,
	}
	if err != nil {
		if hostedBatch {
			err = envelope.MapHostedBatchError(err, sttchain.ErrInsufficientCredits)
		}
		row.Error = err.Error()
		if h.deps.Usage != nil {
			h.deps.Usage.Enqueue(row)
		}
		if hostedBatch {
			return nil, err
		}
		return nil, mapChainError(err)
	}
	row.ProviderTier = string(res.Tier)
	row.ProviderID = res.ProviderID
	row.ModelID = res.ModelID
	row.AudioDurationSeconds = res.DurationSeconds
	row.FallbackReason = fallbackReason
	if h.deps.Usage != nil {
		h.deps.Usage.Enqueue(row)
	}
	if res.CompositionSHA256 != "" {
		resp.Header().Set("X-Audio-Composition-SHA256", res.CompositionSHA256)
	}
	resp.Msg = h.responseFromResult(ctx, res, chainReq.Audio, cfg, speakerBatch == nil)
	if req.Msg.GetDenoiseEnabled() {
		if resp.Msg.PolicyDetails == nil {
			resp.Msg.PolicyDetails = map[string]string{}
		}
		resp.Msg.PolicyDetails["ingress_denoise"] = "true"
	}
	if speakerBatch != nil {
		h.addBatchSpeakerPolicy(resp.Msg, speakerBatch)
	}
	h.applyEvidencePostProcessor(resp.Msg, evidenceDecision)
	h.addEvidenceRoutePolicy(resp.Msg, evidenceDecision)
	if routeHeader := EvidenceRouteHeader(evidenceDecision); routeHeader != "" {
		resp.Header().Set("x-audio-tools-evidence-route", routeHeader)
	}
	if req.Msg.GetDiarizeSpeakers() {
		if res.Tier != sttchain.TierLocal {
			markDiarizationUnavailable(resp.Msg)
		} else {
			diarizeAudio := req.Msg.GetAudio()
			diarizeFormat, _ := audioformat.FromProto(req.Msg.GetFormat())
			if req.Msg.GetDenoiseEnabled() {
				diarizeAudio = inputAudio
				if diarizeFormat = audioformat.CodecFromString(chainReq.Format); diarizeFormat == audioformat.CodecUnknown {
					diarizeFormat = format
				}
			}
			turns, diarizeErr := h.diarizeRecording(ctx, diarizeFormat, bytes.NewReader(diarizeAudio), bytes.NewReader(diarizeAudio), int64(len(diarizeAudio)))
			if diarizeErr != nil {
				markDiarizationUnavailable(resp.Msg)
			} else {
				attachDiarization(resp.Msg, turns)
			}
		}
	}
	return resp, nil
}

// batchSpeakerOutcome is the batch equivalent of the per-segment streaming
// speaker gate. Keeping this result explicit prevents batch transcription from
// silently bypassing an enabled policy and gives clients an honest applied vs
// degraded state.
type batchSpeakerOutcome struct {
	egress.SpeakerVerdict
	ExtractionEnabled bool
	Extracted         bool
}

const speakerExtractionDispositionKey = "speaker_extraction_disposition"

func (h *connectHandler) applyBatchSpeakerPolicy(ctx context.Context, audio []byte, format audioformat.Codec) ([]byte, *batchSpeakerOutcome, error) {
	cfg := currentSpeakerPolicyConfig()
	if !cfg.Enabled || cfg.Mode == "off" {
		return audio, nil, nil
	}
	engine := h.deps.Engine
	if engine == nil {
		engine = audioformat.New()
	}
	pcm, err := engine.NormalizeBounded(ctx, format, audio, sttpipeline.MaxAudioSize)
	if err != nil {
		return nil, nil, fmt.Errorf("normalize audio for speaker policy: %w", err)
	}
	selected, verdict := sttspeaker.EvaluateBatch(ctx, cfg, h.deps.SpeakerResource, pcm)
	out := &batchSpeakerOutcome{SpeakerVerdict: verdict, ExtractionEnabled: cfg.ExtractionEnabled, Extracted: !bytes.Equal(selected, pcm)}
	// Once the batch has been normalized, keep the canonical PCM fast path for
	// recognition. This is also the format the extraction and verification
	// adapters measure, avoiding a second decode or a container mismatch.
	return selected, out, nil
}

func (h *connectHandler) addBatchSpeakerPolicy(resp *sttv1.TranscribeResponse, outcome *batchSpeakerOutcome) {
	if resp == nil || outcome == nil {
		return
	}
	if resp.PolicyDetails == nil {
		resp.PolicyDetails = map[string]string{}
	}
	resp.PolicyDetails["speaker_policy"] = outcome.Policy()
	if cause := outcome.PolicyCause().Code(); cause != "" {
		resp.PolicyDetails["speaker_policy_cause"] = cause
	}
	resp.PolicyDetails["speaker_verification_applied"] = fmt.Sprintf("%t", outcome.Applied)
	resp.PolicyDetails["speaker_extraction_applied"] = fmt.Sprintf("%t", outcome.Extracted)
	if outcome.ExtractionEnabled {
		disposition := "original"
		switch {
		case !outcome.Allowed:
			disposition = "rejected"
		case outcome.Extracted:
			disposition = "separated"
		}
		resp.PolicyDetails[speakerExtractionDispositionKey] = disposition
	}
	resp.PolicyDetails["speaker_fallback_used"] = fmt.Sprintf("%t", outcome.FallbackUsed)
	resp.PolicyDetails["speaker_score"] = fmt.Sprintf("%g", outcome.Score)
	resp.PolicyDetails["speaker_threshold"] = fmt.Sprintf("%g", outcome.Threshold)
	if outcome.Reason != "" {
		resp.PolicyDetails["speaker_policy_reason"] = outcome.Reason
	}
}

func (h *connectHandler) responseFromResult(ctx context.Context, res *sttchain.Result, audio []byte, cfg sttpkg.StreamConfig, sourceCoordinatesKnown bool) *sttv1.TranscribeResponse {
	decision := quality.New(cfg, h.deps.Registry, nil).ApplyResult(ctx, res, audio)
	resp := &sttv1.TranscribeResponse{
		Text:             decision.Text,
		DetectedLanguage: res.DetectedLanguage,
		DurationSeconds:  res.DurationSeconds,
		ProviderTier:     protomap.ProviderTierToProto(string(res.Tier)),
		ProviderId:       capabilities.CanonicalProviderID(res.ProviderID),
		ModelId:          res.ModelID,
		LatencyMs:        float64(res.Latency) / float64(time.Millisecond),
		Filtered:         decision.Filtered,
		FilterReason:     decision.FilterReason,
	}
	if !decision.Filtered && sourceCoordinatesKnown {
		words := res.Words
		if res.WordTimingsPartial {
			words = res.PartialWords
		}
		for _, word := range words {
			item := &sttv1.WordTimestamp{Word: word.Word, StartSeconds: word.Start, EndSeconds: word.End}
			if res.Tier == sttchain.TierLocal && res.Confidence != nil {
				probability := word.Prob
				item.Probability = &probability
			}
			resp.WordTimestamps = append(resp.WordTimestamps, item)
		}
	}
	if len(decision.Stages) > 0 || decision.Filtered || (cfg.EngineID != "" && cfg.EngineID != res.ProviderID) {
		resp.PolicyDetails = map[string]string{
			"stages":                   strings.Join(decision.Stages, ","),
			"hallucination_filter":     fmt.Sprintf("%t", cfg.HallucinationFilterEnabled),
			"vad_filter":               fmt.Sprintf("%t", cfg.VADFilterEnabled),
			"no_speech_threshold":      fmt.Sprintf("%g", cfg.NoSpeechThreshold),
			"logprob_threshold":        fmt.Sprintf("%g", cfg.LogProbThreshold),
			"raw_transcript_length":    fmt.Sprintf("%d", len(res.Text)),
			"final_transcript_length":  fmt.Sprintf("%d", len(decision.Text)),
			"post_recognition_policy":  "stt_egress",
			"provider_confidence_used": fmt.Sprintf("%t", res.Confidence != nil),
		}
		if decision.SuppressionRule != "" {
			resp.PolicyDetails["suppression_rule"] = decision.SuppressionRule
		}
		if cfg.EngineID != "" && cfg.EngineID != res.ProviderID {
			resp.PolicyDetails["selected_engine"] = cfg.EngineID
			resp.PolicyDetails["served_by_engine"] = res.ProviderID
			resp.PolicyDetails["engine_substitution"] = "true"
		}
	}
	if res.WordTimingsPartial {
		if resp.PolicyDetails == nil {
			resp.PolicyDetails = make(map[string]string, 1)
		}
		resp.PolicyDetails["word_timing"] = "partial"
	}
	if identity := res.ManagedWhisper; identity != nil {
		if resp.PolicyDetails == nil {
			resp.PolicyDetails = make(map[string]string, 3)
		}
		resp.PolicyDetails[managedWhisperGenerationKey] = identity.Generation
		resp.PolicyDetails[managedWhisperModelDigestKey] = identity.SelectedModelSHA256
		resp.PolicyDetails[managedWhisperRuntimeDigestKey] = identity.RuntimeSHA256
		if identity.Sequence > 0 {
			resp.PolicyDetails["managed_whisper_sequence"] = fmt.Sprint(identity.Sequence)
		}
		if res.Tier == sttchain.TierLocal {
			class, mode := h.deps.EngineResolver.WhisperPlacement(res.ProviderID, *identity)
			resp.PolicyDetails["evidence_platform"] = evidenceHostPlatform()
			resp.PolicyDetails["evidence_condition"] = class
			if mode != "" {
				resp.PolicyDetails["managed_whisper_mode"] = mode
			}
		}
	}
	return resp
}

// GetSupportedFormats reports the STT ingress capability matrix from the
// audioformat substrate, including the format limits of local Whisper.
func (h *connectHandler) GetSupportedFormats(_ context.Context, _ *connect.Request[sttv1.GetSupportedFormatsRequest]) (*connect.Response[sttv1.GetSupportedFormatsResponse], error) {
	eng := h.deps.Engine
	if eng == nil {
		eng = audioformat.New()
	}
	codecs := audioformat.AllInputCodecs()
	formats := make([]commonv1.AudioFormat, 0, len(codecs))
	localBatch := make([]commonv1.AudioFormat, 0, len(codecs))
	ffmpegAvailable := eng.HasFfmpeg()
	for _, c := range codecs {
		format := audioformat.ToProto(c)
		formats = append(formats, format)
		if ffmpegAvailable || !c.RequiresNativeWhisperDecode() {
			localBatch = append(localBatch, format)
		}
	}
	return connect.NewResponse(&sttv1.GetSupportedFormatsResponse{
		AcceptedFormats:          formats,
		FfmpegAvailable:          ffmpegAvailable,
		CanonicalSampleRateHz:    audioformat.CanonicalSampleRate,
		CanonicalChannels:        audioformat.CanonicalChannels,
		LocalWhisperBatchFormats: localBatch,
	}), nil
}

func mapChainError(err error) error {
	// Preserve cancellation without forwarding provider transport details.
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	// Backend-down (whisper/kyutai-stt unreachable) maps to an honest,
	// user-actionable code (plan L2): a transient/starting backend is Unavailable
	// ("retry shortly"); one needing operator action is FailedPrecondition. The
	// typed *STTBackendError carries a user-safe message (no raw dial string).
	var backendErr *sttpipeline.STTBackendError
	if errors.As(err, &backendErr) {
		if backendErr.Transient {
			return connect.NewError(connect.CodeUnavailable, err)
		}
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	// errors.Is, not ==, so a provider that wraps a sentinel keeps its
	// actionable code instead of flattening to Internal.
	var mismatch *sttchain.StreamCompositionError
	switch {
	case errors.As(err, &mismatch):
		return connect.NewError(connect.CodeFailedPrecondition, mismatch)
	case errors.Is(err, sttchain.ErrInsufficientCredits):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, audioformat.ErrPCMOutputLimit):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, audioformat.ErrFfmpegRequired):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, sttchain.ErrUnknownBYOKProvider), errors.Is(err, sttchain.ErrMissingBYOKProvider):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, sttchain.ErrUnaryModelUnconfigured):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, sttchain.ErrUnaryModelUnavailable), errors.Is(err, sttchain.ErrLocalModelDisabled):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, activityedge.ErrWhisperInferenceIdentity), errors.Is(err, activityedge.ErrWhisperRetryLater):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, sttchain.ErrAllProvidersFailed):
		return connect.NewError(connect.CodeUnavailable, err)
	case errors.Is(err, sttpkg.ErrIncompatibleStrategyProvider), errors.Is(err, sttpkg.ErrStreamingDisabled):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, sttpkg.ErrNoEligibleProvider), errors.Is(err, catalog.ErrNoServiceableEngine):
		return connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}
