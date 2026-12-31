package validation

import (
	"strings"
	"testing"

	bscan "brand-manager/internal/validation"
)

func TestNativeEvidencePreservesIssueListAndRejectsInvalidEvidence(t *testing.T) {
	evidence := map[string]any{"targetIssues": []string{"missing icon"}}
	scan := &bscan.ScanResult{Scenario: "books", Findings: []bscan.Finding{{RuleID: "icon", Evidence: evidence}}}
	detail, err := scanToProto(scan)
	if err != nil {
		t.Fatal(err)
	}
	values := detail.Findings[0].Evidence.Fields["targetIssues"].GetListValue().GetValues()
	if len(values) != 1 || values[0].GetStringValue() != "missing icon" {
		t.Fatalf("issues %v", values)
	}
	evidence["unsupported"] = make(chan int)
	if _, err := scanToProto(scan); err == nil || !strings.Contains(err.Error(), "icon") {
		t.Fatalf("expected rule-specific encoding error, got %v", err)
	}
}

func TestNativeSummaryDistinguishesPartialCoverageFromClear(t *testing.T) {
	for _, tc := range []struct {
		name     string
		skipped  map[string]string
		findings []bscan.Finding
		status   string
		checked  int32
	}{
		{"all clear", nil, nil, "passed", 5},
		{"unlinked", map[string]string{"ver": "Not linked"}, nil, "partial", 4},
		{"warning and skip", map[string]string{"tab": "Waits for an icon"}, []bscan.Finding{{RuleID: "icon", Severity: bscan.SeverityWarning}}, "issues_found", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scan, err := scanToProto(&bscan.ScanResult{Scenario: "books", Skipped: tc.skipped, Findings: tc.findings})
			if err != nil {
				t.Fatal(err)
			}
			if scan.Status != tc.status || scan.Summary.Checked != tc.checked || scan.Summary.Skipped != 5-tc.checked || int(scan.Summary.Warnings) != len(tc.findings) {
				t.Fatalf("status=%s summary=%v", scan.Status, scan.Summary)
			}
		})
	}
}
