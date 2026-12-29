package server

import (
	"context"
	"strings"
	"testing"

	"deployment-manager/codesigning"
	"deployment-manager/internal/evidence"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"slices"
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
	validate := candidatePreparationPolicy{profiles: candidateProfileRepo{profile: profile}, signing: candidateSigningRepo{config: signing}, checklist: policy, targets: profileTestTargets(nil)}.Validate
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
		{"web-console", "web-console/desktop", "stable", "appimage", true, true},
		{"web-console", "web-console/desktop", "stable", "appimage", false, false},
		{"web-console", "web-console/staging", "staging", "tar.gz", false, false},
	} {
		t.Run(tc.profile, func(t *testing.T) {
			profile := candidateProfileRepo{profile: &profiles.Profile{ID: tc.profile, Scenario: tc.scenario, Version: 2}}
			if tc.profile == "web-console/desktop" {
				profile.profile.Settings = map[string]any{"delivery_target": "desktop"}
			}
			signing := candidateSigningRepo{config: &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{Managed: tc.managed, GPGKeyID: fixtureSigningFingerprint}}}
			current, err := candidatePreparationPolicy{profiles: profile, signing: signing, checklist: policy, targets: profileTestTargets(nil)}.Resolve(ctx, tc.profile)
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
			validate := candidatePreparationPolicy{profiles: profile, signing: signing, checklist: policy, targets: profileTestTargets(nil)}.Validate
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
	if _, err := selectedSigner(signing.config, releases.TargetIdentity{OS: "linux"}); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("accepted abbreviated key: %v", err)
	}
}

type profileTestTargets []evidence.RequiredTarget

func (t profileTestTargets) GetRequiredTargets(context.Context, string) ([]evidence.RequiredTarget, error) {
	return t, nil
}

func TestCandidatePreparationSelectsOneDeclaredSignedInstaller(t *testing.T) {
	for _, scenario := range []string{"vrooli-onboarding", "notes"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			profile := &profiles.Profile{ID: "private-desktop", Scenario: scenario, Version: 4, Settings: map[string]any{"delivery_target": "desktop"}}
			signing := &codesigning.SigningConfig{Enabled: true, Windows: &codesigning.WindowsSigningConfig{CertificateSource: "store", CertificateThumbprint: fixtureSigningFingerprint, SignAlgorithm: "sha256", TimestampServer: "https://timestamp.invalid"}}
			row := evidence.RequiredTarget{Ramp: evidence.DesktopRamp, Platform: "desktop", OS: "windows", DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST, DeliveryTargetID: "win-x64", Architecture: "amd64", Format: "nsis", InstallationScope: "current-user"}
			rows := profileTestTargets{row, row}
			rows[1].InstallationScope = "all-users"
			policy := candidatePreparationPolicy{profiles: candidateProfileRepo{profile: profile}, signing: candidateSigningRepo{config: signing}, targets: rows, checklist: readiness.DefaultChecklist()}
			current, err := policy.Resolve(ctx, profile.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.LinuxSignerRef != "" || current.SignerRef != "authenticode:"+fixtureSigningFingerprint || current.Target.ID != "win-x64" || current.Target.OS != "windows" || current.Target.Format != "nsis" || !slices.Equal(current.InstallationScopes, []string{"all-users", "current-user"}) {
				t.Fatalf("profile lost Windows identity: %+v", current)
			}
			intent := releases.CandidateIntent{ProfileID: profile.ID, Scenario: scenario, CandidateCommit: strings.Repeat("a", 40), ProfileRevision: current.ProfileRevision, ExpectedSignerRef: current.SignerRef, PolicyDigest: current.PolicyDigest, PolicyVersion: current.PolicyVersion, Targets: []releases.TargetIdentity{current.Target}, InstallationScopes: current.InstallationScopes, Channel: "private", DestinationRevisionID: "retained", AuthorizationEpoch: 1, SourceReleaseDigest: strings.Repeat("e", 64)}
			wire, err := intent.Proto()
			if err != nil {
				t.Fatal(err)
			}
			round, err := releases.CandidateIntentFromProto(wire)
			if err != nil || policy.Validate(ctx, round) != nil {
				t.Fatalf("valid profile lost in transit: %+v %v", round, err)
			}
			check := func(reason string) {
				t.Helper()
				if err := policy.Validate(ctx, intent); err == nil {
					t.Fatal(reason)
				}
			}
			signing.Windows.CertificateThumbprint = strings.Repeat("D", 40)
			check("signed intent survived key rotation")
			signing.Windows.CertificateThumbprint = fixtureSigningFingerprint
			policy.targets = rows[:1]
			check("signed intent survived scope change")
			policy.targets = rows
			rows[1].DeliveryTargetID = "windows-amd64"
			check("two different target IDs were collapsed")
			rows[1].DeliveryTargetID = row.DeliveryTargetID
			rows[1].OS = "linux"
			check("invalid profile OS was accepted")
			rows[1].OS = "windows"
			rows[1].InstallationScope = "current-user"
			check("repeated profile scopes were accepted")
			policy.targets = profileTestTargets(nil)
			check("missing declaration fell back to Linux")
			policy.targets = rows[:1]
			profile.Settings = map[string]any{"delivery_target": "cloud"}
			check("cloud profile inherited Windows signing")
		})
	}
}

func TestExplicitLinuxProfileOutsideLegacyProducerList(t *testing.T) {
	p := &profiles.Profile{ID: "demo/desktop", Scenario: "demo", Settings: map[string]any{"delivery_target": "desktop"}}
	row := evidence.RequiredTarget{Ramp: evidence.DesktopRamp, Platform: "desktop", OS: "linux", DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST, DeliveryTargetID: "linux-x64", Architecture: "amd64", Format: "appimage"}
	target, scopes, err := selectedCandidateTarget(p, []evidence.RequiredTarget{row})
	if err != nil || target.Format != "appimage" || target.Architecture != "x64" || len(scopes) != 0 {
		t.Fatal(target, scopes, err)
	}
}
