package model_eval

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/proto/searcheval"
	_ "modernc.org/sqlite"
)

const (
	testDigestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testDigestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func candidateFixture() CandidateRequest {
	cases := []string{"case-1", "case-2"}
	readiness, _ := json.Marshal(gatewayReadinessFixture())
	readinessHash := sha256.Sum256(readiness)
	return CandidateRequest{SchemaVersion: "lm2-candidate-eval.v1", RunID: "run-123", EvaluationID: "run-123:evaluate", SuiteID: "coding.v1", CaseIDs: cases, CaseSetSHA256: "", AcquisitionID: "acq-1", Artifacts: map[string]string{"candidate-a": testDigestA, "candidate-b": testDigestB, "candidate-c": strings.Repeat("c", 64)}, GatewayReadiness: readiness, GatewayReadinessSHA256: hex.EncodeToString(readinessHash[:])}
}

func gatewayReadinessFixture() map[string]any {
	coverage := []map[string]any{{"role": "code.local", "accepted_cases": 20, "required_cases": 20, "deficient": false}}
	shapeCases := []string{"caller-case-a", "caller-case-b"}
	shape := map[string]any{
		"policy_role": "code.local", "task_role": "code.generate", "consumer": "agent-manager",
		"accepted_cases": len(shapeCases), "case_ids": shapeCases, "case_set_sha256": searcheval.CaseIDsDigest(shapeCases),
	}
	shape["shape_id"] = GatewayCallerShapeID("code.local", "code.generate", "agent-manager")
	return map[string]any{
		"schema_version": "1.0.0", "ready": true, "registered_suites": 35,
		"required_retrieval_suites": 35, "suite_inventory_deficit": 0,
		"fixed_denominator_set_sha256":  strings.Repeat("d", 64),
		"missing_denominator_suite_ids": []string{}, "invalid_denominator_suite_ids": []string{},
		"missing_corpus_validation_suite_ids": []string{}, "invalid_corpus_validation_suite_ids": []string{},
		"missing_coverage_inventories": []string{}, "corpus_validation": []any{},
		"role_coverage":      coverage,
		"task_role_coverage": coverage, "consumer_coverage": coverage,
		"caller_shape_coverage": []any{shape}, "observed_runtime_models": []any{},
	}
}

func sealCandidateRequest(t *testing.T, r *CandidateRequest) {
	t.Helper()
	data, _ := json.Marshal(r.CaseIDs)
	sum := sha256.Sum256(data)
	r.CaseSetSHA256 = hex.EncodeToString(sum[:])
}
func mustCandidateDigest(r CandidateRequest) string { d, _ := CandidateRequestDigest(r); return d }

type candidateReadinessFunc func(context.Context, CandidateRequest, string, CandidateCallerShapeEvidence) (GateReceipt, error)

func (f candidateReadinessFunc) Check(c context.Context, r CandidateRequest, d string, shapes CandidateCallerShapeEvidence) (GateReceipt, error) {
	return f(c, r, d, shapes)
}

func sealGatewayReadiness(t *testing.T, r *CandidateRequest, mutate func(map[string]any)) {
	t.Helper()
	var report map[string]any
	if err := json.Unmarshal(r.GatewayReadiness, &report); err != nil {
		t.Fatal(err)
	}
	mutate(report)
	r.GatewayReadiness, _ = json.Marshal(report)
	sum := sha256.Sum256(r.GatewayReadiness)
	r.GatewayReadinessSHA256 = hex.EncodeToString(sum[:])
}

type candidateDispatchCounter struct {
	calls int
	seen  []string
}

func (d *candidateDispatchCounter) EvaluateCandidate(_ context.Context, r CandidateRequest, id, digest string) (CandidateQualityReceipt, error) {
	d.calls++
	d.seen = append(d.seen, id)
	return CandidateQualityReceipt{CandidateID: id, EvaluationID: r.EvaluationID, RequestSHA256: mustCandidateDigest(r), ArtifactSHA256: digest, SuiteID: r.SuiteID, CaseSetSHA256: r.CaseSetSHA256, Denominator: len(r.CaseIDs), Succeeded: len(r.CaseIDs), State: "succeeded"}, nil
}

type candidateMemJournal struct {
	receipt CandidateReceipt
	exists  bool
	digest  string
}

func (j *candidateMemJournal) Begin(_ context.Context, r CandidateRequest, d string) (CandidateReceipt, bool, error) {
	if j.exists {
		if j.digest != d {
			return CandidateReceipt{}, false, errors.New("digest conflict")
		}
		return j.receipt, true, nil
	}
	j.exists = true
	j.digest = d
	j.receipt = CandidateReceipt{RunID: r.RunID, EvaluationID: r.EvaluationID, RequestSHA256: d, State: "running", UpdatedAt: time.Now()}
	return j.receipt, false, nil
}

func (j *candidateMemJournal) Save(_ context.Context, r CandidateReceipt) error {
	j.receipt = r
	return nil
}

func TestCandidateRequestBindsRunArtifactsAndFixedCaseDigest(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	if _, err := CandidateRequestDigest(r); err != nil {
		t.Fatal(err)
	}
	r.CaseIDs[0] = "other"
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted changed fixed denominator")
	}
	r = candidateFixture()
	sealCandidateRequest(t, &r)
	r.EvaluationID = "other:evaluate"
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted mismatched evaluation identity")
	}
}

