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
	signing := &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{GPGKeyID: "ABCD1234"}}
	intent := releases.CandidateIntent{ProfileID: profile.ID, Scenario: profile.Scenario, ProfileRevision: releases.CurrentProfileRevision(profile.ID, profile.Version), PolicyVersion: int32(policy.Version), PolicyDigest: policyDigest, ExpectedLinuxSignerRef: "gpg:ABCD1234"}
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
