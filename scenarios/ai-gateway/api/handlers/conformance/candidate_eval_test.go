package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	internalconformance "ai-gateway/internal/conformance"
)

type forwardFunc func(context.Context, CandidateEvalRequest) (CandidateEvalResponse, int, error)

func (f forwardFunc) ForwardCandidateEval(ctx context.Context, r CandidateEvalRequest) (CandidateEvalResponse, int, error) {
	return f(ctx, r)
}

func TestCandidateEvalRoutePreservesBoundRequestAndOwnerReceipt(t *testing.T) {
	req := CandidateEvalRequest{SchemaVersion: "lm2-candidate-eval.v1", RunID: "run-7", EvaluationID: "run-7:evaluate", SuiteID: "suite-fixed", CaseIDs: []string{"c-1", "c-2"}, CaseSetSHA256: "case-digest", AcquisitionID: "acq-9", Artifacts: map[string]string{"a": "digest-a"}}
	encoded, _ := json.Marshal(req)
	ownerReceipt := json.RawMessage(`{"run_id":"run-7","evaluation_id":"run-7:evaluate","state":"succeeded","request_sha256":"owner-digest"}`)
	called := false
	h := candidateEvalHandler{readiness: readyCandidateEvalReadiness, forwarder: forwardFunc(func(_ context.Context, got CandidateEvalRequest) (CandidateEvalResponse, int, error) {
		called = true
		if got.RunID != req.RunID || got.EvaluationID != req.EvaluationID || got.AcquisitionID != req.AcquisitionID || got.SuiteID != req.SuiteID || got.CaseSetSHA256 != req.CaseSetSHA256 || got.Artifacts["a"] != "digest-a" || len(got.CaseIDs) != 2 || len(got.GatewayReadiness) == 0 || got.GatewayReadinessSHA256 == "" {
			t.Fatalf("request identity changed: %#v", got)
		}
		return CandidateEvalResponse{State: "succeeded", Receipt: ownerReceipt}, http.StatusOK, nil
	})}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, candidateEvalPath, strings.NewReader(string(encoded))))
	if !called || response.Code != http.StatusOK {
		t.Fatalf("forwarded=%v status=%d body=%s", called, response.Code, response.Body.String())
	}
	var got CandidateEvalResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if string(got.Receipt) != string(ownerReceipt) || got.ReadinessSHA256 == "" || len(got.Readiness) == 0 {
		t.Fatalf("receipt changed: %s", got.Receipt)
	}
}

func TestCandidateEvalRouteFailsClosedOnOwnerFailureAndDoesNotInventReceipt(t *testing.T) {
	h := candidateEvalHandler{readiness: readyCandidateEvalReadiness, forwarder: forwardFunc(func(context.Context, CandidateEvalRequest) (CandidateEvalResponse, int, error) {
		return CandidateEvalResponse{}, 0, errors.New("timeout")
	})}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, candidateEvalPath, strings.NewReader(`{"run_id":"r"}`)))
	if response.Code != http.StatusBadGateway || response.Body.String() != "{\"state\":\"unavailable\"}\n" {
		t.Fatalf("unexpected failure response: %d %s", response.Code, response.Body.String())
	}
}

func TestCandidateEvalRouteRefusesBeforeForwardingWhenReadinessIsIncomplete(t *testing.T) {
	called := false
	h := candidateEvalHandler{
		readiness: func(context.Context) (internalconformance.ModelEvalReadiness, error) {
			return internalconformance.ModelEvalReadiness{Ready: false, RegisteredSuites: 2, RequiredRetrievalSuites: 35}, nil
		},
		forwarder: forwardFunc(func(context.Context, CandidateEvalRequest) (CandidateEvalResponse, int, error) {
			called = true
			return CandidateEvalResponse{}, 200, nil
		}),
	}
	response := httptest.NewRecorder()
	valid, _ := json.Marshal(CandidateEvalRequest{SchemaVersion: "lm2-candidate-eval.v1", RunID: "r", EvaluationID: "r:evaluate", SuiteID: "suite", CaseIDs: []string{"c"}, CaseSetSHA256: strings.Repeat("a", 64), AcquisitionID: "acq", Artifacts: map[string]string{"candidate": strings.Repeat("b", 64)}})
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, candidateEvalPath, strings.NewReader(string(valid))))
	if called || response.Code != http.StatusPreconditionFailed || !strings.Contains(response.Body.String(), `"readiness"`) {
		t.Fatalf("incomplete readiness forwarded or not retained: called=%v status=%d body=%s", called, response.Code, response.Body.String())
	}
}

func TestCandidateEvalRouteRejectsUnknownFieldsBeforeForwarding(t *testing.T) {
	called := false
	h := candidateEvalHandler{forwarder: forwardFunc(func(context.Context, CandidateEvalRequest) (CandidateEvalResponse, int, error) {
		called = true
		return CandidateEvalResponse{}, 200, nil
	})}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, candidateEvalPath, strings.NewReader(`{"run_id":"r","prompt":"secret"}`)))
	if called || response.Code != http.StatusBadRequest {
		t.Fatalf("forwarded=%v status=%d", called, response.Code)
	}
}

func readyCandidateEvalReadiness(context.Context) (internalconformance.ModelEvalReadiness, error) {
	return internalconformance.ModelEvalReadiness{Ready: true, RegisteredSuites: 35, RequiredRetrievalSuites: 35}, nil
}
