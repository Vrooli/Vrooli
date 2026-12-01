// Package speaker adapts the speaker-verification resource to the STT ingress
// and egress seams. It is intentionally separate from pipeline so neither
// package needs to depend on the other's downstream stream graph.
package speaker

import (
	"context"
	"errors"
	"fmt"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
)

type verification struct {
	cfg    sttpipeline.SpeakerConfig
	client *sttpipeline.SpeakerClient
	state  *sttpipeline.SessionSpeakerState
	logger logx.Logger
}

// NewIsolation builds one stateful verification stage per STT session.
func NewIsolation(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient, logger logx.Logger) egress.SpeakerIsolation {
	if !cfg.Enabled || cfg.Mode == "off" {
		return nil
	}
	return &verification{cfg: cfg, client: client, state: sttpipeline.NewSessionSpeakerState(cfg), logger: logger}
}

func (s *verification) Evaluate(ctx context.Context, audio []byte) egress.SpeakerVerdict {
	decision := sttpipeline.EvaluateSpeaker(ctx, s.cfg, s.client, audio)
	allowed, smoothed, reason := s.state.Observe(decision)
	score := smoothed
	if !s.state.HasEvidence() {
		score = decision.Score
	}
	verdict := egress.SpeakerVerdict{Allowed: allowed, Applied: decision.Applied, Score: score, Threshold: s.cfg.Threshold}
	if !allowed {
		if reason == "" {
			reason = sttpipeline.FormatSpeakerDecisionError(decision)
		}
		verdict.Reason = reason
	}
	if allowed && decision.Enabled && !decision.Applied {
		verdict.FallbackUsed = true
	}
	if s.logger != nil {
		s.logger.Printf("speaker-verify: allowed=%t applied=%t sufficient=%t voiced=%.2fs raw=%.3f smoothed=%.3f thr=%.2f mode=%s reason=%q", allowed, decision.Applied, decision.Sufficient, decision.VoicedSeconds, decision.Score, score, s.cfg.Threshold, s.cfg.Mode, verdict.Reason)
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
		Allowed: decision.Allowed, Applied: decision.Applied,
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
	profileIDs []string
	threshold  float64
	client     *sttpipeline.SpeakerClient
}

var errNoMatchedSpeaker = errors.New("no enrolled speaker matched the extracted audio")

// NewExtraction builds the target-speaker ingress stage for one session.
func NewExtraction(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
	if !cfg.Enabled || cfg.Mode == "off" || !cfg.ExtractionEnabled || len(cfg.ProfileIDs) == 0 || client == nil {
		return nil
	}
	return extraction{profileIDs: cfg.ProfileIDs, threshold: cfg.Threshold, client: client}
}

func (s extraction) Extract(ctx context.Context, pcm []byte) ([]byte, error) {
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
		if err != nil {
			unavailable = fmt.Errorf("verify extracted speaker: %w", err)
			continue
		}
		if !proof.Sufficient || !proof.Matched || proof.Score < s.threshold ||
			(proof.ProfileID != "" && proof.ProfileID != profileID) {
			continue
		}
		return result.Audio, nil
	}
	if unavailable != nil {
		return nil, unavailable
	}
	return nil, errNoMatchedSpeaker
}
