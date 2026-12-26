package optimization

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	programv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/optimization"
	programconnect "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/optimization/optimization_v1connect"
	_ "modernc.org/sqlite"
	internaloptimization "program-runtime/internal/optimization"
)

type connectFixtureAdapter struct{}

func (connectFixtureAdapter) Target() string { return "integration-fixture" }
func (connectFixtureAdapter) Validate(request internaloptimization.Request) error {
	if request.Target != "integration-fixture" || len(request.Candidates) != 2 || len(request.CaseIDs) != 1 {
		return internaloptimization.ErrInvalidRequest
	}
	return nil
}

func (connectFixtureAdapter) Acquire(_ context.Context, runID string, request internaloptimization.Request) (internaloptimization.Evidence, error) {
	digests := make(map[string]string, len(request.Candidates))
	for _, candidate := range request.Candidates {
		digests[candidate.ID] = candidate.ArtifactDigest
	}
	return internaloptimization.Evidence{Stage: internaloptimization.StageAcquire, ReceiptID: runID + "/acquire", Details: map[string]any{"candidate_artifact_digests": digests}}, nil
}

func (connectFixtureAdapter) Evaluate(_ context.Context, runID string, request internaloptimization.Request, _ []internaloptimization.Evidence) (internaloptimization.Evidence, error) {
	results := make(map[string]any, len(request.Candidates))
	digests := make(map[string]string, len(request.Candidates))
	for _, candidate := range request.Candidates {
		digests[candidate.ID] = candidate.ArtifactDigest
		results[candidate.ID] = map[string]any{
			"case_count": 1, "case_digest": fixtureCaseDigest(request.CaseIDs), "score": 1.0,
			"quality_passed": true, "artifact_digest": candidate.ArtifactDigest,
		}
	}
	readiness := connectReadyModelEvalFixture()
	readinessBytes, _ := json.Marshal(readiness)
	readinessDigest := sha256.Sum256(readinessBytes)
	scope := struct {
		Target                   string            `json:"target"`
		Subject                  map[string]any    `json:"subject"`
		SuiteID                  string            `json:"suite_id"`
		CaseIDs                  []string          `json:"case_ids"`
		MinimumCases             int               `json:"minimum_cases"`
		CandidateArtifactDigests map[string]string `json:"candidate_artifact_digests"`
	}{request.Target, request.Subject, request.SuiteID, request.CaseIDs, request.MinimumCases, digests}
	scopeBytes, _ := json.Marshal(scope)
	scopeDigest := sha256.Sum256(scopeBytes)
	attempt := map[string]any{
		"schema_version": "program-runtime.evaluation-attempt.v1", "run_id": request.RunID,
		"attempt_id": request.RunID + ":evaluate", "suite_id": request.SuiteID,
		"case_digest": fixtureCaseDigest(request.CaseIDs), "acquisition_receipt_id": runID + "/acquire",
		"candidate_artifact_digests": digests, "scope_sha256": hex.EncodeToString(scopeDigest[:]),
	}
	return internaloptimization.Evidence{Stage: internaloptimization.StageEvaluate, ReceiptID: runID + "/evaluate", Details: map[string]any{
		"suite_id": request.SuiteID, "case_count": 1, "case_digest": fixtureCaseDigest(request.CaseIDs), "candidate_results": results,
		"evaluation_attempt": attempt, "readiness": readiness, "readiness_sha256": hex.EncodeToString(readinessDigest[:]),
	}}, nil
}