func TestCandidateRequestPreservesFixedCaseOrder(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	first, err := CandidateRequestDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	r.CaseIDs[0], r.CaseIDs[1] = r.CaseIDs[1], r.CaseIDs[0]
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted changed ordered case set with stale digest")
	}
	sealCandidateRequest(t, &r)
	reordered, err := CandidateRequestDigest(r)
	if err != nil || reordered == first {
		t.Fatalf("case permutation did not produce a distinct stable identity: first=%s reordered=%s err=%v", first, reordered, err)
	}
}

func TestCandidateRequestBindsFullGatewayReadinessReport(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	if _, err := CandidateRequestDigest(r); err != nil {
		t.Fatal(err)
	}
	r.GatewayReadinessSHA256 = testDigestB
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted a mismatched full Gateway readiness digest")
	}
	r = candidateFixture()
	sealCandidateRequest(t, &r)
	r.GatewayReadiness = json.RawMessage(`{"schema_version":"1.0.0","ready":false}`)
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted an incomplete Gateway readiness report")
	}
	r = candidateFixture()
	sealCandidateRequest(t, &r)
	r.GatewayReadiness = json.RawMessage(`{"schema_version":"1.0.0","ready":true}`)
	if _, err := CandidateRequestDigest(r); err == nil {
		t.Fatal("accepted ready boolean without full readiness evidence")
	}
}

func TestCandidateRequestRejectsMissingOrMutatedCallerShapeProofBeforeOwners(t *testing.T) {
	mutations := map[string]func(map[string]any){
		"missing": func(report map[string]any) { report["caller_shape_coverage"] = []any{} },
		"tuple_identity": func(report map[string]any) {
			rows := report["caller_shape_coverage"].([]any)
			rows[0].(map[string]any)["consumer"] = "different-consumer"
		},
		"case_ids": func(report map[string]any) {
			rows := report["caller_shape_coverage"].([]any)
			rows[0].(map[string]any)["case_ids"] = []string{"mutated-case"}
		},
		"count": func(report map[string]any) {
			rows := report["caller_shape_coverage"].([]any)
			rows[0].(map[string]any)["accepted_cases"] = 3
		},
		"case_digest": func(report map[string]any) {
			rows := report["caller_shape_coverage"].([]any)
			rows[0].(map[string]any)["case_set_sha256"] = strings.Repeat("e", 64)
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			r := candidateFixture()
			sealCandidateRequest(t, &r)
			sealGatewayReadiness(t, &r, mutate)
			journal := &candidateMemJournal{}
			readinessCalls, dispatch := 0, &candidateDispatchCounter{}
			runner := CandidateRunner{Journal: journal, Dispatcher: dispatch, Readiness: candidateReadinessFunc(func(context.Context, CandidateRequest, string, CandidateCallerShapeEvidence) (GateReceipt, error) {
				readinessCalls++
				return GateReceipt{}, nil
			})}
			if _, err := runner.Execute(context.Background(), r); err == nil || journal.exists || readinessCalls != 0 || dispatch.calls != 0 {
				t.Fatalf("invalid caller-shape report reached an owner: err=%v journal=%v readiness=%d dispatch=%d", err, journal.exists, readinessCalls, dispatch.calls)
			}
		})
	}
}

