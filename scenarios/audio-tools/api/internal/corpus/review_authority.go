//go:build audio_lab

package corpus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var (
	ErrReviewerIdentity   = errors.New("corpus review requires an independently authenticated human")
	ErrReviewerCapability = errors.New("corpus review requires audio-tools write capability")
)

type referenceReviewAuthority struct {
	ReviewerSHA256 string `json:"reviewer_sha256"`
	ClipSHA256     string `json:"clip_sha256"`
}

func reviewAuthority(ctx context.Context, now time.Time) (*referenceReviewAuthority, error) {
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || principal.Issuer == "" ||
		(principal.Source != identity.SourceScenarioAuthenticator && principal.Source != identity.SourceCloudflareAccess) ||
		(!principal.ExpiresAt.IsZero() && !now.Before(principal.ExpiresAt)) {
		return nil, ErrReviewerIdentity
	}
	if _, err := authn.RequireCapability(ctx, "audio-tools:write"); err != nil {
		return nil, ErrReviewerCapability
	}
	key, err := json.Marshal([]string{string(principal.Source), principal.Issuer, principal.Realm, principal.Subject})
	if err != nil {
		return nil, err
	}
	return &referenceReviewAuthority{ReviewerSHA256: ReferenceDigest(string(key))}, nil
}

func (r ReferenceReview) qualificationBinding(clip Clip) (string, error) {
	scope, err := json.Marshal(struct {
		Version, ID, AudioSHA256, ReferenceSHA256, ReviewerSHA256 string
		ReviewerLabel, Protocol, ReviewedAt, GroupID              string
		Revision, SourceID, Speaker, Accent, License              string
		ManifestReferenceSHA256, LineageManifestSHA256            string
		Format                                                    string
		SampleRateHz                                              int
		DurationMs                                                int64
		Tags                                                      []string
		Source                                                    Source
		Split                                                     Split
		Condition                                                 NoiseCondition
		SNR                                                       float64
	}{
		Version: "corpus-reference-review/v1", ID: clip.ID, AudioSHA256: clip.ContentSHA256,
		ReferenceSHA256: r.ReferenceSHA256, ReviewerSHA256: r.Authority.ReviewerSHA256,
		ReviewerLabel: r.Reviewer, Protocol: r.Protocol, ReviewedAt: r.ReviewedAt, GroupID: r.ReviewGroupID,
		Revision: clip.CorpusRevision, SourceID: clip.SourceID, Speaker: clip.SpeakerPseudonym,
		Accent: clip.AccentGroup, License: clip.LicenseReference,
		ManifestReferenceSHA256: clip.ManifestTranscriptSHA256, LineageManifestSHA256: clip.LineageManifestSHA256,
		Format: clip.Format, SampleRateHz: clip.SampleRateHz, DurationMs: clip.DurationMs,
		Tags: clip.Tags, Source: clip.Source, Split: clip.Split, Condition: clip.NoiseCondition, SNR: clip.SNRDB,
	})
	if err != nil {
		return "", err
	}
	return ReferenceDigest(string(scope)), nil
}

func (r *ReferenceReview) validateQualification(clip Clip) error {
	if err := r.Validate(clip.ReferenceText); err != nil {
		return err
	}
	if r.Authority == nil || !validSHA256(r.Authority.ReviewerSHA256) {
		return errors.New("no verified human review from the corpus owner")
	}
	if !validSHA256(clip.ContentSHA256) {
		return errors.New("reviewed clip has no valid audio digest")
	}
	binding, err := r.qualificationBinding(clip)
	if err != nil || binding != r.Authority.ClipSHA256 {
		return fmt.Errorf("review is stale for the exact clip and provenance")
	}
	return nil
}