func connectReadyModelEvalFixture() map[string]any {
	coverage := func(key, name string) []any {
		return []any{map[string]any{key: name, "accepted_cases": 20, "required_cases": 20, "deficient": false}}
	}
	corpus := make([]any, 35)
	for i := range corpus {
		corpus[i] = map[string]any{"suite_id": "suite-" + strconv.Itoa(i), "validated_at": time.Now().UTC().Format(time.RFC3339Nano),
			"positives": 1, "live": 1, "hard": 0, "stale": 0, "inconclusive": 0, "provider_errors": 0}
	}
	return map[string]any{
		"schema_version": "1.0.0", "ready": true, "registered_suites": 35, "required_retrieval_suites": 35,
		"suite_inventory_deficit": 0, "fixed_denominator_set_sha256": strings.Repeat("a", 64),
		"corpus_validation": corpus, "missing_denominator_suite_ids": []any{}, "invalid_denominator_suite_ids": []any{},
		"missing_corpus_validation_suite_ids": []any{}, "invalid_corpus_validation_suite_ids": []any{},
		"missing_coverage_inventories": []any{}, "role_coverage": coverage("role", "chat.default"),
		"task_role_coverage": coverage("role", "chat.default"), "consumer_coverage": coverage("role", "scenario-x"),
		"caller_shape_coverage": []any{map[string]any{"shape_id": "shape-1", "accepted_cases": 1}},
	}
}

func (connectFixtureAdapter) CheckRights(_ context.Context, runID string, stage internaloptimization.Stage, request internaloptimization.Request, evidence []internaloptimization.Evidence) (internaloptimization.Evidence, error) {
	digest := internaloptimization.SubjectDigest(request)
	if stage == internaloptimization.StageRights {
		digest = internaloptimization.AcquiredSubjectDigest(request, evidence)
	}
	return internaloptimization.Evidence{Stage: stage, ReceiptID: runID + "/" + string(stage), Proof: &internaloptimization.Proof{
		Decision: "allow", ReceiptID: runID + "/" + string(stage) + "-proof", SubjectDigest: digest, ExpiresAt: time.Now().Add(time.Hour),
	}}, nil
}

func (connectFixtureAdapter) CheckDisk(_ context.Context, runID string, stage internaloptimization.Stage, request internaloptimization.Request, evidence []internaloptimization.Evidence) (internaloptimization.Evidence, error) {
	digest := internaloptimization.SubjectDigest(request)
	if stage == internaloptimization.StageDisk {
		digest = internaloptimization.AcquiredSubjectDigest(request, evidence)
	}
	return internaloptimization.Evidence{Stage: stage, ReceiptID: runID + "/" + string(stage), Proof: &internaloptimization.Proof{
		Decision: "allow", ReceiptID: runID + "/" + string(stage) + "-proof", SubjectDigest: digest,
		RequiredBytes: 4, AvailableBytes: 128, ExpiresAt: time.Now().Add(time.Hour),
	}}, nil
}

func (connectFixtureAdapter) Promote(_ context.Context, runID string, request internaloptimization.Request, _ []internaloptimization.Evidence) (internaloptimization.Evidence, error) {
	winner := "challenger"
	return internaloptimization.Evidence{Stage: internaloptimization.StagePromote, ReceiptID: runID + "/promote", Disposition: "promoted", Details: map[string]any{
		"winner_id": winner, "artifact_digest": "sha256:challenger",
	}}, nil
}

func (connectFixtureAdapter) Cleanup(_ context.Context, runID string, _ internaloptimization.Request, _ []internaloptimization.Evidence) (internaloptimization.Evidence, error) {
	return internaloptimization.Evidence{Stage: internaloptimization.StageCleanup, ReceiptID: runID + "/cleanup", Disposition: "cleanup_complete", Details: map[string]any{
		"removal_receipts": map[string]string{"incumbent": runID + "/remove/incumbent", "previous-role": runID + "/remove/previous-role"},
	}}, nil
}