func TestCandidateRunnerRefusesEveryMissingGateBeforeDispatch(t *testing.T) {
	for _, gateName := range []string{"rights", "privacy", "denominator", "quality", "capacity", "disk", "evidence_id"} {
		t.Run(gateName, func(t *testing.T) {
			r := candidateFixture()
			sealCandidateRequest(t, &r)
			journal := &candidateMemJournal{}
			dispatch := &candidateDispatchCounter{}
			runner := CandidateRunner{Journal: journal, Dispatcher: dispatch, Readiness: candidateReadinessFunc(func(_ context.Context, _ CandidateRequest, d string, shapes CandidateCallerShapeEvidence) (GateReceipt, error) {
				gate := GateReceipt{RequestSHA256: d, CallerShapeEvidenceSHA256: shapes.SHA256, EvidenceID: "proof", Rights: true, Privacy: true, Denominator: true, Quality: true, Capacity: true, Disk: true}
				switch gateName {
				case "rights":
					gate.Rights = false
				case "privacy":
					gate.Privacy = false
				case "denominator":
					gate.Denominator = false
				case "quality":
					gate.Quality = false
				case "capacity":
					gate.Capacity = false
				case "disk":
					gate.Disk = false
				case "evidence_id":
					gate.EvidenceID = ""
				}
				return gate, nil
			})}
			receipt, err := runner.Execute(context.Background(), r)
			if err == nil || receipt.State != "refused" || dispatch.calls != 0 {
				t.Fatalf("receipt=%+v err=%v calls=%d", receipt, err, dispatch.calls)
			}
		})
	}
}

func TestCandidateRunnerDispatchesThreeDistinctAcquiredCandidatesAndBindsResults(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	dispatch := &candidateDispatchCounter{}
	runner := CandidateRunner{
		Journal: &candidateMemJournal{}, Dispatcher: dispatch,
		Readiness: candidateReadinessFunc(func(_ context.Context, req CandidateRequest, digest string, shapes CandidateCallerShapeEvidence) (GateReceipt, error) {
			if req.AcquisitionID != "acq-1" || len(req.Artifacts) != 3 {
				t.Fatalf("readiness did not receive acquired candidate set: %+v", req)
			}
			if len(shapes.Shapes) != 1 || shapes.Shapes[0].PolicyRole != "code.local" || shapes.Shapes[0].TaskRole != "code.generate" || shapes.Shapes[0].Consumer != "agent-manager" || !reflect.DeepEqual(shapes.Shapes[0].CaseIDs, []string{"caller-case-a", "caller-case-b"}) || shapes.Shapes[0].CaseSetSHA256 != searcheval.CaseIDsDigest(shapes.Shapes[0].CaseIDs) {
				t.Fatalf("readiness received incomplete or changed caller shape identity: %+v", shapes)
			}
			return GateReceipt{RequestSHA256: digest, CallerShapeEvidenceSHA256: shapes.SHA256, EvidenceID: "readiness-1", Rights: true, Privacy: true, Denominator: true, Quality: true, Capacity: true, Disk: true}, nil
		}),
	}
	got, err := runner.Execute(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"candidate-a", "candidate-b", "candidate-c"}
	if got.State != "succeeded" || dispatch.calls != 3 || !reflect.DeepEqual(dispatch.seen, wantIDs) || len(got.Candidates) != 3 || !strings.EqualFold(got.GatewayReadinessSHA256, r.GatewayReadinessSHA256) || string(got.GatewayReadiness) != string(r.GatewayReadiness) || got.CallerShapeEvidence == nil || got.CallerShapeEvidence.SHA256 != got.Readiness.CallerShapeEvidenceSHA256 {
		t.Fatalf("receipt=%+v dispatches=%d seen=%v", got, dispatch.calls, dispatch.seen)
	}
	for i, id := range wantIDs {
		q := got.Candidates[i]
		if q.CandidateID != id || q.ArtifactSHA256 != r.Artifacts[id] || q.EvaluationID != r.EvaluationID || q.CaseSetSHA256 != r.CaseSetSHA256 || q.Denominator != len(r.CaseIDs) {
			t.Fatalf("candidate %s result not bound to its request/artifact/cases: %+v", id, q)
		}
	}
}

