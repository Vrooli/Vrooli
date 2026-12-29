package settings

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTrustedIntegrationIDAllowlist(t *testing.T) {
	allowed := []string{"device-control", "secrets-manager", "ai-gateway", "web-search", "content-desk", "compute-manager", "vrooli-onboarding", "system-monitor", "vrooli-bridge", "document-manager"}
	for _, id := range allowed {
		got, ok := trustedIntegrationID(id)
		if !ok || got != id {
			t.Fatalf("%q: got %q, %v", id, got, ok)
		}
	}
	for _, id := range []string{"", "unknown", "../device-control", "device-control/health", "http://127.0.0.1"} {
		if got, ok := trustedIntegrationID(id); ok || got != "" {
			t.Fatalf("%q unexpectedly allowed as %q", id, got)
		}
	}
}

func TestIntegrationRejectsUnknownID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/settings/integration?id=unknown", nil)
	res := httptest.NewRecorder()
	integration(res, req)
	if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "Unknown integration") {
		t.Fatalf("unexpected response: %d %s", res.Code, res.Body)
	}
}

func TestReadHealthReadsHealthResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"status":"healthy","version":"1.2.3"}`))
	}))
	defer server.Close()
	var info struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err := readHealth(context.Background(), server.URL+"/health", &info); err != nil {
		t.Fatal(err)
	}
	if info.Status != "healthy" || info.Version != "1.2.3" {
		t.Fatalf("unexpected health %#v", info)
	}
}

func TestReadHealthRejectsUnavailableOwner(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	if err := readHealth(context.Background(), server.URL+"/health", &struct{}{}); err == nil || !strings.Contains(err.Error(), "owner unavailable") {
		t.Fatalf("expected owner unavailable, got %v", err)
	}
}
