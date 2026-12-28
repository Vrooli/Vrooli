package server

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"deployment-manager/codesigning"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

func currentCandidateIntentValidator(profileRepo profiles.Repository, signingRepo codesigning.Repository, policy readiness.Checklist) func(context.Context, releases.CandidateIntent) error {
	return func(ctx context.Context, intent releases.CandidateIntent) error {
		current, target, err := candidateRequirements(ctx, intent.ProfileID, profileRepo, signingRepo, policy)
		if err != nil {
			return err
		}
		if current.Scenario != intent.Scenario {
			return fmt.Errorf("candidate intent scenario %q does not match current profile scenario %q", intent.Scenario, current.Scenario)
		}
		if (current.Scenario == "web-console" && intent.Channel != "staging") ||
			!slices.Equal(intent.Targets, []releases.TargetIdentity{target}) {
			return fmt.Errorf("the signed candidate must match the selected profile, channel and Linux x64 %s target", target.Format)
		}
		if intent.ProfileRevision != current.ProfileRevision {
			return fmt.Errorf("candidate intent profile revision is stale; current revision is %q", current.ProfileRevision)
		}
		if intent.PolicyVersion != current.PolicyVersion || intent.PolicyDigest != current.PolicyDigest {
			return fmt.Errorf("candidate intent readiness policy version/digest is stale")
		}
		if intent.ExpectedLinuxSignerRef != current.LinuxSignerRef {
			return fmt.Errorf("candidate intent signer does not match current profile signing identity")
		}
		return nil
	}
}

func currentCandidatePreparationContext(ctx context.Context, profileID string, profileRepo profiles.Repository, signingRepo codesigning.Repository, policy readiness.Checklist) (releases.CandidatePreparationContext, error) {
	current, _, err := candidateRequirements(ctx, profileID, profileRepo, signingRepo, policy)
	return current, err
}

// Preparation and later validation resolve the same profile, signing identity
// and qualified target. A stored intent never substitutes for this live check.
func candidateRequirements(ctx context.Context, profileID string, profileRepo profiles.Repository, signingRepo codesigning.Repository, policy readiness.Checklist) (releases.CandidatePreparationContext, releases.TargetIdentity, error) {
	var current releases.CandidatePreparationContext
	var target releases.TargetIdentity
	profile, err := currentCandidateProfile(ctx, profileRepo, profileID)
	if err != nil {
		return current, target, err
	}
	if profile.Version <= 0 || int64(profile.Version) > math.MaxUint32 || policy.Version <= 0 || policy.Version > math.MaxInt32 {
		return current, target, fmt.Errorf("candidate preparation profile %q has no current version", profileID)
	}

	format, err := releases.CandidateFormat(profile.Scenario, profile.ID)
	if err != nil {
		return current, target, err
	}
	signer, err := currentLinuxSigner(ctx, signingRepo, profileID)
	if err != nil {
		return current, target, err
	}
	digest, err := readiness.PolicyDigest(policy)
	if err != nil {
		return current, target, fmt.Errorf("compute current readiness policy digest: %w", err)
	}
	current = releases.CandidatePreparationContext{
		ProfileID: profile.ID, Scenario: profile.Scenario, ProfileVersion: uint32(profile.Version),
		ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version),
		PolicyVersion:   int32(policy.Version), PolicyDigest: digest, LinuxSignerRef: signer,
	}
	target = releases.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: format}
	return current, target, nil
}

func currentCandidateProfile(ctx context.Context, profileRepo profiles.Repository, profileID string) (*profiles.Profile, error) {
	profile, err := profileRepo.Get(ctx, profileID)
	if err != nil {
		return nil, fmt.Errorf("read current profile: %w", err)
	}
	if profile == nil || profile.ID != profileID {
		return nil, fmt.Errorf("candidate preparation profile %q is unavailable", profileID)
	}
	return profile, nil
}

func currentLinuxSigner(ctx context.Context, signingRepo codesigning.Repository, profileID string) (string, error) {
	signing, err := signingRepo.Get(ctx, profileID)
	if err != nil {
		return "", fmt.Errorf("read current profile signing identity: %w", err)
	}
	if signing == nil || !signing.Enabled || signing.Linux == nil || strings.TrimSpace(signing.Linux.GPGKeyID) == "" {
		return "", fmt.Errorf("profile has no current enabled Linux signing identity")
	}

	if !signing.Linux.Managed {
		return "", fmt.Errorf("configure a managed Linux signing key in Scenario to Desktop before preparing a release")
	}
	// The signer verifies the exact VALIDSIG fingerprint after signing.
	// An abbreviated key ID cannot establish that identity.
	key := strings.TrimSpace(signing.Linux.GPGKeyID)
	if (len(key) != 40 && len(key) != 64) || strings.Trim(key, "0123456789abcdefABCDEF") != "" {
		return "", fmt.Errorf("configure the full managed Linux signing fingerprint in Scenario to Desktop")
	}
	return "gpg:" + key, nil
}
