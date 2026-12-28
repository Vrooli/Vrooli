package server

import (
	"context"
	"strings"
	"testing"

	"deployment-manager/codesigning"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

const fixtureSigningFingerprint = "123456789ABCDEF0123456789ABCDEF012345678"

type candidateProfileRepo struct {
	profiles.Repository
	profile *profiles.Profile
}

func (r candidateProfileRepo) Get(context.Context, string) (*profiles.Profile, error) {
	return r.profile, nil
}

type candidateSigningRepo struct {
	codesigning.Repository
	config *codesigning.SigningConfig
}

func (r candidateSigningRepo) Get(context.Context, string) (*codesigning.SigningConfig, error) {
	return r.config, nil
}

func TestCurrentCandidateIntentValidatorRejectsStaleOwnerIdentity(t *testing.T) {
	policy := readiness.DefaultChecklist()
	policyDigest, err := readiness.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	profile := &profiles.Profile{ID: "desktop", Scenario: "landing-page-business-suite", Version: 4}
	signing := &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{GPGKeyID: fixtureSigningFingerprint, Managed: true}}
	intent := releases.CandidateIntent{Channel: "stable", Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, ProfileID: profile.ID, Scenario: profile.Scenario, ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version), PolicyVersion: int32(policy.Version), PolicyDigest: policyDigest, ExpectedLinuxSignerRef: "gpg:" + fixtureSigningFingerprint}
	validate := currentCandidateIntentValidator(candidateProfileRepo{profile: profile}, candidateSigningRepo{config: signing}, policy)
	if err := validate(context.Background(), intent); err != nil {
		t.Fatalf("current owner identity rejected: %v", err)
	}

	cases := map[string]func(*releases.CandidateIntent){
		"stale profile revision": func(value *releases.CandidateIntent) {
			value.ProfileRevision = releases.CurrentProfileRevision(profile.ID, profile.Version-1)
		},
		"stale policy":          func(value *releases.CandidateIntent) { value.PolicyDigest = "stale" },
		"different signing key": func(value *releases.CandidateIntent) { value.ExpectedLinuxSignerRef = "gpg:OTHER" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			changed := intent
			mutate(&changed)
			if err := validate(context.Background(), changed); err == nil {
				t.Fatal("stale candidate identity accepted")
			}
		})
	}
	if releases.CurrentProfileRevision(profile.ID, profile.Version) == "" || strings.Contains(releases.CurrentProfileRevision(profile.ID, profile.Version), " ") {
		t.Fatal("profile revision is not a stable canonical value")
	}
}

func TestCandidatePreparationUsesTheQualifiedAppAndFormat(t *testing.T) {
	policy := readiness.DefaultChecklist()
	ctx := context.Background()
	for _, tc := range []struct {
		scenario, profile, channel, format string
		managed, supported                 bool
	}{
		{"web-console", "web-console/staging", "staging", "tar.gz", true, true},
		{"landing-page-business-suite", "lpbs/prod", "stable", "appimage", true, true},
		{"system-monitor", "system-monitor/staging", "staging", "tar.gz", true, false},
		{"web-console", "web-console/prod", "stable", "tar.gz", true, false},
		{"web-console", "web-console/staging", "staging", "tar.gz", false, false},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			profile := candidateProfileRepo{profile: &profiles.Profile{ID: tc.profile, Scenario: tc.scenario, Version: 2}}
			signing := candidateSigningRepo{config: &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{Managed: tc.managed, GPGKeyID: fixtureSigningFingerprint}}}
			current, err := currentCandidatePreparationContext(ctx, tc.profile, profile, signing, policy)
			if !tc.supported {
				if err == nil {
					t.Fatal("unsupported context accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			intent := releases.CandidateIntent{ProfileID: tc.profile, Scenario: tc.scenario, Channel: tc.channel, Targets: []releases.TargetIdentity{{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: tc.format}}, PolicyDigest: current.PolicyDigest, PolicyVersion: current.PolicyVersion, ExpectedLinuxSignerRef: current.LinuxSignerRef, ProfileRevision: current.ProfileRevision}
			validate := currentCandidateIntentValidator(profile, signing, policy)
			if err := validate(ctx, intent); err != nil {
				t.Fatal(err)
			}
			intent.Targets[0].Format = "msix"
			if validate(ctx, intent) == nil {
				t.Fatal("wrong target format accepted")
			}
			intent.Targets[0].Format = tc.format
			intent.Scenario = "system-monitor"
			if validate(ctx, intent) == nil {
				t.Fatal("wrong scenario accepted")
			}
		})
	}
}

func TestCandidatePreparationRefusesAbbreviatedManagedKey(t *testing.T) {
	signing := candidateSigningRepo{config: &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{Managed: true, GPGKeyID: "ABCD1234"}}}
	if _, err := currentLinuxSigner(t.Context(), signing, "lpbs/prod"); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("accepted abbreviated key: %v", err)
	}
}
