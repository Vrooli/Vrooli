package reviewjobs

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", "file:reviewjobs?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCreateIsIdempotentByInputKey(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	original := Job{ID: "job-1", IdempotencyKey: "same", InputDigest: "sha256:input", PolicyVersion: "policy-1", Checks: []Check{{Name: "tests", Availability: "requested"}}}
	got, created, err := s.Create(ctx, original)
	if err != nil || !created || got.ID != "job-1" {
		t.Fatalf("first create = %#v created=%v err=%v", got, created, err)
	}
	got, created, err = s.Create(ctx, Job{ID: "job-2", IdempotencyKey: "same", InputDigest: "sha256:other"})
	if err != nil || created || got.ID != "job-1" {
		t.Fatalf("duplicate create = %#v created=%v err=%v", got, created, err)
	}
}

func TestResultAndListSurviveStoreReopen(t *testing.T) {
	s := testStore(t)
	job, created, err := s.Create(context.Background(), Job{ID: "job-result", IdempotencyKey: "result-key", InputDigest: "sha256:result", PolicyVersion: "p1", State: Running, ResultJSON: `{"readiness":"yellow"}`, Checks: []Check{{Name: "tests", Availability: "requested", Verdict: "pending"}}})
	if err != nil || !created || job.ResultJSON == "" {
		t.Fatalf("create result job = %#v created=%v err=%v", job, created, err)
	}
	if err := s.SetResult(context.Background(), job.ID, `{"readiness":"green"}`); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.List(context.Background())
	if err != nil || len(jobs) != 1 || jobs[0].ResultJSON != `{"readiness":"green"}` {
		t.Fatalf("list = %#v err=%v", jobs, err)
	}
}

