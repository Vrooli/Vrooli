package imagetools

import (
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"testing"
)

func TestDrawingRequiresConsentAndBoundsEachSubmission(t *testing.T) {
	for _, c := range []struct {
		allow         bool
		policy, model string
		paid          bool
		want          string
	}{
		{false, "", "", false, ""},
		{false, "cloud_allowed", "", false, ""},
		{true, "local_only", "local-model", false, "local-model"},
		{true, "cloud_allowed", "", true, "openrouter-image"},
		{true, "", "chosen-model", true, "chosen-model"},
	} {
		p := &sharedv1.AIParams{AllowByok: c.allow, FallbackPolicy: c.policy, OpenrouterRole: "concept", ModelOverride: c.model}
		if configureDrawing(p) != c.paid || p.AllowByok != c.paid || p.ModelOverride != c.want || p.MaxCostUsd == nil {
			t.Fatalf("route for %+v: %s", c, p)
		}
		if c.paid {
			if p.GetMaxCostUsd() != 0.25 {
				t.Fatalf("paid cap %s", p)
			}
		} else if p.GetMaxCostUsd() != 0 || p.FallbackPolicy != "local_only" || p.OpenrouterRole != "" {
			t.Fatalf("unsafe local request %s", p)
		}
	}
}
