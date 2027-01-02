package runs

import (
	"strings"
	"testing"

	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

func TestGetRunFindingsReportLabelsHistoricalStanding(t *testing.T) {
	report := getRunFindingsReport(nil, &runspb.GetRunFindingsResponse{
		Target: "demo",
		RunId:  "historical",
		Phases: []*runspb.RunFindingsPhase{{
			Name: "ui-health",
			MaturityStanding: &runspb.PhaseMaturityStanding{
				Provider: "ui-health",
				Phase:    "ui-health",
			},
		}},
	})
	joined := strings.Join(report.Results, "\n")
	if !strings.Contains(joined, "historical maturity standing (not canonical v1)") {
		t.Fatalf("historical findings artifact was silently dropped: %q", joined)
	}
	if strings.Contains(joined, "No phase declared a maturity standing") {
		t.Fatalf("historical evidence must not be reported as absent: %q", joined)
	}
}

func TestGetRunFindingsLinksRetainedEvidenceWithoutRerunningValidation(t *testing.T) {
	report := getRunFindingsReport(nil, &runspb.GetRunFindingsResponse{Target: "demo", RunId: "native-run"})
	if len(report.RetrievalHints) != 1 || report.RetrievalHints[0] != `test-genie runs artifacts "demo" "native-run" --kinds findings.report` {
		t.Fatalf("missing original-run artifact retrieval: %v", report.RetrievalHints)
	}
	if !strings.Contains(strings.Join(report.Summary, "\n"), "missing historical native evidence remains unknown") {
		t.Fatal("summary must retain evidence limits")
	}
}

func TestRunFindingsShowsRuntimeEvidenceAndItsLimits(t *testing.T) {
	const execution = "78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1"
	report := getRunFindingsReport(nil, &runspb.GetRunFindingsResponse{
		Target: "demo", RunId: "current",
		Phases: []*runspb.RunFindingsPhase{{
			Name: "experience", CacheSourceRunId: "prior", RuntimeCapturesTruncated: true,
			RuntimeCaptures: []*runspb.RuntimeCaptureObservation{
				{ExecutionId: execution, ViewportProfile: "desktop", RequestedWidth: 1440, RequestedHeight: 900, ObservedWidth: 1366, ObservedHeight: 768, FindingCodes: []string{"visual_pixel_blank"}, FindingCodesTruncated: true},
				{ViewportProfile: "mobile", RequestedWidth: 390, RequestedHeight: 844},
			},
		}},
	})
	if !strings.Contains(strings.Join(report.RetrievalHints, "\n"), `device-control browser executions timeline "`+execution+`"`) {
		t.Fatalf("the retained execution read is missing: %v", report.RetrievalHints)
	}
	text := strings.Join(report.Results, "\n")
	for _, want := range []string{"reused from prior", "requested 1440 × 900, observed 1366 × 768", execution, "observed viewport unavailable", "browser execution unavailable", "Findings: visual_pixel_blank (more in the findings artifact)", "Additional capture evidence"} {
		if !strings.Contains(text, want) {
			t.Fatalf("report omitted %q: %s", want, text)
		}
	}
}
