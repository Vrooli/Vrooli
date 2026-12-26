package inference

import (
	"strings"
	"testing"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func TestGenericSpendLimitRequiresRunBoundBYOK(t *testing.T) {
	request := ProviderRequest{
		Role: "browser.navigate", Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY,
		RootOperationID: "123e4567-e89b-42d3-a456-426614174000", MaxOutputTokens: 100,
		SpendLimit: &inferencev1.SpendLimit{
			MaxCostMicros:    25_000,
			OperationId:      "123e4567-e89b-42d3-a456-426614174000",
			InputFingerprint: strings.Repeat("a", 64),
			FundingRoute:     "byok",
		},
	}
	if err := validateSpendLimit(request, false); err == nil {
		t.Fatal("generic caller-supplied spend limit was accepted")
	}
	if err := validateSpendLimit(request, true); err != nil {
		t.Fatalf("run-bound BYOK spend limit was rejected: %v", err)
	}
	request.SpendLimit.FundingRoute = "vrooli_credits"
	if err := validateSpendLimit(request, true); err == nil {
		t.Fatal("BYOK run accepted another funding route")
	}
}
