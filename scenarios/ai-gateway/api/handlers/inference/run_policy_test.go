package inference

import (
	"net/http"
	"testing"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestRunInferencePolicyAdmitsOnlyExactRoleSourceConsentPrivacyAndBudget(t *testing.T) {
	resolved := ResolvedRunInferencePolicy{
		RunID: "run-1", Role: "browser.navigate", Owner: "human-1", Authority: "human-reviewed-operation-grant", GrantID: "grant-1", Approver: "human-1",
		Policy: RunInferencePolicy{
			Source: "own-key", ProviderAccountRef: "provider-account:openrouter-main",
			Roles: []string{"browser.navigate"}, PrivacyClasses: []string{"public"},
			ConsentRef: "privacy-consent:grant-1", MaxSpendMicros: 100_000,
		},
	}
	request := &inferencev1.RunRequest{
		Role: "browser.navigate", Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY,
		RootOperationId: "12345678-1234-4234-9234-123456789abc",
		PrivacyClass:    sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
		SpendLimit:      &inferencev1.SpendLimit{MaxCostMicros: 50_000, FundingRoute: "byok"},
	}
	headers := make(http.Header)
	headers.Set("X-Vrooli-AI-Source", "own-key")
	headers.Set(PrivacyConsentReferenceHeader, "privacy-consent:grant-1")
	if err := validateRunInferencePolicy(resolved, request, headers); err != nil {
		t.Fatalf("valid run policy rejected: %v", err)
	}

	request.Role = "device.act"
	if err := validateRunInferencePolicy(resolved, request, headers); err == nil {
		t.Fatal("role outside the run policy was accepted")
	}
	request.Role = "browser.navigate"
	request.SpendLimit.MaxCostMicros = 100_001
	if err := validateRunInferencePolicy(resolved, request, headers); err == nil {
		t.Fatal("spend above the run ceiling was accepted")
	}
	request.SpendLimit.MaxCostMicros = 50_000
	headers.Set(PrivacyConsentReferenceHeader, "privacy-consent:another-grant")
	if err := validateRunInferencePolicy(resolved, request, headers); err == nil {
		t.Fatal("consent reference outside the run policy was accepted")
	}
}
