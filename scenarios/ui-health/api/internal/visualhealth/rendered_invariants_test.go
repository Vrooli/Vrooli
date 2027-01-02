package visualhealth

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

func TestRenderedInvariantProbeSelection(t *testing.T) {
	const rule = "viewport_360_no_horizontal_overflow"
	const pass = "rendered_invariant_" + rule + "_pass"
	const fail = "rendered_invariant_" + rule + "_fail"
	for _, tc := range []struct {
		name    string
		request any
		width   int
		want    []string
	}{
		{"passive desktop", false, 360, nil},
		{"measured width", rule, 360, []string{pass}},
		{"overflow", rule, 408, []string{fail}},
		{"missing measurement", rule, 0, []string{fail}},
		{"unknown rule", "unknown", 360, []string{"rendered_invariant_probe_fail"}},
		{"invalid rule", []string{rule}, 360, []string{"rendered_invariant_probe_fail"}},
		{"full probe requires all artifacts", true, 360, []string{
			"rendered_invariant_design_token_diff_confined_fail", "rendered_invariant_overlay_focus_restored_fail", pass,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(map[string]any{
				"renderedInvariantProbe": tc.request,
				"viewport":               map[string]int{"width": 360, "height": 740},
				"document":               map[string]int{"scrollWidth": tc.width},
			})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, code := range findingCodes(analyzeRenderedFixture(t, data)) {
				if strings.HasPrefix(code, "rendered_invariant_") {
					got = append(got, code)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("rendered verdicts = %v, want %v", got, tc.want)
			}
		})
	}
}

//go:embed testdata/rendered_invariants_pass.json
var renderedPassFixture []byte

//go:embed testdata/rendered_invariant_token_escape.json
var tokenEscapeFixture []byte

//go:embed testdata/rendered_invariant_focus_lost.json
var focusLostFixture []byte

//go:embed testdata/rendered_invariant_overflow.json
var overflowFixture []byte

func TestRenderedInvariantsUseCapturedPageEvidence(t *testing.T) {
	t.Run("clean rendered fixture emits three passes", func(t *testing.T) {
		findings := analyzeRenderedFixture(t, renderedPassFixture)
		want := map[string]bool{
			"rendered_invariant_design_token_diff_confined_pass":          false,
			"rendered_invariant_overlay_focus_restored_pass":              false,
			"rendered_invariant_viewport_360_no_horizontal_overflow_pass": false,
		}
		for _, finding := range findings {
			if _, exists := want[finding.GetCode()]; exists {
				want[finding.GetCode()] = true
			}
		}
		for code, seen := range want {
			if !seen {
				t.Errorf("rendered fixture omitted verdict %s: %v", code, findingCodes(findings))
			}
		}
	})

	for _, test := range []struct {
		name string
		data []byte
		code string
	}{
		{name: "token change escaped bound surface", data: tokenEscapeFixture, code: "rendered_invariant_design_token_diff_confined_fail"},
		{name: "overlay close lost focus", data: focusLostFixture, code: "rendered_invariant_overlay_focus_restored_fail"},
		{name: "360px page overflowed", data: overflowFixture, code: "rendered_invariant_viewport_360_no_horizontal_overflow_fail"},
	} {
		t.Run(test.name, func(t *testing.T) {
			findings := analyzeRenderedFixture(t, test.data)
			for _, finding := range findings {
				if finding.GetCode() == test.code {
					return
				}
			}
			t.Fatalf("rendered violation was not rejected: want %s, got %v", test.code, findingCodes(findings))
		})
	}
}

func findingCodes(findings []*visualpb.VisualFinding) []string {
	codes := make([]string, 0, len(findings))
	for _, finding := range findings {
		codes = append(codes, finding.GetCode())
	}
	return codes
}

func analyzeRenderedFixture(t *testing.T, data []byte) []*visualpb.VisualFinding {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	step := &visualpb.VisualStepArtifact{StepId: "rendered-fixture", LayoutJson: string(encoded)}
	findings, _ := analyzeLayout(step)
	return findings
}
