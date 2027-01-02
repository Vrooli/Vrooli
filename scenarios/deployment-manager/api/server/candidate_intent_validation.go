package server

import (
	"context"
	"fmt"
	"math"
	"slices"

	"deployment-manager/codesigning"
	"deployment-manager/internal/evidence"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type candidatePreparationPolicy struct {
	profiles  profiles.Repository
	signing   codesigning.Repository
	checklist readiness.Checklist
	targets   interface {
		GetRequiredTargets(context.Context, string) ([]evidence.RequiredTarget, error)
	}
}

// Resolve is shared by preparation, qualification, review and promotion.
// A previously saved intent cannot substitute for the current declaration.
func (p candidatePreparationPolicy) Resolve(ctx context.Context, profileID string) (releases.CandidatePreparationContext, error) {
	var current releases.CandidatePreparationContext
	profile, err := currentCandidateProfile(ctx, p.profiles, profileID)
	if err != nil {
		return current, err
	}
	if !validCandidateVersions(profile.Version, p.checklist.Version) {
		return current, fmt.Errorf("candidate preparation profile %q has no current version", profileID)
	}
	required, err := p.targets.GetRequiredTargets(ctx, profileID)
	if err != nil {
		return current, fmt.Errorf("read current profile targets: %w", err)
	}
	target, scopes, err := selectedCandidateTarget(profile, required)
	if err != nil {
		return current, err
	}
	digest, err := readiness.PolicyDigest(p.checklist)
	if err != nil {
		return current, fmt.Errorf("compute current readiness policy digest: %w", err)
	}
	signing, err := p.signing.Get(ctx, profileID)
	if err != nil {
		return current, fmt.Errorf("read current profile signing identity: %w", err)
	}
	signer, err := selectedSigner(signing, target)
	if err != nil {
		return current, err
	}
	current = releases.CandidatePreparationContext{
		ProfileID: profile.ID, Scenario: profile.Scenario, ProfileVersion: uint32(profile.Version),
		ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version),
		PolicyVersion:   int32(p.checklist.Version), PolicyDigest: digest, SignerRef: signer,
		Target: target, InstallationScopes: scopes,
	}
	if target.OS == "linux" {
		current.LinuxSignerRef = signer
	}
	return current, nil
}

func (p candidatePreparationPolicy) Validate(ctx context.Context, intent releases.CandidateIntent) error {
	current, err := p.Resolve(ctx, intent.ProfileID)
	if err != nil {
		return err
	}
	if current.Scenario != intent.Scenario {
		return fmt.Errorf("candidate intent scenario %q does not match current profile scenario %q", intent.Scenario, current.Scenario)
	}
	if !validCandidateChannel(current.Scenario, current.Target.Format, intent.Channel) ||
		!slices.Equal(intent.Targets, []releases.TargetIdentity{current.Target}) ||
		!slices.Equal(intent.InstallationScopes, current.InstallationScopes) {
		return fmt.Errorf("the signed candidate must match the selected profile, channel, %s %s target and installation scopes", current.Target.ID, current.Target.Format)
	}
	if intent.ProfileRevision != current.ProfileRevision {
		return fmt.Errorf("candidate intent profile revision is stale, current revision is %q", current.ProfileRevision)
	}
	if intent.PolicyVersion != current.PolicyVersion || intent.PolicyDigest != current.PolicyDigest {
		return fmt.Errorf("candidate intent readiness policy version/digest is stale")
	}
	if (intent.ExpectedLinuxSignerRef == "") == (intent.ExpectedSignerRef == "") ||
		(intent.ExpectedLinuxSignerRef != "" && current.Target.OS != "linux") ||
		intent.SignerRef() != current.SignerRef {
		return fmt.Errorf("candidate intent signer does not match current profile signing identity")
	}
	return nil
}

