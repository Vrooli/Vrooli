package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The control plane rejects a start whose /health does not echo the identity it
// injected, so the handler must serve it.
func TestHealth_ServesTheLifecycleStartIdentity(t *testing.T) {
	t.Setenv("VROOLI_START_OPERATION_ID", "start-op-test")
	t.Setenv("VROOLI_BUILD_IDENTITY", "sha256:test-build")
	recorder := httptest.NewRecorder()
	healthHandler(true)(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	var body struct {
		Status          string `json:"status"`
		StartOperation  string `json:"start_operation_id"`
		BuildIdentity   string `json:"build_identity"`
		FunctionalState *struct {
			Healthy bool `json:"healthy"`
		} `json:"functional"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || body.Status != "healthy" || body.StartOperation != "start-op-test" || body.BuildIdentity != "sha256:test-build" || body.FunctionalState == nil || !body.FunctionalState.Healthy {
		t.Fatalf("health = %v", body)
	}
}

func TestHealthDegradesWhenOptionalOAuthStorageIsUnavailable(t *testing.T) {
	recorder := httptest.NewRecorder()
	healthHandler(false)(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	var body struct {
		Status     string `json:"status"`
		Readiness  bool   `json:"readiness"`
		Functional *struct {
			Healthy bool   `json:"healthy"`
			Reason  string `json:"reason"`
		} `json:"functional"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || body.Status != "degraded" || !body.Readiness || body.Functional == nil || body.Functional.Healthy || body.Functional.Reason != "Google OAuth attempt storage is unavailable" {
		t.Fatalf("health = status %d, body %+v", recorder.Code, body)
	}
}
