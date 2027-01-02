package safety

import (
	"strings"
	"testing"
)

// The route-locality rule: local OSS use stays unrestricted, but a request whose
// route leaves this machine needs a consent affirmation on every tier: a high-weight
// identity-altering one always, a low-weight one (caption, tags, boxes, colourise)
// because the image itself is sent.
func TestConsentForRouteLocality(t *testing.T) {
	cases := []struct {
		name     string
		policy   Policy
		weight   Weight
		tier     string
		required bool
		basis    string
	}{
		{"local run on the local tier is unrestricted", PolicyFor(TierLocal), WeightHigh, "local-gpu", false, ""},
		{"local CPU run is unrestricted", PolicyFor(TierLocal), WeightHigh, "local-cpu", false, ""},
		{"cloud route on the local tier needs consent", PolicyFor(TierLocal), WeightHigh, "byok-cloud", true, ConsentBasisRoute},
		{"an unknown route tier leaves the machine until proven local", PolicyFor(TierLocal), WeightHigh, "somewhere-else", true, ConsentBasisRoute},
		{"an unresolved tier fails closed", PolicyFor(TierLocal), WeightHigh, "", true, ConsentBasisRoute},
		{"low weight asks only when the image leaves the machine", PolicyFor(TierLocal), WeightLow, "byok-cloud", true, ConsentBasisRoute},
		{"a model the gateway serves on this machine stays local", PolicyFor(TierLocal), WeightHigh, "gateway-local", false, ""},
		{"low weight never asks for a local run", PolicyFor(TierLocal), WeightLow, "local-cpu", false, ""},
		{"low weight on the public tier asks only for the route, not the tier", PolicyFor(TierPublic), WeightLow, "local-gpu", false, ""},
		{"no weight never asks", PolicyFor(TierLocal), WeightNone, "byok-cloud", false, ""},
		{"public tier asks for a local run too", PolicyFor(TierPublic), WeightHigh, "local-gpu", true, ConsentBasisTier},
		{"public tier names the tier rule on a cloud route", PolicyFor(TierPublic), WeightHigh, "byok-cloud", true, ConsentBasisTier},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.policy.Requirement(tc.weight, "face_swap", tc.tier)
			if got.Required != tc.required || got.Basis != tc.basis {
				t.Fatalf("ConsentFor = required %v basis %q, want %v %q (%+v)", got.Required, got.Basis, tc.required, tc.basis, got)
			}
			if got.Required && got.Reason == "" {
				t.Error("a required consent must explain itself")
			}
		})
	}
}

func TestEvaluateRouteRefusesCloudWithoutConsentAndAdmitsWithIt(t *testing.T) {
	p := PolicyFor(TierLocal)
	refused := p.Requirement(WeightHigh, "face_swap", "byok-cloud").Preview(t.Context(), false)
	if refused.Allowed {
		t.Fatal("a cloud face swap without consent must be refused on the local tier")
	}
	for _, want := range []string{"outside this machine", "face_swap"} {
		if !strings.Contains(refused.Reason, want) {
			t.Errorf("reason %q lacks %q", refused.Reason, want)
		}
	}
	for _, want := range []string{"consent_affirmed=true", "--consent", "local"} {
		if !strings.Contains(refused.RecoveryHint, want) {
			t.Errorf("recovery hint %q lacks %q", refused.RecoveryHint, want)
		}
	}
	admitted := p.Requirement(WeightHigh, "face_swap", "byok-cloud").Preview(t.Context(), true)
	if !admitted.Allowed {
		t.Fatalf("an affirmed cloud request must be admitted and audited, got %+v", admitted)
	}
	local := p.Requirement(WeightHigh, "face_swap", "local-gpu").Preview(t.Context(), false)
	if !local.Allowed {
		t.Fatalf("a local run needs no affirmation and records nothing, got %+v", local)
	}
}

func TestIdentityAlteringOperationsAreHighWeight(t *testing.T) {
	for _, op := range []string{"face_swap", "garment_replace", "edit_instruct", "inpaint", "outpaint", "image_to_image", "object_removal", "background_replace"} {
		if got := OpWeight(op); got != WeightHigh {
			t.Errorf("OpWeight(%q) = %q, want high", op, got)
		}
	}
}