func TestListMetricsReturnsLifecycleMetadataWithoutPayloads(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	createdAt := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	input := strings.Repeat("input-payload", 100_000)
	result := strings.Repeat("result-payload", 100_000)
	job, _, err := s.Create(ctx, Job{
		ID: "metrics-payload", IdempotencyKey: "metrics-payload", InputDigest: "sha256:metrics-payload",
		Operation: "staged-message", State: Failed, Error: "known failure", ErrorCode: "runner_failed",
		Retryable: true, InputJSON: input, ResultJSON: result,
		ExecutionID: "owner-workflow", DispatchAttempted: true, DispatchAttemptedKnown: true,
		ExecutionStartedKnown: true, TokensKnown: true, ChargeKnown: true,
		DuplicateRetries: 2, RetryOfJobID: "parent", RetryLineageKnown: true,
		CreatedAt: createdAt, UpdatedAt: createdAt.Add(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(job.InputJSON) != len(input) || len(job.ResultJSON) != len(result) {
		t.Fatal("fixture payloads were not persisted")
	}

	jobs, err := s.ListMetrics(ctx, "staged-message")
	if err != nil || len(jobs) != 1 {
		t.Fatalf("metrics list = %d jobs, err=%v", len(jobs), err)
	}
	got := jobs[0]
	if got.ID != job.ID || got.State != Failed || got.ErrorCode != "runner_failed" || !got.Retryable || got.ExecutionID != "owner-workflow" || got.DuplicateRetries != 2 || got.RetryOfJobID != "parent" || !got.RetryLineageKnown {
		t.Fatalf("metrics lifecycle metadata was lost: %+v", got)
	}
	if got.InputJSON != "" || got.ResultJSON != "" || len(got.Checks) != 0 {
		t.Fatalf("metrics listing materialized payload fields: input=%d result=%d checks=%d", len(got.InputJSON), len(got.ResultJSON), len(got.Checks))
	}
}

func TestListReleasesSinglePoolBeforeLoadingJobs(t *testing.T) {
	db, err := sql.Open("sqlite", "file:reviewjobs-single-pool?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Create(context.Background(), Job{
		ID: "job-single-pool", IdempotencyKey: "single-pool", InputDigest: "sha256:single-pool",
		PolicyVersion: "p1", State: Running, Checks: []Check{{Name: "tests", Availability: "requested"}},
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	jobs, err := store.List(ctx)
	if err != nil || len(jobs) != 1 || jobs[0].ID != "job-single-pool" {
		t.Fatalf("list = %#v err=%v", jobs, err)
	}
}

func TestEnsureSchemaAddsNewColumnsToLegacyTable(t *testing.T) {
	db, err := sql.Open("sqlite", "file:reviewjobs-legacy?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE gct_review_jobs (id TEXT PRIMARY KEY, idempotency_key TEXT NOT NULL UNIQUE, input_digest TEXT NOT NULL, policy_version TEXT NOT NULL, state TEXT NOT NULL, checks_json TEXT NOT NULL, result_ref TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(db); err != nil {
		t.Fatalf("legacy migration: %v", err)
	}
}

func TestTransitionRequiresExpectedSourceAndPreservesFailedCheck(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, _, err := s.Create(ctx, Job{ID: "job-1", IdempotencyKey: "key", InputDigest: "sha256:x", Checks: []Check{{Name: "tests", Availability: "requested"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateCheck(ctx, "job-1", Check{Name: "tests", ExecutionID: "run-1", Availability: "available", Verdict: "failed", Detail: "assertion failed"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "job-1", []State{Queued}, Running, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Transition(ctx, "job-1", []State{Running}, Succeeded, "result-1", ""); err != nil {
		t.Fatal(err)
	}
	job, err := s.Get(ctx, "job-1")
	if err != nil {
		t.Fatal(err)
	}
	if job.Checks[0].Verdict != "failed" || job.ResultRef != "result-1" {
		t.Fatalf("job lost failed check: %#v", job)
	}
	if err := s.Transition(ctx, "job-1", []State{Running}, Failed, "", "replay"); err == nil {
		t.Fatal("invalid source transition accepted")
	}
}

func TestCollectionRetentionPreservesReferencedEvidence(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"old-referenced", "old-unreferenced", "newest"} {
		if _, _, e := s.Create(ctx, Job{ID: name, IdempotencyKey: name, InputDigest: name, Operation: "staged-message-collection", RepositoryID: "repo", State: Succeeded, CreatedAt: base.Add(time.Duration(i) * time.Minute)}); e != nil {
			t.Fatal(e)
		}
	}
	if _, _, e := s.Create(ctx, Job{ID: "active", IdempotencyKey: "active", InputDigest: "input", Operation: "staged-message", RepositoryID: "repo", State: Running, ResultRef: "old-referenced"}); e != nil {
		t.Fatal(e)
	}
	if e := s.PruneAdvisoryCollections(ctx, "repo", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Get(ctx, "old-referenced"); e != nil {
		t.Fatal("referenced evidence pruned", e)
	}
	if _, e := s.Get(ctx, "newest"); e != nil {
		t.Fatal("newest collection pruned", e)
	}
	if _, e := s.Get(ctx, "old-unreferenced"); e != sql.ErrNoRows {
		t.Fatal("unreferenced collection not pruned", e)
	}
}

// [REQ:GCT-OT-P1-002]
func TestCancelRequestSurvivesStaleQueuedReadDuringDispatch(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	stale, _, e := s.Create(ctx, Job{ID: "cancel-dispatch", IdempotencyKey: "cancel-dispatch", InputDigest: "input", Operation: "staged-message", RepositoryID: "repo", State: Queued})
	if e != nil {
		t.Fatal(e)
	}
	running := stale
	running.State = Running
	running.DispatchAttempted = true
	if changed, e := s.UpdateAdvisory(ctx, stale, running); e != nil || !changed {
		t.Fatal("dispatch transition", changed, e)
	}
	// Cancellation was requested from the stale queued view. The persisted
	// dispatch transition must not make that request disappear.
	if e := s.RequestAdvisoryCancel(ctx, stale.ID, "repo"); e != nil {
		t.Fatal(e)
	}
	got, e := s.Get(ctx, stale.ID)
	if e != nil || !got.CancelRequested || got.State != Cancelling {
		t.Fatalf("lost cancellation %#v %v", got, e)
	}
	// An old provider completion cannot clear the monotonic request.
	if changed, e := s.UpdateAdvisory(ctx, stale, running); e != nil || changed {
		t.Fatal("stale result overwrote cancel", changed, e)
	}
}

func TestAdvisoryJobPersistsKnownExecutionStartEvidence(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	queued, _, err := s.Create(ctx, Job{ID: "start-evidence", IdempotencyKey: "start-evidence", InputDigest: "input", Operation: "staged-message", RepositoryID: "repo", State: Queued})
	if err != nil {
		t.Fatal(err)
	}
	failed := queued
	failed.State = Failed
	failed.ErrorCode = "provider_admission_maintenance"
	failed.Error = "Agent execution is paused for Workspace Sandbox maintenance; no agent work started."
	failed.ExecutionStartedKnown = true
	failed.ExecutionStarted = false
	failed.TokensKnown = true
	failed.TokensUsed = 0
	failed.ChargeKnown = true
	failed.ChargeMicroUSD = 0
	failed.Phase = "draft-message"
	if changed, err := s.UpdateAdvisory(ctx, queued, failed); err != nil || !changed {
		t.Fatalf("persist failure receipt: changed=%t err=%v", changed, err)
	}
	got, err := s.Get(ctx, queued.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ErrorCode != failed.ErrorCode || !got.ExecutionStartedKnown || got.ExecutionStarted || !got.TokensKnown || got.TokensUsed != 0 || !got.ChargeKnown || got.ChargeMicroUSD != 0 || got.Phase != failed.Phase {
		t.Fatalf("failure evidence did not survive store round-trip: %+v", got)
	}
}

func TestAdvisoryRetryLineageRoundTripsAndLegacyUnknownIsPreserved(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	parent, _, err := s.Create(ctx, Job{ID: "retry-parent", IdempotencyKey: "retry-parent", InputDigest: "parent", Operation: "staged-message", RepositoryID: "repo", State: Failed, Retryable: true})
	if err != nil {
		t.Fatal(err)
	}
	child, created, err := s.Create(ctx, Job{ID: "retry-child", IdempotencyKey: "retry-child", InputDigest: "child", Operation: "staged-message", RepositoryID: "repo", State: Queued, RetryOfJobID: parent.ID})
	if err != nil || !created {
		t.Fatalf("create retry child: created=%t err=%v", created, err)
	}
	if !child.RetryLineageKnown || child.RetryOfJobID != parent.ID {
		t.Fatalf("new retry lineage = known %t parent %q", child.RetryLineageKnown, child.RetryOfJobID)
	}
	got, err := s.Get(ctx, child.ID)
	if err != nil || !got.RetryLineageKnown || got.RetryOfJobID != parent.ID {
		t.Fatalf("retry lineage readback = known %t parent %q err=%v", got.RetryLineageKnown, got.RetryOfJobID, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE gct_review_jobs SET retry_lineage_known=0 WHERE id=?`, parent.ID); err != nil {
		t.Fatal(err)
	}
	legacy, err := s.Get(ctx, parent.ID)
	if err != nil || legacy.RetryLineageKnown {
		t.Fatalf("legacy unknown lineage was coerced: known=%t err=%v", legacy.RetryLineageKnown, err)
	}
}

func TestAdmissionClaimReceiptCannotBorrowLaterRetryOrCancellationRevision(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	queued, _, err := s.Create(ctx, Job{ID: "claim-revision", IdempotencyKey: "claim-revision", InputDigest: "input", Operation: "staged-message", RepositoryID: "repo", State: Queued})
	if err != nil {
		t.Fatal(err)
	}
	first, changed, err := s.ClaimAdvisoryDispatch(ctx, queued)
	if err != nil || !changed || first.State != Dispatching {
		t.Fatalf("first claim: %v %v", changed, err)
	}
	second, changed, err := s.ClaimAdvisoryDispatch(ctx, first)
	if err != nil || !changed || !second.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("retry did not obtain distinct receipt: %v %v", changed, err)
	}
	attempted, changed, err := s.MarkAdvisoryDispatchAttempt(ctx, second)
	if err != nil || !changed || !attempted.DispatchAttempted {
		t.Fatalf("dispatch attempt marker: changed=%v err=%v", changed, err)
	}
	rejected := first
	rejected.State = Failed
	if changed, err := s.UpdateAdvisory(ctx, first, rejected); err != nil || changed {
		t.Fatalf("old refusal overwrote retry: %v %v", changed, err)
	}
	if err := s.RequestAdvisoryCancel(ctx, attempted.ID, "repo"); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := s.ClaimAdvisoryDispatch(ctx, attempted); err != nil || changed {
		t.Fatalf("stale dispatch overwrote cancellation: %v %v", changed, err)
	}
	got, err := s.Get(ctx, second.ID)
	if err != nil || !got.CancelRequested || got.State != Cancelling {
		t.Fatalf("cancellation lost: %v %v", got, err)
	}
}

func TestProviderStartCallTimestampsPersistAndResetForReconciliationAttempt(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	job, _, err := s.Create(ctx, Job{
		ID: "start-timing", IdempotencyKey: "start-timing", InputDigest: "input",
		Operation: "staged-message", RepositoryID: "repo", State: Queued,
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, changed, err := s.ClaimAdvisoryDispatch(ctx, job)
	if err != nil || !changed {
		t.Fatalf("claim dispatch: changed=%t err=%v", changed, err)
	}
	started, changed, err := s.MarkAdvisoryDispatchAttempt(ctx, claimed)
	if err != nil || !changed || started.ProviderStartCallStartedAt == nil || started.ProviderStartCallReturnedAt != nil {
		t.Fatalf("start marker = %+v changed=%t err=%v", started, changed, err)
	}
	returnedAt := started.ProviderStartCallStartedAt.Add(125 * time.Millisecond)
	finished := started
	finished.ProviderStartCallReturnedAt = &returnedAt
	if changed, err := s.UpdateAdvisory(ctx, started, finished); err != nil || !changed {
		t.Fatalf("persist start response: changed=%t err=%v", changed, err)
	}
	got, err := s.Get(ctx, job.ID)
	if err != nil || got.ProviderStartCallStartedAt == nil || got.ProviderStartCallReturnedAt == nil || !got.ProviderStartCallReturnedAt.Equal(returnedAt) {
		t.Fatalf("start timing readback = started %v returned %v err=%v", got.ProviderStartCallStartedAt, got.ProviderStartCallReturnedAt, err)
	}
	claimedAgain, changed, err := s.ClaimAdvisoryDispatch(ctx, got)
	if err != nil || !changed {
		t.Fatalf("reclaim dispatch: changed=%t err=%v", changed, err)
	}
	startedAgain, changed, err := s.MarkAdvisoryDispatchAttempt(ctx, claimedAgain)
	if err != nil || !changed || startedAgain.ProviderStartCallStartedAt == nil || startedAgain.ProviderStartCallReturnedAt != nil {
		t.Fatalf("second attempt did not reset response timestamp: %+v changed=%t err=%v", startedAgain, changed, err)
	}
}
