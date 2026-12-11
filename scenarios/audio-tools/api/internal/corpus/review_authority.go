//go:build audio_lab

package corpus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

func mintAttributionReviewAuthority(ctx context.Context, now time.Time) (*attributionReviewAuthority, error) {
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
	return &attributionReviewAuthority{ReviewerSHA256: ReferenceDigest(string(key))}, nil
}

// TimedReferenceDigest hashes the exact ordered annotation, including each
// word's text, start/end bounds, and speaker id. Overlaps are retained because
// intervals are represented independently in the ordered word list.
func TimedReferenceDigest(reference *TimedReference) (string, error) {
	if reference == nil || len(reference.Words) == 0 {
		return "", fmt.Errorf("timed reference is required")
	}
	encoded, err := json.Marshal(reference.Words)
	if err != nil {
		return "", err
	}
	return ReferenceDigest(string(encoded)), nil
}

func attributionBinding(clip Clip, review AttributionReview) (string, error) {
	digest, err := TimedReferenceDigest(clip.TimedReference)
	if err != nil {
		return "", err
	}
	if digest != review.TimedReferenceSHA256 || review.Authority == nil {
		return "", fmt.Errorf("attribution review does not match timed reference")
	}
	encoded, err := json.Marshal(struct {
		Version, ClipID, AudioSHA256, TimedReferenceSHA256 string
		ReviewerSHA256, Reviewer, Protocol, ReviewedAt     string
	}{"speaker-attribution-review/v1", clip.ID, clip.ContentSHA256, digest,
		review.Authority.ReviewerSHA256, review.Reviewer, review.Protocol, review.ReviewedAt})
	if err != nil {
		return "", err
	}
	return ReferenceDigest(string(encoded)), nil
}

func (r *AttributionReview) ValidateFor(clip Clip) error {
	if r == nil || strings.TrimSpace(r.Reviewer) == "" || strings.TrimSpace(r.Protocol) == "" {
		return fmt.Errorf("attribution review requires reviewer and protocol")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.ReviewedAt); err != nil {
		return fmt.Errorf("attribution review requires reviewed_at in RFC3339 format")
	}
	if r.Authority == nil || !validSHA256(r.Authority.ReviewerSHA256) || !validSHA256(r.Authority.BindingSHA256) {
		return fmt.Errorf("attribution review has no owner authority")
	}
	if !validSHA256(r.TimedReferenceSHA256) {
		return fmt.Errorf("attribution review has invalid timed reference digest")
	}
	binding, err := attributionBinding(clip, *r)
	if err != nil || binding != r.Authority.BindingSHA256 {
		return fmt.Errorf("attribution review is stale for the exact timed reference")
	}
	return nil
}

func (r *AttributionReview) HasOwnerAuthority() bool {
	return r != nil && r.Authority != nil && validSHA256(r.Authority.ReviewerSHA256) && validSHA256(r.Authority.BindingSHA256)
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
