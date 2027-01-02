// Package speaker adapts the speaker-verification resource to the STT ingress
// and egress seams. It is intentionally separate from pipeline so neither
// package needs to depend on the other's downstream stream graph.
package speaker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
)

type verification struct {
	cfg                   sttpipeline.SpeakerConfig
	client                *sttpipeline.SpeakerClient
	state                 *sttpipeline.SessionSpeakerState
	logger                logx.Logger
	extractionUnavailable bool
}

// NewStreamStages binds the optional extraction probe to the verification
// decision. A profile may be available while separation is offline.
func NewStreamStages(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, logger logx.Logger) (egress.SpeakerIsolation, ingress.TargetExtractor) {
	if !cfg.Enabled || cfg.Mode == "off" {
		return nil, nil
	}
	return verifiedStages(cfg, client, logger, streamExtraction(ctx, cfg, client, logger))
}

// NewSegmentStages requires a ready speaker separator at admission. Short
// window timeouts do not predict whether a complete span fits its budget.
func NewSegmentStages(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, logger logx.Logger) (egress.SpeakerIsolation, ingress.TargetExtractor) {
	if cfg.Mode != "filter" || !cfg.ExtractionEnabled {
		return nil, nil
	}
	s := prepareSpeaker(ctx, cfg, client, false)
	if s == nil {
		return nil, nil
	}
	if _, err := s.modelInfo(ctx); err != nil {
		return nil, nil
	}
	// A saved ID may outlive the enrollment or point to a different
	// worker. Never confirm a trial against a partial set of profiles.
	profiles, err := client.ListProfiles(ctx)
	if err != nil {
		return nil, nil
	}
	for _, id := range cfg.ProfileIDs {
		if id == "" || !slices.ContainsFunc(profiles.Profiles, func(p sttpipeline.SpeakerProfile) bool {
			return p.ID == id && p.ClipCount > 0
		}) {
			return nil, nil
		}
	}
	s.logger, s.segment = logger, true
	return verifiedStages(cfg, client, logger, s)
}

func verifiedStages(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, logger logx.Logger, extractor ingress.TargetExtractor) (egress.SpeakerIsolation, ingress.TargetExtractor) {
	return &verification{
		cfg: cfg, client: client, state: sttpipeline.NewSessionSpeakerState(cfg), logger: logger,
		extractionUnavailable: cfg.ExtractionEnabled && extractor == nil,
	}, extractor
}

// Bound the whole profile set per final span. A cold verifier can otherwise
// outlive the browser's retained-audio deadline (10s). Unavailable remains a
// rejection or an unverified draft according to the existing speaker policy.
const streamVerificationBudget = 3 * time.Second

func (s *verification) Evaluate(ctx context.Context, audio []byte) egress.SpeakerVerdict {
	verify, cancel := context.WithTimeout(ctx, streamVerificationBudget)
	defer cancel()
	decision := sttpipeline.EvaluateSpeaker(verify, s.cfg, s.client, audio)
	session := s.state.Observe(decision)
	// A session can add a rejection after warm-up. Its previous matches
	// must never override a failed identity check on the current span.
	verdict := segmentVerdict(s.cfg, decision)
	if verdict.Allowed && !session.Allowed {
		verdict.Allowed, verdict.Score, verdict.Reason = false, session.Score, session.Reason
	}
	verdict.FallbackUsed = verdict.Allowed && (verdict.FallbackUsed || s.extractionUnavailable)
	if s.logger != nil {
		// Keep remote error strings, profile IDs and transcript content out of this diagnostic.
		s.logger.Printf("speaker-verify: allowed=%t applied=%t sufficient=%t voiced=%gs raw=%.3f smoothed=%.3f thr=%g mode=%s "+
			"phase=%s matched=%t accrued=%.3fs minimum=%gs extraction_unavailable=%t",
			verdict.Allowed, decision.Applied, decision.Sufficient, decision.VoicedSeconds, decision.Score, session.Score,
			s.cfg.Threshold, s.cfg.Mode, session.Phase, verdict.Matched, session.AccruedSeconds, session.MinDecisionSeconds, s.extractionUnavailable)
	}
	return verdict
}

