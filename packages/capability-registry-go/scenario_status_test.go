package capabilityregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScenarioStatusCheckerUsesHealthHTTPAndBoundsRequest(t *testing.T) {
	seen := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = true
		if r.URL.Path != "/health" || r.Method != http.MethodGet {
			t.Errorf("request = %s %s, want GET /health", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	checker := ScenarioStatusChecker{Scenario: "example", Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	status, _ := checker.Check(context.Background())
	if status != StatusAvailable || !seen {
		t.Fatalf("Check() = %q, request seen = %v", status, seen)
	}
}

func TestScenarioStatusCheckerDoesNotFollowRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) }))
	defer server.Close()
	checker := ScenarioStatusChecker{Scenario: "example", Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	status, _ := checker.Check(context.Background())
	if status != StatusUnavailable {
		t.Fatalf("redirect status = %q, want unavailable", status)
	}
}

func TestScenarioStatusCheckerReturnsUnknownWithoutDeploymentResolver(t *testing.T) {
	status, _ := (ScenarioStatusChecker{Scenario: "example"}).Check(context.Background())
	if status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", status)
	}
}

func TestResourceStatusCheckerDoesNotAssumeLocalCLIAvailability(t *testing.T) {
	status, message := (ResourceStatusChecker{Resource: "android-sdk"}).Check(context.Background())
	if status != StatusUnknown {
		t.Fatalf("status = %q, want unknown", status)
	}
	if message == "" {
		t.Fatal("unknown resource status must explain missing endpoint configuration")
	}
}