func fixtureCaseDigest(caseIDs []string) string {
	encoded, _ := json.Marshal(caseIDs)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func TestConnectSubmitWaitCompletesDurableOptimizationRun(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "optimization.db"))
	require.NoError(t, err)
	// The fixture store and manager share one SQLite file while the worker is
	// committing stage receipts; serialize connections to avoid SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	store, err := internaloptimization.NewSQLStore(context.Background(), db)
	require.NoError(t, err)
	engine := &internaloptimization.Engine{Store: store, Adapters: map[string]internaloptimization.Adapter{"integration-fixture": connectFixtureAdapter{}}}
	manager, err := internaloptimization.NewManager(engine)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	require.NoError(t, manager.Start(ctx))
	t.Cleanup(manager.Stop)
	service, err := internaloptimization.NewService(manager)
	require.NoError(t, err)

	path, handler := programconnect.NewOptimizationServiceHandler(&handler{service: service})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := programconnect.NewOptimizationServiceClient(server.Client(), server.URL)

	_, err = client.Submit(context.Background(), connect.NewRequest(&programv1.SubmitOptimizationRequest{
		RequestJson: `{"run_id":"first","run_id":"second"}`,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "malformed request JSON is caller input, not an unavailable owner")

	invalidShape := internaloptimization.Request{
		RunID: "connect-invalid-target-shape", Target: "integration-fixture", Subject: map[string]any{"role": "fixture"},
		Candidates: []internaloptimization.Candidate{{ID: "incumbent", ArtifactDigest: "sha256:incumbent"}, {ID: "challenger", ArtifactDigest: "sha256:challenger"}},
		SuiteID:    "fixed-fixture-suite", CaseIDs: []string{"case-1", "case-2"}, MinimumCases: 1,
	}
	invalidJSON, err := json.Marshal(invalidShape)
	require.NoError(t, err)
	_, err = client.Submit(context.Background(), connect.NewRequest(&programv1.SubmitOptimizationRequest{RequestJson: string(invalidJSON)}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "target-owned validation failures are caller input")

	request := internaloptimization.Request{
		RunID: "connect-integration-run", Target: "integration-fixture", Subject: map[string]any{"role": "fixture"},
		Candidates: []internaloptimization.Candidate{
			{ID: "incumbent", ArtifactDigest: "sha256:incumbent"},
			{ID: "challenger", ArtifactDigest: "sha256:challenger"},
		},
		PredecessorID: "previous-role", SuiteID: "fixed-fixture-suite", CaseIDs: []string{"case-1"}, MinimumCases: 1,
	}
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	submitted, err := client.Submit(context.Background(), connect.NewRequest(&programv1.SubmitOptimizationRequest{RequestJson: string(encoded)}))
	require.NoError(t, err)
	require.Equal(t, request.RunID, submitted.Msg.GetRunId())
	resubmitted, err := client.Submit(context.Background(), connect.NewRequest(&programv1.SubmitOptimizationRequest{RequestJson: string(encoded)}))
	require.NoError(t, err, "same immutable request reuses its durable run")
	require.Equal(t, request.RunID, resubmitted.Msg.GetRunId())
	changed := request
	changed.Subject = map[string]any{"role": "different"}
	changedJSON, err := json.Marshal(changed)
	require.NoError(t, err)
	_, err = client.Submit(context.Background(), connect.NewRequest(&programv1.SubmitOptimizationRequest{RequestJson: string(changedJSON)}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a run ID cannot be reused for different immutable inputs")

	waited, err := client.Wait(context.Background(), connect.NewRequest(&programv1.WaitOptimizationRequest{RunId: request.RunID, WaitMs: 5000}))
	require.NoError(t, err)
	require.True(t, waited.Msg.GetTerminal())
	var record internaloptimization.Record
	require.NoError(t, json.Unmarshal([]byte(waited.Msg.GetRecordJson()), &record))
	require.Equal(t, internaloptimization.StageComplete, record.Stage)
	require.Equal(t, "challenger", record.WinnerID)
	require.Len(t, record.Evidence, 8)
	last, err := store.Load(context.Background(), request.RunID)
	require.NoError(t, err)
	require.Equal(t, record.Revision, last.Revision, "terminal Connect receipt must match the durable SQLite journal")
}
