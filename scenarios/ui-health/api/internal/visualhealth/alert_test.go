package visualhealth

import (
	"google.golang.org/protobuf/encoding/protojson"
	"os"
	"strings"
	"testing"
	"ui-health/internal/visualhealth/pixel"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

func TestOffscreenAlert(t *testing.T) {
	// A scrollable settings sheet does not bring a newly rendered sign-in
	// failure into view. A noninteractive alert must be checked independently.
	const outside = `{"selector":"#account-error","role":"alert","text":"private fixture","inScrollContainer":true,"rect":{"x":20,"y":896,"width":350,"height":72}}`
	const viewport = `{"viewport":{"width":390,"height":844},"elements":[`
	for _, tc := range []struct {
		name    string
		element string
		want    bool
	}{
		{"below fold", outside, true},
		{"exactly below", strings.Replace(outside, "896", "844", 1), true},
		{"above fold", strings.Replace(outside, "896", "-80", 1), true},
		{"inline recovery", strings.Replace(outside, "896", "126", 1), false},
		{"partially visible", strings.Replace(outside, "896", "820", 1), false},
		{"empty live region", strings.Replace(outside, "private fixture", "", 1), false},
		{"screen reader only", strings.Replace(outside, "350", "1", 1), false},
		{"hidden", strings.Replace(outside, `"role"`, `"display":"none","role"`, 1), false},
		{"ordinary status", strings.Replace(outside, "alert", "status", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := &pb.VisualStepArtifact{StepId: "account", LayoutJson: viewport + tc.element + "]}"}
			findings, _ := analyzeLayout(step)
			count := 0
			for _, f := range findings {
				if f.Code != "visual_offscreen_alert" {
					continue
				}
				count++
				if f.Location != "#account-error" || f.Severity != severityError || strings.Contains(f.String(), "private fixture") {
					t.Errorf("unexpected alert finding: %v", f)
				}
			}
			if count > 1 || (count == 1) != tc.want {
				t.Fatalf("got %d offscreen alerts, want present=%v", count, tc.want)
			}
		})
	}
}

func TestOffscreenAlertVerdict(t *testing.T) {
	raw, err := os.ReadFile("testdata/offscreen-alert.json")
	if err != nil {
		t.Fatal(err)
	}
	req := new(pb.AnalyzeArtifactsRequest)
	if err := protojson.Unmarshal(raw, req); err != nil {
		t.Fatal(err)
	}
	result := NewAnalyzer(pixel.DefaultThresholds()).Analyze(req)
	if result.Verdict != "failed" {
		t.Fatalf("alert should fail the run: %v", result)
	}
	for _, f := range result.Steps[0].Findings {
		if f.Code == "visual_offscreen_alert" {
			return
		}
	}
	t.Fatal("missing offscreen alert finding")
}
