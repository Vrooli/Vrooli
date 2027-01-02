package steps

import (
	"context"
	"encoding/json"
	"testing"
)

func TestRenderLikenessOnlyReachesTheChosenStep(t *testing.T) {
	target := Planned{Step: Step{ID: "group", Tool: "face_swap", Params: map[string]any{"target_point": "0.8,0.3"}}}
	other := target
	other.ID = "other"
	approved := context.WithValue(t.Context(), likenessKey{}, target.ID)
	for _, tc := range []struct {
		ctx  context.Context
		step Planned
		want bool
	}{
		{approved, target, true}, {approved, other, false}, {t.Context(), target, false},
	} {
		raw, err := submissionParams(tc.ctx, tc.step)
		var values map[string]any
		if err != nil || json.Unmarshal(raw, &values) != nil || (values["consent_affirmed"] == true) != tc.want || values["target_point"] != "0.8,0.3" {
			t.Fatalf("submission %s, err %v", raw, err)
		}
	}
	if _, saved := target.Params["consent_affirmed"]; saved {
		t.Fatal("permission leaked into saved parameters")
	}
}

func TestConsentNeedsRevisionAndMatchingLikenessStep(t *testing.T) {
	e, _, stop := fixture(t, t.TempDir())
	defer stop()
	e.Photos = sharedSource(upload(t, e, false))
	p, err := e.Edit(t.Context(), "", Input{PhotoID: "sample", Steps: []Step{{ID: "sharp", Tool: "deblur", Model: "synthetic"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{{"", "sharp"}, {p.Revision, "sharp"}, {p.Revision, "unknown"}} {
		if _, err = e.RenderWithConsent(t.Context(), p.ID, tc[0], true, tc[1]); err != ErrApproval {
			t.Fatalf("expected revision-specific permission rejection for %q: %v", tc, err)
		}
	}
}
