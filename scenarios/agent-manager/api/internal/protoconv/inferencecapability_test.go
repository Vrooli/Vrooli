package protoconv

import (
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/inferencecapability"
)

func TestValidateProfileFeatureCapabilitiesChecksInferenceRequest(t *testing.T) {
	valid := &inferencecapability.Request{
		Source: inferencecapability.SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
		Roles: []string{"browser.navigate"}, PrivacyClasses: []inferencecapability.PrivacyClass{inferencecapability.PrivacyConfidential},
		ConsentRef: "privacy-consent:grant_1", MaxSpendMicros: 100_000,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("fixture request invalid: %v", err)
	}
	flags := FeatureFlagsToProto(domain.FeatureFlags{InferenceCapability: valid})
	message := flags.GetInferenceCapability()
	if err := ValidateProfileFeatureCapabilities(flags); err != nil {
		t.Fatalf("valid inference request rejected: %v", err)
	}

	message.Source = "local"
	if err := ValidateProfileFeatureCapabilities(flags); err == nil {
		t.Fatal("local source request should be rejected; local is the no-grant default")
	}
}