func TestCandidateRunnerRejectsCrossCandidateQualityResult(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	runner := CandidateRunner{Journal: &candidateMemJournal{}, Dispatcher: candidateDispatcherFunc(func(_ context.Context, req CandidateRequest, id, digest string) (CandidateQualityReceipt, error) {
		return CandidateQualityReceipt{CandidateID: "candidate-a", EvaluationID: req.EvaluationID, RequestSHA256: mustCandidateDigest(req), ArtifactSHA256: digest, SuiteID: req.SuiteID, CaseSetSHA256: req.CaseSetSHA256, Denominator: len(req.CaseIDs), Succeeded: len(req.CaseIDs), State: "succeeded"}, nil
	}), Readiness: readyCandidateFixture()}
	got, err := runner.Execute(context.Background(), r)
	if err == nil || got.State != "failed" || got.FailureCode != "candidate_quality_receipt_invalid" {
		t.Fatalf("cross-candidate result accepted: receipt=%+v err=%v", got, err)
	}
}

type candidateDispatcherFunc func(context.Context, CandidateRequest, string, string) (CandidateQualityReceipt, error)

func (f candidateDispatcherFunc) EvaluateCandidate(ctx context.Context, req CandidateRequest, id, digest string) (CandidateQualityReceipt, error) {
	return f(ctx, req, id, digest)
}

func readyCandidateFixture() candidateReadinessFunc {
	return func(_ context.Context, _ CandidateRequest, digest string, shapes CandidateCallerShapeEvidence) (GateReceipt, error) {
		return GateReceipt{RequestSHA256: digest, CallerShapeEvidenceSHA256: shapes.SHA256, EvidenceID: "readiness-1", Rights: true, Privacy: true, Denominator: true, Quality: true, Capacity: true, Disk: true}, nil
	}
}

func TestCandidateRunnerRejectsEvidenceDigestMismatchBeforeDispatch(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	dispatch := &candidateDispatchCounter{}
	runner := CandidateRunner{Journal: &candidateMemJournal{}, Dispatcher: dispatch, Readiness: candidateReadinessFunc(func(_ context.Context, _ CandidateRequest, _ string, shapes CandidateCallerShapeEvidence) (GateReceipt, error) {
		return GateReceipt{RequestSHA256: testDigestB, CallerShapeEvidenceSHA256: shapes.SHA256, EvidenceID: "proof", Rights: true, Privacy: true, Denominator: true, Quality: true, Capacity: true, Disk: true}, nil
	})}
	_, err := runner.Execute(context.Background(), r)
	if err == nil || dispatch.calls != 0 {
		t.Fatalf("err=%v calls=%d", err, dispatch.calls)
	}
}

