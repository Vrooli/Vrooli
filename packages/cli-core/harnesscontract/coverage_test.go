package harnesscontract

import "testing"

func TestTransportCoverageReportsMissingAndUnmodeled(t *testing.T) {
	contract := mustLoad(t)
	message := operationForTest(contract, "message")
	if message == nil {
		t.Fatal("message operation missing")
	}
	spec := map[string][]string{
		"/api/session/{sessionID}/prompt":  {"post"},
		"/api/session/{sessionID}/mystery": {"post"},
		"/api/session":                     {"get"},
	}
	coverage := contract.TransportCoverage(spec)
	if coverage.Pass || len(coverage.Missing) == 0 {
		t.Fatalf("expected missing bindings: %+v", coverage)
	}
	foundMystery := false
	for _, operation := range coverage.Unmodeled {
		if operation.Path == "/api/session/{sessionID}/mystery" && operation.Method == "POST" {
			foundMystery = true
		}
	}
	if !foundMystery {
		t.Fatalf("unmodeled mystery endpoint missing: %+v", coverage.Unmodeled)
	}
	if coverage.UnmodeledReadOnly == 0 {
		t.Fatalf("GET endpoint should count as read-only: %+v", coverage)
	}
}

func TestTransportCoverageHonorsDeclaredExclusions(t *testing.T) {
	contract := mustLoad(t)
	spec := map[string][]string{
		"/api/session/{sessionID}/form": {"post"},
	}
	coverage := contract.TransportCoverage(spec)
	if len(coverage.Excluded) != 1 || coverage.Excluded[0].Path != "/api/session/{sessionID}/form" {
		t.Fatalf("excluded = %+v", coverage.Excluded)
	}
	for _, operation := range coverage.Unmodeled {
		if operation.Path == "/api/session/{sessionID}/form" {
			t.Fatalf("excluded endpoint still reported unmodeled: %+v", coverage.Unmodeled)
		}
	}
}

func TestTransportCoveragePassesWhenEveryBindingExists(t *testing.T) {
	contract := mustLoad(t)
	spec := map[string][]string{}
	for _, operation := range contract.Controls.Operations {
		if !operation.Transport.Supported {
			continue
		}
		spec[operation.Transport.Path] = append(spec[operation.Transport.Path], operation.Transport.Method)
		if operation.Transport.CreateSession {
			spec[operation.Transport.CreatePath] = append(spec[operation.Transport.CreatePath], "POST")
		}
	}
	coverage := contract.TransportCoverage(spec)
	if !coverage.Pass || len(coverage.Missing) != 0 {
		t.Fatalf("coverage = %+v", coverage)
	}
}
