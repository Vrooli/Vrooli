package inspection

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPangramRecovery(t *testing.T) {
	stage := "STAGE_RUNNING"
	calls := 0
	p := Pangram{APIKey: "test-key", Client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.String() != pangramBaseURL+"/task/task-123" || r.Body != nil {
			t.Fatalf("unexpected provider request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"stage":"` + stage + `","headline":"Result"}`)), Header: make(http.Header)}, nil
	})}}
	mux := http.NewServeMux()
	RegisterConfigured(mux, Config{Detectors: []Detector{p}})
	for _, tc := range []struct{ stage, status string }{{"STAGE_RUNNING", "pending"}, {"STAGE_SUCCESS", "complete"}, {"STAGE_FAILED", "error"}} {
		stage = tc.stage
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/inspection/pangram/task", strings.NewReader(`{"taskId":"task-123"}`)))
		var result DetectorResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != tc.status || result.TaskID != "task-123" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
		}
	}
	for _, body := range []string{`{"taskId":"../models"}`, `{"taskId":"task-123","text":"private"}`, `{"taskId":"task-123"}{}`} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/inspection/pangram/task", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("expected rejection: %s: %d", body, w.Code)
		}
	}
	if calls != 3 {
		t.Fatalf("unexpected provider calls: %d", calls)
	}
}

func TestPangramRejectsMalformedCompletedResults(t *testing.T) {
	for _, body := range []string{`{"stage":"STAGE_SUCCESS"}`, `{"stage":"STAGE_SUCCESS","fraction_ai":2}`, `{}`} {
		p := Pangram{APIKey: "test", Client: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})}}
		if got := p.PollTask(context.Background(), "task-1"); got.Status != "error" || got.TaskID != "task-1" {
			t.Fatalf("invalid result was treated as successful: %s: %+v", body, got)
		}
	}
}

func TestPangramRecoveryUnavailable(t *testing.T) {
	mux := http.NewServeMux()
	RegisterConfigured(mux, Config{Detectors: []Detector{Pangram{}}})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/inspection/pangram/task", strings.NewReader(`{"taskId":"task-123"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"unavailable"`) {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
}
