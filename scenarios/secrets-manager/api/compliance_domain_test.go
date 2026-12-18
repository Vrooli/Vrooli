package main

import (
	"reflect"
	"testing"
	"time"
)

func TestComplianceProjectionPreservesScoreAndScanEvidence(t *testing.T) {
	generated := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	metrics := calculateComplianceMetrics(
		&CredentialCoverageStatus{ConfiguredResources: 2, TotalResources: 4},
		&SecurityScanResult{
			RiskScore: 30, GeneratedAt: generated,
			ScanMetrics:       ScanMetrics{ScanErrors: []string{"resource root unavailable"}},
			ComponentsSummary: ComponentScanSummary{TotalComponents: 5, ConfiguredCount: 1},
			Vulnerabilities: []SecurityVulnerability{
				{Severity: "critical"}, {Severity: "high"}, {Severity: "high"}, {Severity: "low"},
			},
		},
	)
	response := buildComplianceResponse(metrics,
		&CredentialCoverageStatus{ConfiguredResources: 2, TotalResources: 4},
		&SecurityScanResult{RiskScore: 30, GeneratedAt: generated,
			ScanMetrics:       ScanMetrics{ScanErrors: []string{"resource root unavailable"}},
			ComponentsSummary: ComponentScanSummary{TotalComponents: 5, ConfiguredCount: 1},
			Vulnerabilities:   []SecurityVulnerability{{Severity: "critical"}, {Severity: "high"}, {Severity: "high"}, {Severity: "low"}},
		})
	if response["remediation_progress"] != metrics || response["overall_score"] != 60 ||
		response["total_vulnerabilities"] != 4 || response["total_components"] != 5 {
		t.Fatalf("unexpected compliance projection: %+v", response)
	}
	want := map[string]int{"critical": 1, "high": 2, "medium": 0, "low": 1}
	if !reflect.DeepEqual(response["vulnerability_summary"], want) {
		t.Fatalf("severity counts = %v, want %v", response["vulnerability_summary"], want)
	}
}
