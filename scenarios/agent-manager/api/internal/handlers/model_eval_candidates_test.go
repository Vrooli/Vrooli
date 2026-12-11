package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/model_eval"
	"agent-manager/internal/orchestration"
	"github.com/vrooli/vrooli/packages/proto/searcheval"
)

type candidateTestJournal struct {
	receipt model_eval.CandidateReceipt
	exists  bool
	digest  string
}

func (j *candidateTestJournal) Begin(_ context.Context, r model_eval.CandidateRequest, d string) (model_eval.CandidateReceipt, bool, error) {
	if j.exists {
		return j.receipt, true, nil
	}
	j.exists = true
	j.digest = d
	j.receipt = model_eval.CandidateReceipt{RunID: r.RunID, EvaluationID: r.EvaluationID, RequestSHA256: d, State: "running", UpdatedAt: time.Now()}
	return j.receipt, false, nil
}

func (j *candidateTestJournal) Save(_ context.Context, r model_eval.CandidateReceipt) error {
	j.receipt = r
	return nil
}

type candidateTestReady struct{ gate model_eval.GateReceipt }

func (x candidateTestReady) Check(_ context.Context, _ model_eval.CandidateRequest, d string, shapes model_eval.CandidateCallerShapeEvidence) (model_eval.GateReceipt, error) {
	x.gate.RequestSHA256 = d
	x.gate.CallerShapeEvidenceSHA256 = shapes.SHA256
	return x.gate, nil
}

type candidateTestDispatcher struct{ calls int }

func (x *candidateTestDispatcher) EvaluateCandidate(context.Context, model_eval.CandidateRequest, string, string) (model_eval.CandidateQualityReceipt, error) {
	x.calls++
	return model_eval.CandidateQualityReceipt{}, nil
}

func TestCandidateModelEvalEndpointRequiresEvidenceAndNeverDispatchesOnRefusal(t *testing.T) {
	caseIDs := []string{"case-a"}
	data, _ := json.Marshal(caseIDs)
	sum := sha256.Sum256(data)
	coverage := []map[string]any{{"role": "code.local", "accepted_cases": 20, "required_cases": 20, "deficient": false}}
	shape := map[string]any{"shape_id": model_eval.GatewayCallerShapeID("code.local", "code.generate", "agent-manager"), "policy_role": "code.local", "task_role": "code.generate", "consumer": "agent-manager", "accepted_cases": 1, "case_ids": []string{"caller-case-a"}, "case_set_sha256": searcheval.CaseIDsDigest([]string{"caller-case-a"})}
	gatewayReadiness, _ := json.Marshal(map[string]any{
		"schema_version": "1.0.0", "ready": true, "registered_suites": 35,
		"required_retrieval_suites": 35, "suite_inventory_deficit": 0,
		"fixed_denominator_set_sha256":  strings.Repeat("d", 64),
		"missing_denominator_suite_ids": []string{}, "invalid_denominator_suite_ids": []string{},
		"missing_corpus_validation_suite_ids": []string{}, "invalid_corpus_validation_suite_ids": []string{},
		"missing_coverage_inventories": []string{}, "corpus_validation": []any{},
		"role_coverage":      coverage,
		"task_role_coverage": coverage, "consumer_coverage": coverage,
		"caller_shape_coverage": []any{shape}, "observed_runtime_models": []any{},
	})
	readinessSum := sha256.Sum256(gatewayReadiness)
	encodedRequest, _ := json.Marshal(model_eval.CandidateRequest{
		SchemaVersion: "lm2-candidate-eval.v1", RunID: "run-a", EvaluationID: "run-a:evaluate", SuiteID: "suite-a",
		CaseIDs: caseIDs, CaseSetSHA256: hex.EncodeToString(sum[:]), AcquisitionID: "acq-a",
		Artifacts:        map[string]string{"c1": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		GatewayReadiness: gatewayReadiness, GatewayReadinessSHA256: hex.EncodeToString(readinessSum[:]),
	})
	body := string(encodedRequest)
	dispatch := &candidateTestDispatcher{}
	runner := model_eval.CandidateRunner{Journal: &candidateTestJournal{}, Readiness: candidateTestReady{gate: model_eval.GateReceipt{EvidenceID: "incomplete"}}, Dispatcher: dispatch}
	h := New(orchestration.EmptyHandlerServices(), WithCandidateEvalRunner(runner))
	router := muxRouter()
	h.RegisterRoutes(router)
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/v1/model-eval/candidates", strings.NewReader(body)))
	if resp.Code != http.StatusPreconditionFailed || dispatch.calls != 0 {
		t.Fatalf("status=%d calls=%d body=%s", resp.Code, dispatch.calls, resp.Body.String())
	}
}
