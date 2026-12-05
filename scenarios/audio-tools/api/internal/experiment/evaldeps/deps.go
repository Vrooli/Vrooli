//go:build audio_lab

// Package evaldeps composes experiment evaluation's concrete corpus, STT, and
// speaker-resource adapters into the transport-free eval runner ports.
package evaldeps

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"audio-tools/internal/ai/sttchain"
	intcorpus "audio-tools/internal/corpus"
	inteval "audio-tools/internal/eval"
	"audio-tools/internal/logx"
	sttpkg "audio-tools/internal/stt"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
	sttspeaker "audio-tools/internal/stt/speaker"
)

// New creates the runner dependencies for experiment reports.
func New(logger logx.Logger, corpusSvc *intcorpus.Service, providerForEngine func(string) sttchain.Provider, defaults sttpkg.StreamConfig, speakerClient *sttpipeline.SpeakerClient, speechActivityURL string, diarizationClient diarization.Client) inteval.RunnerDeps {
	return inteval.RunnerDeps{
		LoadClips: func(ctx context.Context, ids []string) ([]inteval.Clip, error) {
			return LoadClips(ctx, logger, corpusSvc, ids, "")
		},
		NewProvider:          func() sttchain.Provider { return providerForEngine("whisper-local") },
		NewProviderForEngine: providerForEngine,
		Defaults:             defaults,
		SpeechActivityURL:    speechActivityURL,
		Diarization:          diarizationClient,
		SpeakerResource:      speakerClient,
		NewSpeakerIsolation:  func() egress.SpeakerIsolation { return nil },
		NewSpeakerExtraction: func() ingress.TargetExtractor { return nil },
		NewSpeakerIsolationForConfig: func(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) egress.SpeakerIsolation {
			return sttspeaker.NewIsolation(cfg, client, logger)
		},
		NewSpeakerExtractionForConfig: func(cfg sttpipeline.SpeakerConfig, client *sttpipeline.SpeakerClient) ingress.TargetExtractor {
			return sttspeaker.NewExtraction(cfg, client)
		},
	}
}

// LoadClips selects and loads the same corpus inputs for direct replay and
// materialized recipes. Explicit tag selection checks metadata before audio.
func LoadClips(ctx context.Context, logger logx.Logger, corpusSvc *intcorpus.Service, ids []string, tagContains string) ([]inteval.Clip, error) {
	if corpusSvc == nil {
		return nil, fmt.Errorf("eval corpus service is not configured")
	}
	if logger != nil {
		logger.Printf("experiment corpus load started: requested_clip_count=%d", len(ids))
	}
	filterExplicit := len(ids) != 0 && tagContains != ""
	if len(ids) == 0 {
		all, err := corpusSvc.ListClips(ctx, intcorpus.ListFilter{TagContains: tagContains})
		if err != nil {
			return nil, err
		}
		ids = make([]string, 0, len(all))
		for _, clip := range all {
			ids = append(ids, clip.ID)
		}
		if logger != nil {
			logger.Printf("experiment corpus metadata loaded: clip_count=%d", len(ids))
		}
	}
	clips := make([]inteval.Clip, 0, len(ids))
	for index, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("load corpus canceled before clip %q (%d/%d): %w", id, index+1, len(ids), err)
		}
		if filterExplicit {
			meta, err := corpusSvc.GetClip(ctx, id)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(meta.Tags, func(tag string) bool { return strings.Contains(tag, tagContains) }) {
				continue
			}
		}
		audio, meta, err := corpusSvc.GetClipAudio(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("load audio for clip %q: %w", id, err)
		}
		clips = append(clips, evalClip(audio, meta))
		if logger != nil && ((index+1)%10 == 0 || index+1 == len(ids)) {
			logger.Printf("experiment corpus audio loaded: clip_count=%d/%d", index+1, len(ids))
		}
	}
	if logger != nil {
		logger.Printf("experiment corpus load completed: clip_count=%d", len(clips))
	}
	return clips, nil
}

func evalClip(audio []byte, meta intcorpus.Clip) inteval.Clip {
	rate := meta.SampleRateHz
	if rate <= 0 {
		rate = 16000
	}
	clip := inteval.Clip{ID: meta.ID, PCM: audio, SampleRate: rate, Reference: meta.ReferenceText, Format: meta.Format}
	if meta.AttributionReview == nil {
		clip.AttributionReviewSkipReason = "speaker_reference_review_absent"
	} else if !meta.AttributionReview.HasOwnerAuthority() {
		clip.AttributionReviewSkipReason = "speaker_reference_review_untrusted"
	} else if digest, err := intcorpus.TimedReferenceDigest(meta.TimedReference); err != nil || digest != meta.AttributionReview.TimedReferenceSHA256 {
		clip.AttributionReviewSkipReason = "speaker_reference_review_stale"
	} else if err := meta.AttributionReview.ValidateFor(meta); err != nil {
		clip.AttributionReviewSkipReason = "speaker_reference_review_invalid"
	} else {
		clip.AttributionReviewValid = true
	}
	if timed := meta.TimedReference; timed != nil {
		clip.TimedReference = make([]inteval.TimedWord, len(timed.Words))
		for i, word := range timed.Words {
			clip.TimedReference[i] = inteval.TimedWord{Word: word.Word, Start: word.StartSeconds, End: word.EndSeconds, SpeakerID: word.SpeakerID}
		}
		p := timed.Provenance
		clip.TimingProvenance = &inteval.TimingReferenceProvenance{
			Status: p.Status, SourceReference: p.SourceReference, AlignmentTool: p.AlignmentTool, AlignmentModel: p.AlignmentModel,
			Reviewer: p.Reviewer, ReviewMethod: p.ReviewMethod, ReviewedAt: p.ReviewedAt,
		}
	}
	return clip
}
