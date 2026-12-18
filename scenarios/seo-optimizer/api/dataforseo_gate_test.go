package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"seo-optimizer-api/internal/demand"
)

func TestDataForSEOStatusHandlerExposesUnavailableWithoutCredentials(t *testing.T) {
	previous := dataForSEOTrial
	defer func() { dataForSEOTrial = previous }()
	config := demand.DataForSEOTrialConfigFromEnv(func(string) string { return "" })
	dataForSEOTrial = demand.NewDataForSEOTrialGateway(config, nil, nil)
	recorder := httptest.NewRecorder()
	dataForSEOTrialStatusHandler(recorder, httptest.NewRequest(http.MethodGet, "/api/demand/dataforseo/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status endpoint returned %d", recorder.Code)
	}
	var status demand.DataForSEOTrialStatus
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Available || status.CredentialsReady || !strings.Contains(status.Reason, "disabled by default") {
		t.Fatalf("missing credentials should be clearly unavailable: %+v", status)
	}
}

func TestDataForSEORoutesFailClosedWhenGatewayIsAbsent(t *testing.T) {
	previous := dataForSEOTrial
	dataForSEOTrial = nil
	defer func() { dataForSEOTrial = previous }()

	statusRecorder := httptest.NewRecorder()
	dataForSEOTrialStatusHandler(statusRecorder, httptest.NewRequest(http.MethodGet, "/api/demand/dataforseo/status", nil))
	var status demand.DataForSEOTrialStatus
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Available || !strings.Contains(status.Reason, "unavailable") {
		t.Fatalf("absent gateway must expose a clear unavailable status: %+v", status)
	}

	mutationRecorder := httptest.NewRecorder()
	dataForSEOTasksHandler(mutationRecorder, httptest.NewRequest(http.MethodPost, "/api/demand/dataforseo/tasks", strings.NewReader(`{"target_line":"O3"}`)))
	if mutationRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("absent gateway must refuse task submission, got %d", mutationRecorder.Code)
	}
}

func TestDataForSEOProviderMutationsRejectCrossOrigin(t *testing.T) {
	called := false
	handler := requireSameOrigin(func(http.ResponseWriter, *http.Request) { called = true })
	req := httptest.NewRequest(http.MethodPost, "http://seo.local/api/demand/dataforseo/tasks", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	handler(recorder, req)
	if recorder.Code != http.StatusForbidden || called {
		t.Fatalf("cross-origin provider action was not rejected: code=%d called=%v", recorder.Code, called)
	}

	req = httptest.NewRequest(http.MethodPost, "http://seo.local/api/demand/dataforseo/tasks", strings.NewReader(`{}`))
	req.Header.Set("Origin", "http://seo.local")
	recorder = httptest.NewRecorder()
	handler(recorder, req)
	if recorder.Code != http.StatusOK || !called {
		t.Fatalf("same-origin operator action was rejected: code=%d called=%v", recorder.Code, called)
	}
}