func (s *verification) AllowMissingAudio() bool {
	return s.cfg.Mode == "advisory" || s.cfg.FallbackWithoutVerification
}

// EvaluateBatch selects and verifies one complete upload. A successful
// extraction has already verified the exact selected PCM at this threshold.
// Keep that proof local to this call. Streaming still verifies each final span.
func EvaluateBatch(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, audio []byte) ([]byte, egress.SpeakerVerdict) {
	var extractionErr error
	if extractor := prepareSpeaker(ctx, cfg, client, false); extractor != nil {
		selected, err := extractor.selectVerified(ctx, audio)
		if err == nil {
			return selected.pcm, egress.SpeakerVerdict{Allowed: true, Applied: true, Matched: true, Score: selected.proof.Score, Threshold: selected.proof.Threshold}
		}
		extractionErr = err
	}
	decision := sttpipeline.EvaluateSpeaker(ctx, cfg, client, audio)
	verdict := segmentVerdict(cfg, decision)
	if extractionErr != nil && verdict.Allowed {
		verdict.FallbackUsed = true
		verdict.Reason = "speaker extraction degraded: " + extractionReason(extractionErr)
	}
	return audio, verdict
}

// Uploads and streaming spans use the same release policy. Fallback
// applies only when there is no usable result from the verifier.
func segmentVerdict(cfg sttpipeline.SpeakerConfig, decision sttpipeline.SpeakerDecision) egress.SpeakerVerdict {
	verdict := egress.SpeakerVerdict{
		Allowed: decision.Allowed, Applied: decision.Applied, Matched: decision.Sufficient && decision.Matched,
		Score: decision.Score, Threshold: cfg.Threshold,
	}
	if !decision.Sufficient {
		verdict.InsufficientSpeech = true
		verdict.Allowed = cfg.Mode == "advisory" || cfg.FallbackWithoutVerification
		verdict.Reason = "insufficient voiced audio for speaker verification"
	} else if !decision.Allowed {
		verdict.Reason = sttpipeline.FormatSpeakerDecisionError(decision)
		if decision.Applied {
			verdict.Reason = "speaker did not match an enrolled profile"
		}
	}
	verdict.FallbackUsed = decision.Enabled && verdict.Allowed && !verdict.Applied
	return verdict
}

type extraction struct {
	logger                 logx.Logger
	segment                bool
	profileIDs             []string
	threshold              float64
	client                 *sttpipeline.SpeakerClient
	preferVerifiedOriginal bool
	info                   atomic.Pointer[sttpipeline.SpeakerResourceInfo]
}

var errNoMatchedSpeaker = errors.New("no enrolled speaker matched the extracted audio")
var errInsufficientVoice = fmt.Errorf("%w: insufficient voiced audio", errNoMatchedSpeaker)
var errBelowThreshold = fmt.Errorf("%w: below verification threshold", errNoMatchedSpeaker)
var errWindowTooShort = errors.New("speaker extraction window cannot meet the resource's minimum voiced duration")
var errVocalsOnlySeparator = errors.New("target speaker extraction is unavailable with the vocals/accompaniment separator")
var errNoSpeakerSeparator = errors.New("the speaker runtime reports no target extraction model")

// NewExtraction builds the target-speaker ingress stage for one session.
func NewExtraction(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
	return streamExtraction(ctx, cfg, client, nil)
}

func streamExtraction(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, logger logx.Logger) ingress.TargetExtractor {
	s := prepareSpeaker(ctx, cfg, client, true)
	if s == nil {
		return nil
	}
	// Bypass window buffering as well as model work. NewStreamStages marks
	// the missing extraction, so even a positive match still needs review.
	if info := s.info.Load(); cfg.FallbackWithoutVerification && info != nil && info.Device == "cpu" && client.StreamSeparationCoolingDown(*info) {
		if logger != nil {
			logger.Printf("event=speaker_extraction_fallback reason=cpu_cooldown")
		}
		return nil
	}
	s.logger = logger
	return s
}