func TestCandidateRunnerRequiresReadinessToEchoCallerShapeEvidence(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	dispatch := &candidateDispatchCounter{}
	journal := &candidateMemJournal{}
	runner := CandidateRunner{Journal: journal, Dispatcher: dispatch, Readiness: candidateReadinessFunc(func(_ context.Context, _ CandidateRequest, digest string, _ CandidateCallerShapeEvidence) (GateReceipt, error) {
		return GateReceipt{RequestSHA256: digest, EvidenceID: "proof", Rights: true, Privacy: true, Denominator: true, Quality: true, Capacity: true, Disk: true}, nil
	})}
	got, err := runner.Execute(context.Background(), r)
	if err == nil || got.State != "refused" || got.CallerShapeEvidence == nil || got.Readiness != nil || dispatch.calls != 0 {
		t.Fatalf("caller-shape binding missing but candidate advanced: receipt=%+v err=%v calls=%d", got, err, dispatch.calls)
	}
}

func TestSQLiteCandidateJournalRejectsIdentityReuseAndReturnsRecoveryReceipt(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "candidate-eval.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	j := SQLiteCandidateJournal{DB: db}
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	digest, err := CandidateRequestDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	first, replay, err := j.Begin(context.Background(), r, digest)
	if err != nil || replay {
		t.Fatalf("first=%+v replay=%v err=%v", first, replay, err)
	}
	shapeEvidence, err := gatewayCallerShapeEvidence(r.GatewayReadiness)
	if err != nil {
		t.Fatal(err)
	}
	first.CallerShapeEvidence = &shapeEvidence
	if err := j.Save(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	j = SQLiteCandidateJournal{DB: db}
	second, replay, err := j.Begin(context.Background(), r, digest)
	if err != nil || !replay || second.EvaluationID != r.EvaluationID || second.CallerShapeEvidence == nil || second.CallerShapeEvidence.SHA256 != shapeEvidence.SHA256 {
		t.Fatalf("replay=%+v flag=%v err=%v", second, replay, err)
	}
	r.Artifacts["candidate-a"] = testDigestB
	changed, _ := CandidateRequestDigest(r)
	if _, _, err := j.Begin(context.Background(), r, changed); err == nil || !strings.Contains(err.Error(), "reused") {
		t.Fatalf("changed identity accepted: %v", err)
	}
}

func TestCandidateRunnerRetryAfterUncertainDispatchDoesNotRepeat(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	digest, err := CandidateRequestDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	journal := &candidateMemJournal{exists: true, digest: digest, receipt: CandidateReceipt{RunID: r.RunID, EvaluationID: r.EvaluationID, RequestSHA256: digest, State: "running"}}
	dispatch := &candidateDispatchCounter{}
	runner := CandidateRunner{Journal: journal, Dispatcher: dispatch}
	got, err := runner.Execute(context.Background(), r)
	if err != nil || got.State != "recovery_required" || got.EvaluationID != r.RunID+":evaluate" || got.RequestSHA256 != digest || dispatch.calls != 0 {
		t.Fatalf("receipt=%+v err=%v calls=%d", got, err, dispatch.calls)
	}
}

type candidateSaveFailJournal struct{ candidateMemJournal }

func (j *candidateSaveFailJournal) Save(_ context.Context, r CandidateReceipt) error {
	if r.State == "running" {
		return errors.New("simulated durable write failure")
	}
	return j.candidateMemJournal.Save(context.Background(), r)
}

func TestCandidateRunnerDoesNotDispatchWithoutDurableRecoveryReceipt(t *testing.T) {
	r := candidateFixture()
	sealCandidateRequest(t, &r)
	dispatch := &candidateDispatchCounter{}
	runner := CandidateRunner{Journal: &candidateSaveFailJournal{}, Dispatcher: dispatch, Readiness: readyCandidateFixture()}
	got, err := runner.Execute(context.Background(), r)
	if err == nil || got.FailureCode != "candidate_journal_unavailable_before_dispatch" || dispatch.calls != 0 {
		t.Fatalf("dispatch ran without durable recovery receipt: receipt=%+v err=%v calls=%d", got, err, dispatch.calls)
	}
}
