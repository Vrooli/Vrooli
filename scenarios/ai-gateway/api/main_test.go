package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	internalrouting "ai-gateway/internal/routing"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	writeDeadline time.Time
}

func TestHostedSpeechDeadlineFollowsOptInWorkBudget(t *testing.T) {
	const workBudget = 3 * time.Minute
	for _, budget := range []time.Duration{0, workBudget} {
		var workDeadline time.Time
		handler := buildRootHandler(nil, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			workDeadline, _ = r.Context().Deadline()
			w.WriteHeader(http.StatusNoContent)
		}), budget)
		response := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, internalrouting.PrivateBatchSpeechPath, nil))
		if response.Code != http.StatusNoContent {
			t.Fatalf("budget=%v status=%d", budget, response.Code)
		}
		if budget == 0 {
			if !workDeadline.IsZero() || !response.writeDeadline.IsZero() {
				t.Fatalf("unconfigured route got work=%v write=%v", workDeadline, response.writeDeadline)
			}
		} else if time.Until(workDeadline) <= 2*time.Minute || !response.writeDeadline.After(workDeadline) {
			t.Fatalf("hosted speech work=%v write=%v", workDeadline, response.writeDeadline)
		}
	}
}

func (r *deadlineRecorder) SetWriteDeadline(at time.Time) error {
	r.writeDeadline = at
	return nil
}

func TestRunGetsBoundedWorkAndResponseDeadlines(t *testing.T) {
	var workDeadline time.Time
	handler := buildRootHandler(nil, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workDeadline, _ = r.Context().Deadline()
		w.WriteHeader(http.StatusNoContent)
	}), 0)

	response := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, inferenceconnect.InferenceServiceRunProcedure, nil))
	if response.Code != http.StatusNoContent || time.Until(workDeadline) <= 2*time.Minute ||
		!response.writeDeadline.After(workDeadline) {
		t.Fatalf("Run status=%d work deadline=%v write deadline=%v", response.Code, workDeadline, response.writeDeadline)
	}

	response = &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusNoContent || !workDeadline.IsZero() || !response.writeDeadline.IsZero() {
		t.Fatalf("ordinary route status=%d work deadline=%v write deadline=%v", response.Code, workDeadline, response.writeDeadline)
	}
}
