package orchestrator

import (
	"fmt"
	"testing"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
)

func TestRuntimeCaptureSummaryBoundsAndDeduplicatesProvenance(t *testing.T) {
	find := &architecturev1.ArchitectureFinding{}
	add := func(payload string) {
		find.Evidence = append(find.Evidence, &architecturev1.Evidence{
			Kind: "ui_health_runtime_capture.v1", Payload: []byte(payload),
			Locator: "http://private.example/?secret=raw",
		})
	}
	add(`{"executionId":"private.example","profile":"mobile","requestedWidth":390,"requestedHeight":844}`)
	add(`{"profile":"user-named private route","requestedWidth":390,"requestedHeight":844}`)
	for i := 0; i <= maxRuntimeCaptures; i++ {
		payload := fmt.Sprintf(`{"executionId":"78fffc0f-a6c4-4f46-9f0e-%012d","profile":"mobile","requestedWidth":390,"requestedHeight":844,"observedWidth":390,"observedHeight":844}`, i)
		add(payload)
		add(payload)
	}
	summary, truncated := runtimeCaptureSummary([]*architecturev1.ArchitectureFinding{find})
	if !truncated || len(summary) != maxRuntimeCaptures {
		t.Fatalf("summary length=%d truncated=%v", len(summary), truncated)
	}
	for i, capture := range summary {
		if got, want := capture.GetExecutionId(), fmt.Sprintf("78fffc0f-a6c4-4f46-9f0e-%012d", i); got != want {
			t.Fatalf("projection row %d = %q, want %q", i, got, want)
		}
	}
}

func TestRuntimeCaptureSummaryAssociatesCodesWithTheirCapture(t *testing.T) {
	finding := func(code, profile, id string) *architecturev1.ArchitectureFinding {
		return &architecturev1.ArchitectureFinding{
			Code: code,
			Evidence: []*architecturev1.Evidence{{
				Kind:    "ui_health_runtime_capture.v1",
				Payload: []byte(fmt.Sprintf(`{"executionId":%q,"profile":%q,"requestedWidth":390,"requestedHeight":844}`, id, profile)),
			}},
		}
	}
	const mobile = "37fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1"
	const desktop = "78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1"
	findings := []*architecturev1.ArchitectureFinding{
		finding("visual_pixel_blank", "mobile", mobile),
		finding("visual_pixel_blank", "mobile", mobile),
		finding("visual_dom_blank", "desktop", desktop),
		finding("https://user:secret@private.example", "desktop", desktop),
		finding("runtime_evidence_incomplete", "mobile", ""),
	}
	for i := 0; i < maxCaptureFindingCodes; i++ {
		findings = append(findings, finding(fmt.Sprintf("visual_issue_%d", i), "mobile", mobile))
	}
	summary, truncated := runtimeCaptureSummary(findings)
	if truncated || len(summary) != 3 {
		t.Fatalf("runtime capture count=%d truncated=%v", len(summary), truncated)
	}
	if codes := summary[0].GetFindingCodes(); len(codes) != maxCaptureFindingCodes || codes[0] != "visual_pixel_blank" || !summary[0].GetFindingCodesTruncated() {
		t.Fatalf("mobile finding codes = %v, truncated=%v", codes, summary[0].GetFindingCodesTruncated())
	}
	if codes := summary[1].GetFindingCodes(); len(codes) != 1 || codes[0] != "visual_dom_blank" {
		t.Fatalf("desktop finding codes = %v", codes)
	}
	if codes := summary[2].GetFindingCodes(); len(codes) != 0 {
		t.Fatalf("unanchored capture has attributed finding codes: %v", codes)
	}
}