// Prepare once per recording. Start an idle managed verifier before the
// first speech window. Share the probe with optional separation so the
// healthy path needs one metadata request, even for several profiles.
func prepareSpeaker(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, stream bool) *extraction {
	if !cfg.Enabled || cfg.Mode == "off" || len(cfg.ProfileIDs) == 0 || client == nil {
		return nil
	}
	var s *extraction
	if cfg.ExtractionEnabled {
		s = &extraction{
			profileIDs: cfg.ProfileIDs, threshold: cfg.Threshold, client: client,
			preferVerifiedOriginal: cfg.Mode == "advisory",
		}
	}
	optional := stream && cfg.FallbackWithoutVerification
	liveSeparation := stream && s != nil
	if client.StartWorker == nil && !liveSeparation {
		return s
	}
	if optional || client.StartWorker == nil {
		// Bound speculative metadata reads. A strict stream can retry on the
		// actual window. Optional streams still verify the final span.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
	}
	info, err := client.SpeechInfo(ctx, liveSeparation)
	if s == nil {
		return nil
	}
	if err == nil {
		s.info.Store(&info)
	}
	if optional && (err != nil || info.SeparatesVocalStems() || info.ExtractionModel == "") {
		return nil
	}
	return s
}

func (s *extraction) modelInfo(ctx context.Context) (*sttpipeline.SpeakerResourceInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info := s.info.Load()
	if info == nil {
		current, err := s.client.Info(ctx)
		if err != nil {
			return nil, fmt.Errorf("inspect speaker separation model: %w", err)
		}
		s.info.CompareAndSwap(nil, &current)
		info = s.info.Load()
	}
	if info.SeparatesVocalStems() {
		return nil, errVocalsOnlySeparator
	}
	if info.ExtractionModel == "" {
		return nil, errNoSpeakerSeparator
	}
	return info, nil
}

func (s *extraction) Extract(ctx context.Context, pcm []byte) ([]byte, error) {
	start := time.Now()
	selected, err := s.selectVerified(ctx, pcm)
	if info := s.info.Load(); !s.segment && info != nil && info.Device == "cpu" {
		switch {
		case errors.Is(context.Cause(ctx), ingress.ErrSeparationBudget):
			s.client.ObserveStreamSeparation(*info, true)
		case err == nil || errors.Is(err, errNoMatchedSpeaker):
			s.client.ObserveStreamSeparation(*info, false)
		}
	}
	if s.logger != nil && err != nil && ctx.Err() != context.Canceled {
		s.logger.Printf("event=speaker_extraction_fallback reason=%s samples=%d elapsed_ms=%d",
			extractionReason(err), len(pcm)/audioformat.CanonicalBytesPerSample, time.Since(start).Milliseconds())
	}
	return selected.pcm, err
}

// Both logs and policy evidence cross the adapter boundary. Resource errors can
// include private enrollment identifiers or response bodies.
func extractionReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errWindowTooShort):
		return "short_window"
	case errors.Is(err, errInsufficientVoice):
		return "insufficient_voice"
	case errors.Is(err, errBelowThreshold):
		return "below_threshold"
	case errors.Is(err, errNoMatchedSpeaker):
		return "no_match"
	case errors.Is(err, errVocalsOnlySeparator), errors.Is(err, errNoSpeakerSeparator):
		return "unsupported"
	default:
		return "unavailable"
	}
}

type verifiedAudio struct {
	pcm   []byte
	proof sttpipeline.SpeakerVerifyResult
}