// DesktopCandidate projects the same declared installer used by preparation.
// Viewing a private build does not require access to a signing credential.
func (p candidatePreparationPolicy) DesktopCandidate(ctx context.Context, profile *profiles.Profile) (releases.DesktopCandidate, error) {
	rows, err := p.targets.GetRequiredTargets(ctx, profile.ID)
	if err != nil {
		return releases.DesktopCandidate{}, err
	}
	for _, row := range rows {
		if row.Ramp == evidence.DesktopRamp {
			target, _, err := selectedCandidateTarget(profile, rows)
			if err != nil {
				return releases.DesktopCandidate{}, err
			}
			return releases.DesktopCandidate{Platform: target.OS, TargetID: target.ID, Format: target.Format}, nil
		}
	}
	return releases.DesktopCandidateFor(profile.Scenario, profile.ID), nil
}

func selectedCandidateTarget(profile *profiles.Profile, rows []evidence.RequiredTarget) (releases.TargetIdentity, []string, error) {
	var target releases.TargetIdentity
	var scopes []string
	settings, _ := profile.Settings.(map[string]any)
	for _, row := range rows {
		if row.Ramp != evidence.DesktopRamp {
			continue
		}
		if err := row.Validate(); err != nil {
			return target, nil, err
		}
		selected, err := deliveryramp.DesktopRelease(row.DeliveryTargetID, row.Format)
		if err != nil {
			return target, nil, err
		}
		if target.ID != "" && target != releases.TargetIdentity(selected) {
			return target, nil, fmt.Errorf("choose one installer per candidate profile")
		}
		target = releases.TargetIdentity(selected)
		if row.InstallationScope != "" {
			scopes = append(scopes, row.InstallationScope)
		}
	}
	if target.ID != "" {
		if settings["delivery_target"] != "desktop" {
			return target, nil, fmt.Errorf("select a desktop delivery profile before preparing an installer")
		}
		if profile.ID == releases.CloudA2ProfileID || (profile.Scenario == "web-console" && target.Format != "appimage") {
			return target, nil, fmt.Errorf("this protected profile does not allow the selected desktop delivery target")
		}
		ordered, err := deliveryramp.CanonicalInstallationScopes(target.OS, scopes)
		return target, ordered, err
	}
	// Previously issued Linux and staging records have no desktop declaration.
	// Only the existing legacy producers can resolve those profile IDs.
	format, err := releases.CandidateFormat(profile.Scenario, profile.ID)
	if err != nil {
		return target, nil, fmt.Errorf("declare a signed desktop target for this profile: %w", err)
	}
	if profile.Scenario == "web-console" && format == "appimage" && settings["delivery_target"] != "desktop" {
		return target, nil, fmt.Errorf("choose a Web Console desktop profile to prepare a signed download")
	}
	return releases.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: format}, nil, nil
}

func selectedSigner(signing *codesigning.SigningConfig, target releases.TargetIdentity) (string, error) {
	if target.OS == "windows" {
		if signing == nil || !signing.Enabled || signing.Windows == nil {
			return "", fmt.Errorf("profile has no current enabled Windows signing identity")
		}
		w := signing.Windows
		if w.CertificateFile != "" || w.CertificatePasswordEnv != "" {
			return "", fmt.Errorf("a Windows release profile requires only a certificate store identity")
		}
		return deliveryramp.WindowsStoreSigner(w.CertificateSource, w.CertificateThumbprint, w.SignAlgorithm, w.TimestampServer, w.DualSign)
	}
	key, err := codesigning.ManagedLinuxFingerprint(signing)
	if err != nil {
		return "", err
	}
	return "gpg:" + key, nil
}

func validCandidateChannel(scenario, format, channel string) bool {
	if scenario != "web-console" {
		return true
	}
	switch format {
	case "tar.gz":
		return channel == "staging"
	case "appimage":
		return channel == "stable"
	default:
		return false
	}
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

func validCandidateVersions(version int, policyVersion int) bool {
	return version > 0 && int64(version) <= math.MaxUint32 && policyVersion > 0 && policyVersion <= math.MaxInt32
}
