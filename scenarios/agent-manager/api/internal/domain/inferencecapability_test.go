package domain

import (
	"strings"
	"testing"

	"agent-manager/internal/inferencecapability"
)

func TestAgentProfileValidatesNonLocalInferenceRequest(t *testing.T) {
	request := &inferencecapability.Request{
		Source: inferencecapability.SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
		Roles: []string{"browser.navigate"}, PrivacyClasses: []inferencecapability.PrivacyClass{inferencecapability.PrivacyConfidential},
		ConsentRef: "privacy-consent:grant_1", MaxSpendMicros: 250_000,
	}
	profile := AgentProfile{Name: "browser agent", RoleRef: "code.default", Features: FeatureFlags{InferenceCapability: request}}
	if err := profile.Validate(); err != nil {
		t.Fatalf("valid profile inference request rejected: %v", err)
	}

	profile.Features.InferenceCapability.MaxSpendMicros = 0
	if err := profile.Validate(); err == nil || !strings.Contains(err.Error(), "positive maximum spend") {
		t.Fatalf("invalid profile inference request error = %v", err)
	}
}

func TestFeatureFlagsCloneDetachesInferenceRequest(t *testing.T) {
	flags := FeatureFlags{InferenceCapability: &inferencecapability.Request{
		Source: inferencecapability.SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
		Roles: []string{"browser.navigate"}, PrivacyClasses: []inferencecapability.PrivacyClass{inferencecapability.PrivacyPublic},
		ConsentRef: "privacy-consent:grant_1", MaxSpendMicros: 10,
	}}
	clone := flags.Clone()
	clone.InferenceCapability.Roles[0] = "device.plan"
	clone.InferenceCapability.PrivacyClasses[0] = inferencecapability.PrivacySecret
	if flags.InferenceCapability.Roles[0] != "browser.navigate" || flags.InferenceCapability.PrivacyClasses[0] != inferencecapability.PrivacyPublic {
		t.Fatal("cloned feature flags share mutable inference policy")
	}
	if flags.IsZero() {
		t.Fatal("inference policy must make feature flags nonzero")
	}
}

func TestRunConfigApplyProfileCopiesInferenceRequest(t *testing.T) {
	profile := &AgentProfile{
		RoleRef: "code.default",
		Features: FeatureFlags{InferenceCapability: &inferencecapability.Request{
			Source: inferencecapability.SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
			Roles: []string{"browser.navigate"}, PrivacyClasses: []inferencecapability.PrivacyClass{inferencecapability.PrivacyPublic},
			ConsentRef: "privacy-consent:grant_1", MaxSpendMicros: 10,
		}},
	}
	config := DefaultRunConfig()
	config.ApplyProfile(profile)
	if config.Features.InferenceCapability == nil {
		t.Fatal("ApplyProfile omitted the inference policy request")
	}
	profile.Features.InferenceCapability.Roles[0] = "mutated.role"
	if config.Features.InferenceCapability.Roles[0] != "browser.navigate" {
		t.Fatal("run config shares mutable inference request with its profile")
	}
}