func (s *extraction) selectVerified(ctx context.Context, pcm []byte) (verifiedAudio, error) {
	info, err := s.modelInfo(ctx)
	if err != nil {
		return verifiedAudio{}, err
	}
	samples := len(pcm) / audioformat.CanonicalBytesPerSample
	// Separation preserves duration. If the entire recording is below the
	// voiced minimum, no source can qualify. The caller still verifies the
	// original against the configured fallback policy.
	if float64(samples)/audioformat.CanonicalSampleRate < info.MinVerifyVoicedSeconds {
		return verifiedAudio{}, errWindowTooShort
	}
	wav := audioformat.WAVFromCanonicalPCM(pcm)
	// Preserve the furthest completed stage when every candidate fails.
	rejection := errNoMatchedSpeaker
	var unavailable error
	var batch []*sttpipeline.SpeakerExtractionResult
	if info.CanShareSeparation(samples, len(s.profileIDs)) {
		batch, err = s.client.ExtractProfiles(ctx, wav, s.profileIDs)
		if err != nil {
			return verifiedAudio{}, err
		}
	}
	for i, profileID := range s.profileIDs {
		var result sttpipeline.SpeakerExtractionResult
		if batch == nil {
			result, err = s.client.Extract(ctx, wav, profileID, true)
		} else if batch[i] == nil {
			unavailable = errors.New("speaker enrollment unavailable")
			continue
		} else {
			result = *batch[i]
		}
		if ctx.Err() != nil {
			return verifiedAudio{}, ctx.Err()
		}
		if err != nil {
			unavailable = err
			continue
		}
		if !result.Matched {
			continue
		}
		if len(result.Audio) != len(pcm) {
			unavailable = fmt.Errorf("speaker extraction returned %d PCM bytes for a %d-byte window", len(result.Audio), len(pcm))
			continue
		}
		// Extraction ranks separated sources with a backend-specific heuristic.
		// Verify the exact candidate against the same profile at the configured
		// policy threshold before replacing any of the caller's audio.
		proof, err := s.client.Verify(ctx, audioformat.WAVFromCanonicalPCM(result.Audio), profileID, s.threshold)
		if ctx.Err() != nil {
			return verifiedAudio{}, ctx.Err()
		}
		if errors.Is(err, sttpipeline.ErrInvalidSpeakerProof) {
			continue
		}
		if err != nil {
			unavailable = fmt.Errorf("verify extracted speaker: %w", err)
			continue
		}
		if !proof.Matched {
			if proof.Sufficient {
				rejection = errBelowThreshold
			} else if rejection == errNoMatchedSpeaker {
				rejection = errInsufficientVoice
			}
			continue
		}
		if s.preferVerifiedOriginal && calibratedFidelityVerification(proof) &&
			info.Backend == "speechbrain" && info.ExtractionModel == "speechbrain/sepformer-wsj02mix" && !bytes.Equal(pcm, result.Audio) {
			original, preferred := s.verifiedOriginalPreferred(ctx, wav, profileID, proof.Score)
			if ctx.Err() != nil {
				return verifiedAudio{}, ctx.Err()
			}
			if preferred {
				return verifiedAudio{pcm, original}, nil
			}
		}
		return verifiedAudio{result.Audio, proof}, nil
	}
	if unavailable != nil {
		return verifiedAudio{}, unavailable
	}
	return verifiedAudio{}, rejection
}

func calibratedFidelityVerification(proof sttpipeline.SpeakerVerifyResult) bool {
	return proof.Backend == "speechbrain" && proof.Model == "speechbrain/spkrec-ecapa-voxceleb" && proof.VadModel == "silero"
}

func (s *extraction) verifiedOriginalPreferred(ctx context.Context, wav []byte, profileID string, extractedScore float64) (sttpipeline.SpeakerVerifyResult, bool) {
	original, err := s.client.Verify(ctx, wav, profileID, s.threshold)
	const minimumOriginalScoreAdvantage = 0.10
	return original, err == nil && calibratedFidelityVerification(original) && original.Matched &&
		original.Score >= extractedScore+minimumOriginalScoreAdvantage
}
