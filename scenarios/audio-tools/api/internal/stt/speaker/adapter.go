// Package speaker adapts the speaker-verification resource to the STT ingress
// and egress seams. It is intentionally separate from pipeline so neither
// package needs to depend on the other's downstream stream graph.
package speaker

import (
	"context"
	"errors"
	"fmt"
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
	extractor := NewExtraction(ctx, cfg, client)
	return &verification{
		cfg: cfg, client: client, state: sttpipeline.NewSessionSpeakerState(cfg), logger: logger,
		extractionUnavailable: cfg.ExtractionEnabled && extractor == nil,
	}, extractor
}

func (s *verification) Evaluate(ctx context.Context, audio []byte) egress.SpeakerVerdict {
	decision := sttpipeline.EvaluateSpeaker(ctx, s.cfg, s.client, audio)
	session := s.state.Observe(decision)
	verdict := egress.SpeakerVerdict{
		Allowed: session.Allowed, Applied: decision.Applied,
		Matched: decision.Sufficient && decision.Matched,
		Score:   session.Score, Threshold: s.cfg.Threshold, Reason: session.Reason,
		FallbackUsed: session.Allowed && (s.extractionUnavailable || (decision.Enabled && !decision.Applied)),
	}
	if s.logger != nil {
		// Keep remote error strings, profile IDs and transcript content out of this diagnostic.
		s.logger.Printf("speaker-verify: allowed=%t applied=%t sufficient=%t voiced=%.2fs raw=%.3f smoothed=%.3f thr=%g mode=%s "+
			"phase=%s matched=%t accrued=%.3fs minimum=%gs extraction_unavailable=%t",
			session.Allowed, decision.Applied, decision.Sufficient, decision.VoicedSeconds, decision.Score, session.Score,
			s.cfg.Threshold, s.cfg.Mode, session.Phase, verdict.Matched, session.AccruedSeconds, session.MinDecisionSeconds, s.extractionUnavailable)
	}
	return verdict
}

func (s *verification) AllowMissingAudio() bool {
	return s.cfg.Mode == "advisory" || s.cfg.FallbackWithoutVerification
}

// EvaluateBatch applies the verifier's terminal verdict to a complete upload.
// The streaming accumulator can wait for more voiced audio; a batch cannot.
func EvaluateBatch(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, audio []byte) egress.SpeakerVerdict {
	decision := sttpipeline.EvaluateSpeaker(ctx, cfg, client, audio)
	verdict := egress.SpeakerVerdict{
		Allowed: decision.Allowed, Applied: decision.Applied, Matched: decision.Sufficient && decision.Matched,
		Score: decision.Score, Threshold: cfg.Threshold,
	}
	if !decision.Sufficient {
		verdict.Allowed = cfg.Mode == "advisory" || cfg.FallbackWithoutVerification
		verdict.Reason = "insufficient voiced audio for speaker verification"
	} else if !decision.Allowed {
		verdict.Reason = sttpipeline.FormatSpeakerDecisionError(decision)
		if decision.Applied {
			verdict.Reason = "speaker score below threshold for uploaded audio"
		}
	}
	verdict.FallbackUsed = verdict.Allowed && !verdict.Applied
	return verdict
}

type extraction struct {
	profileIDs             []string
	threshold              float64
	client                 *sttpipeline.SpeakerClient
	preferVerifiedOriginal bool
	streamWindow           bool
	info                   atomic.Pointer[sttpipeline.SpeakerResourceInfo]
}

var errNoMatchedSpeaker = errors.New("no enrolled speaker matched the extracted audio")
var errWindowTooShort = errors.New("speaker extraction window cannot meet the resource's minimum voiced duration")
var errVocalsOnlySeparator = errors.New("target speaker extraction is unavailable with the vocals/accompaniment separator")
var errNoSpeakerSeparator = errors.New("the speaker runtime reports no target extraction model")

// NewExtraction builds the target-speaker ingress stage for one session.
func NewExtraction(ctx context.Context, cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
	s := newExtraction(cfg, client, false, true)
	if s == nil {
		return nil
	}
	// A window costs 1.5 seconds even if extraction can only pass PCM through.
	// When the saved policy permits fallback, check metadata once, before
	// buffering. Each new turn probes again. Verification still runs on egress.
	if cfg.FallbackWithoutVerification {
		probe, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		if _, err := s.modelInfo(probe); err != nil {
			return nil
		}
	}
	return s
}

// NewBatchExtraction allows an advisory upload to keep verified original audio
// when separation significantly weakens the same speaker's verification.
func NewBatchExtraction(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
	s := newExtraction(cfg, client, cfg.Mode == "advisory", false)
	if s == nil {
		return nil
	}
	return s
}

func newExtraction(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, preferVerifiedOriginal, streamWindow bool) *extraction {
	if !cfg.Enabled || cfg.Mode == "off" || !cfg.ExtractionEnabled || len(cfg.ProfileIDs) == 0 || client == nil {
		return nil
	}
	return &extraction{
		profileIDs: cfg.ProfileIDs, threshold: cfg.Threshold,
		client: client, preferVerifiedOriginal: preferVerifiedOriginal, streamWindow: streamWindow,
	}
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
	info, err := s.modelInfo(ctx)
	if err != nil {
		return nil, err
	}
	if s.streamWindow {
		samples := len(pcm) / audioformat.CanonicalBytesPerSample
		if float64(samples)/audioformat.CanonicalSampleRate < info.MinVerifyVoicedSeconds {
			return nil, errWindowTooShort
		}
	}
	wav := audioformat.WAVFromCanonicalPCM(pcm)
	var unavailable error
	for _, profileID := range s.profileIDs {
		result, err := s.client.Extract(ctx, wav, profileID, true)
		if ctx.Err() != nil {
			return nil, ctx.Err()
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
			return nil, ctx.Err()
		}
		if errors.Is(err, sttpipeline.ErrInvalidSpeakerProof) {
			continue
		}
		if err != nil {
			unavailable = fmt.Errorf("verify extracted speaker: %w", err)
			continue
		}
		if !proof.Matched {
			continue
		}
		if s.preferVerifiedOriginal && calibratedFidelityVerification(proof) &&
			info.Backend == "speechbrain" && info.ExtractionModel == "speechbrain/sepformer-wsj02mix" {
			preferred := s.verifiedOriginalPreferred(ctx, wav, profileID, proof.Score)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if preferred {
				return pcm, nil
			}
		}
		return result.Audio, nil
	}
	if unavailable != nil {
		return nil, unavailable
	}
	return nil, errNoMatchedSpeaker
}

func calibratedFidelityVerification(proof sttpipeline.SpeakerVerifyResult) bool {
	return proof.Backend == "speechbrain" && proof.Model == "speechbrain/spkrec-ecapa-voxceleb" && proof.VadModel == "silero"
}

func (s *extraction) verifiedOriginalPreferred(ctx context.Context, wav []byte, profileID string, extractedScore float64) bool {
	original, err := s.client.Verify(ctx, wav, profileID, s.threshold)
	const minimumOriginalScoreAdvantage = 0.10
	return err == nil && calibratedFidelityVerification(original) && original.Matched &&
		original.Score >= extractedScore+minimumOriginalScoreAdvantage
}
