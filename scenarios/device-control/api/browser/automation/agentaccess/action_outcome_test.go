package agentaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type actionStatusRecorder struct {
	bridgeNoopEvidence
	calls []string
}

func (r *actionStatusRecorder) RecordBrowserAction(_ context.Context, _ string, _ sessionpermission.Backend, _ string, kind, status string) error {
	r.calls = append(r.calls, kind+"/"+status)
	return nil
}

func TestBrowserActionDoesNotReportFailedStepAsCompleted(t *testing.T) {
	h := newPermissionParityHarness(t, "managed")
	defer h.close()
	evidence := &actionStatusRecorder{}
	h.broker.SetEvidenceRecorder(evidence)
	router := chi.NewRouter()
	handler := &HTTPHandler{Broker: h.broker}
	router.Post("/sessions/{sessionID}/task", handler.runHarnessTask)
	run := func(fail bool) *httptest.ResponseRecorder {
		h.failStep.Store(fail)
		request := httptest.NewRequest(http.MethodPost, "/sessions/"+h.info.SessionID+"/task", strings.NewReader(`{"operation":"click","selector":"button#submit"}`))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	failed := run(true)
	var rejection browserinteraction.Rejection
	if failed.Code != http.StatusUnprocessableEntity || json.Unmarshal(failed.Body.Bytes(), &rejection) != nil || rejection.Code != "BROWSER_ACTION_FAILED" || strings.Contains(failed.Body.String(), "private driver") || strings.Contains(failed.Body.String(), "sensitive test") {
		t.Fatalf("failed click was not safely rejected: HTTP %d %s", failed.Code, failed.Body)
	}
	if h.actions.Load() != 0 || h.dispatches.Load() != 1 || strings.Join(evidence.calls, ",") != "click/failed" {
		t.Fatalf("failure misreported or retried: %+v", evidence.calls)
	}
	trace, err := h.broker.Trace(h.ctx, h.info.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	last := trace.Events[len(trace.Events)-1]
	if last.Outcome == nil || last.Outcome.Success || last.Outcome.Failure != nil {
		t.Fatalf("trace must retain only failed status: %#v", last)
	}
	if ok := run(false); ok.Code != 200 || strings.Join(evidence.calls, ",") != "click/failed,click/completed" {
		t.Fatalf("normal action failed after recovery: HTTP %d %v", ok.Code, evidence.calls)
	}
}

func TestSequenceValidatesBeforeActingAndStopsOnFailure(t *testing.T) {
	h := newPermissionParityHarness(t, "managed")
	defer h.close()
	router := chi.NewRouter()
	router.Post("/sessions/{sessionID}/sequence", (&HTTPHandler{Broker: h.broker}).runHarnessSequence)
	run := func(tail string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/sessions/"+h.info.SessionID+"/sequence", strings.NewReader(`{"steps":[{"operation":"click","selector":"button#submit"},`+tail+`]}`))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	if w := run(`{"operation":"bogus"}`); w.Code != 400 || h.dispatches.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	const click = `{"operation":"click","selector":"button#submit"}`
	h.failStep.Store(true)
	w := run(click)
	var result PlanResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Completed || len(result.Steps) != 1 || result.Steps[0].Failure != "action_failed" || h.dispatches.Load() != 1 {
		t.Fatal(w.Code, w.Body)
	}
	h.failStep.Store(false)
	w = run(click)
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || !result.Completed || len(result.Steps) != 2 || h.dispatches.Load() != 3 {
		t.Fatal(w.Code, w.Body)
	}
}
