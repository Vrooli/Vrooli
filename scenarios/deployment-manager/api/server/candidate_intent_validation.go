package server

import (
	"context"
	"fmt"
	"strings"

	"deployment-manager/codesigning"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

func currentCandidateIntentValidator(profileRepo profiles.Repository, signingRepo codesigning.Repository, policy readiness.Checklist) func(context.Context, releases.CandidateIntent) error {
	policyDigest, digestErr := readiness.PolicyDigest(policy)
	return func(ctx context.Context, intent releases.CandidateIntent) error {
		if digestErr != nil {
			return fmt.Errorf("compute current readiness policy digest: %w", digestErr)
		}
		profile, err := profileRepo.Get(ctx, intent.ProfileID)
		if err != nil {
			return fmt.Errorf("read current profile: %w", err)
		}
		if profile == nil {
			return fmt.Errorf("candidate intent profile %q is not current", intent.ProfileID)
		}
		if profile.Scenario != intent.Scenario {
			return fmt.Errorf("candidate intent scenario %q does not match current profile scenario %q", intent.Scenario, profile.Scenario)
		}
		currentProfileRevision := releases.CurrentProfileRevision(profile.ID, profile.Version)
		if intent.ProfileRevision != currentProfileRevision {
			return fmt.Errorf("candidate intent profile revision is stale; current revision is %q", currentProfileRevision)
		}
		if intent.PolicyVersion != int32(policy.Version) || intent.PolicyDigest != policyDigest {
			return fmt.Errorf("candidate intent readiness policy version/digest is stale")
		}
		signing, err := signingRepo.Get(ctx, intent.ProfileID)
		if err != nil {
			return fmt.Errorf("read current profile signing identity: %w", err)
		}
		if signing == nil || !signing.Enabled || signing.Linux == nil || strings.TrimSpace(signing.Linux.GPGKeyID) == "" {
			return fmt.Errorf("profile has no current enabled Linux signing identity")
		}
		if intent.ExpectedLinuxSignerRef != "gpg:"+strings.TrimSpace(signing.Linux.GPGKeyID) {
			return fmt.Errorf("candidate intent signer does not match current profile signing identity")
		}
		return nil
	}
}

func currentCandidatePreparationContext(ctx context.Context, profileID string, profileRepo profiles.Repository, signingRepo codesigning.Repository, policy readiness.Checklist) (releases.CandidatePreparationContext, error) {
	profile, err := profileRepo.Get(ctx, profileID)
	if err != nil {
		return releases.CandidatePreparationContext{}, fmt.Errorf("read current profile: %w", err)
	}
	if profile == nil {
		return releases.CandidatePreparationContext{}, fmt.Errorf("candidate preparation profile %q is unavailable", profileID)
	}
	if profile.Version <= 0 {
		return releases.CandidatePreparationContext{}, fmt.Errorf("candidate preparation profile %q has no current version", profileID)
	}
	signing, err := signingRepo.Get(ctx, profileID)
	if err != nil {
		return releases.CandidatePreparationContext{}, fmt.Errorf("read current profile signing identity: %w", err)
	}
	if signing == nil || !signing.Enabled || signing.Linux == nil || strings.TrimSpace(signing.Linux.GPGKeyID) == "" {
		return releases.CandidatePreparationContext{}, fmt.Errorf("profile has no current enabled Linux signing identity")
	}
	digest, err := readiness.PolicyDigest(policy)
	if err != nil {
		return releases.CandidatePreparationContext{}, fmt.Errorf("compute current readiness policy digest: %w", err)
	}
	return releases.CandidatePreparationContext{ProfileID: profile.ID, Scenario: profile.Scenario, ProfileVersion: uint32(profile.Version), ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version), PolicyVersion: int32(policy.Version), PolicyDigest: digest, LinuxSignerRef: "gpg:" + strings.TrimSpace(signing.Linux.GPGKeyID)}, nil
}
