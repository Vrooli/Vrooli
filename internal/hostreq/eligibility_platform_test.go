package hostreq

import (
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

func TestEvaluateEligibilityRefusesUnsupportedPlatformAndRecoversWithoutLosingConfig(t *testing.T) {
	requirement := hostreqspec.ResolvedRequirement{
		Name:      "display-guard",
		Kind:      hostreqspec.KindSafeguard,
		Required:  true,
		Bundling:  hostreqspec.BundlingVendorable,
		Platforms: []string{"darwin"},
		Config:    map[string]any{"display": "external"},
	}

	unsupported := EvaluateEligibility(requirement, TierDesktop, "linux", "amd64", true, true)
	if unsupported.Verdict != EligibilityIneligible {
		t.Fatalf("unsupported Linux target verdict = %q, want %q", unsupported.Verdict, EligibilityIneligible)
	}
	if !strings.Contains(unsupported.Reason, "supports platforms darwin") || !strings.Contains(unsupported.Reason, `target platform is "linux"`) {
		t.Fatalf("unsupported Linux target reason = %q", unsupported.Reason)
	}

	recovered := EvaluateEligibility(requirement, TierDesktop, "macos", "arm64", true, true)
	if recovered.Verdict != EligibilityEligible {
		t.Fatalf("supported macOS target verdict = %q, want %q (%s)", recovered.Verdict, EligibilityEligible, recovered.Reason)
	}
	if got, ok := requirement.ConfigString("display"); !ok || got != "external" {
		t.Fatalf("saved safeguard config after target transition = %q, %v; want external, true", got, ok)
	}
}
