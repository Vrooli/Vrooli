package stagedmessages

import (
	"context"
	"fmt"
	"testing"
	"time"

	"git-control-tower/internal/reviewjobs"
)

// [REQ:GCT-P1-011] Lifecycle metrics aggregate failures, retry lineage, and
// known/unknown execution and accounting receipts from durable rows.
func TestMetricsAggregateDurableLifecycleEvidence(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	created := now.Add(-10 * time.Minute)
	create := func(job reviewjobs.Job) {
		t.Helper()
		job.CreatedAt = created
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	create(reviewjobs.Job{ID: "failed", IdempotencyKey: "failed", InputDigest: "f", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, ErrorCode: "provider_admission_maintenance", Retryable: true, UpdatedAt: now.Add(-8 * time.Minute), ExecutionStartedKnown: true, ExecutionStarted: false, TokensKnown: true, ChargeKnown: true})
	create(reviewjobs.Job{ID: "dispatch", IdempotencyKey: "dispatch", InputDigest: "d", Operation: operation, RepositoryID: "repo", State: reviewjobs.Running, ErrorCode: "dispatch_unconfirmed", UpdatedAt: now.Add(-7 * time.Minute)})
	create(reviewjobs.Job{ID: "reconcile", IdempotencyKey: "reconcile", InputDigest: "r", Operation: operation, RepositoryID: "repo", State: reviewjobs.Running, ExecutionID: "owner-1", ErrorCode: "execution_status_unavailable", UpdatedAt: now.Add(-6 * time.Minute)})
	create(reviewjobs.Job{ID: "success", IdempotencyKey: "success", InputDigest: "s", Operation: operation, RepositoryID: "repo", State: reviewjobs.Succeeded, UpdatedAt: now.Add(-5 * time.Minute), ExecutionStartedKnown: true, ExecutionStarted: true, TokensKnown: true, TokensUsed: 37, ChargeKnown: true, ChargeMicroUSD: 17, RetryOfJobID: "failed"})
	create(reviewjobs.Job{ID: "other-op", IdempotencyKey: "other-op", InputDigest: "o", Operation: "review", RepositoryID: "repo", State: reviewjobs.Failed, UpdatedAt: now})
	_, _, err := store.Create(ctx, reviewjobs.Job{ID: "retry", IdempotencyKey: "failed", InputDigest: "different", Operation: operation, RepositoryID: "repo"})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: store, now: func() time.Time { return now }}
	got, err := svc.Metrics(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.Jobs != 4 || got.TerminalJobs != 1 || got.AwaitingProviderJobs != 1 || got.FailedJobs != 0 || got.FailureRate == nil || *got.FailureRate != 0 {
		t.Fatalf("unexpected lifecycle totals: %+v", got)
	}
	if got.FailuresByCode["provider_admission_maintenance"] != 1 || got.ZeroWorkRefusals != 1 {
		t.Fatalf("failure/zero-work classification incorrect: %+v", got)
	}
	if got.DuplicateRetries != 1 || got.StuckDispatch != 1 || got.StuckReconciliation != 1 {
		t.Fatalf("retry or stuck counts incorrect: %+v", got)
	}
	if got.TokenUsageKnownJobs != 2 || got.TokenUsageUnknownJobs != 2 || got.TokensUsedTotal != 37 ||
		got.ChargeKnownJobs != 2 || got.ChargeUnknownJobs != 2 || got.ChargeMicroUSDTotal != 17 ||
		got.ExecutionStartKnownJobs != 2 || got.ExecutionStartUnknownJobs != 2 ||
		got.AmbiguousOutcomeJobs != 2 || got.AmbiguousOutcomeRate == nil || *got.AmbiguousOutcomeRate != 0.5 || got.JobsWithDuplicateRetries != 1 {
		t.Fatalf("receipt coverage/ambiguity metrics incorrect: %+v", got)
	}
	if got.RetryAttempts != 1 || got.RetryEligibleJobs != 1 || got.RetriedEligibleJobs != 1 || got.RetryRate == nil || *got.RetryRate != 1 || got.RetryLineageKnownJobs != 4 || got.RetryLineageUnknownJobs != 0 {
		t.Fatalf("retry lineage/rate metrics incorrect: %+v", got)
	}
	if got.TerminalDurationCount != 1 || got.TerminalDurationMillis != 0 {
		t.Fatalf("terminal duration incorrect: %+v", got)
	}
}

func TestMetricsProjectLegacyStructuredOutputFailureCode(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	job := reviewjobs.Job{
		ID: "legacy-structured-failure", IdempotencyKey: "legacy-structured-failure",
		InputDigest: "legacy-structured-failure", Operation: operation, RepositoryID: "repo",
		State: reviewjobs.Failed, ErrorCode: "completed",
		Error:     "Invalid structured message result: fixture",
		CreatedAt: now.Add(-time.Second), UpdatedAt: now,
	}
	if _, _, err := store.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.FailedJobs != 1 || got.FailuresByCode["invalid_structured_output"] != 1 {
		t.Fatalf("legacy failure category = failed:%d codes:%v", got.FailedJobs, got.FailuresByCode)
	}
	if _, found := got.FailuresByCode["completed"]; found {
		t.Fatalf("successful owner status leaked into failure metrics: %v", got.FailuresByCode)
	}
}

func TestMetricsProjectLegacyChildFailureOnlyWhenOwnerRecheckIsAvailable(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, job := range []reviewjobs.Job{
		{
			ID: "legacy-child-with-owner", IdempotencyKey: "legacy-child-with-owner",
			InputDigest: "legacy-child-with-owner", Operation: operation, RepositoryID: "repo",
			State: reviewjobs.Failed, ExecutionID: "workflow-1", Error: "child Run failed",
			CreatedAt: now.Add(-time.Second), UpdatedAt: now,
		},
		{
			ID: "legacy-child-without-owner", IdempotencyKey: "legacy-child-without-owner",
			InputDigest: "legacy-child-without-owner", Operation: operation, RepositoryID: "repo",
			State: reviewjobs.Failed, Error: "child Run failed",
			CreatedAt: now.Add(-time.Second), UpdatedAt: now,
		},
	} {
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.FailedJobs != 2 || got.FailuresByCode["agent_execution_failed"] != 1 || got.FailuresByCode["unclassified"] != 1 {
		t.Fatalf("legacy child failures were not classified by available owner evidence: failed=%d codes=%v", got.FailedJobs, got.FailuresByCode)
	}
}

func TestMetricsProjectOnlyKnownAuthenticationRefusalsAsZeroWork(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	jobs := []reviewjobs.Job{
		{ID: "legacy-auth-401", IdempotencyKey: "legacy-auth-401", InputDigest: "a", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, Error: "start message workflow: unauthenticated: 401 Unauthorized", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "legacy-auth-precondition", IdempotencyKey: "legacy-auth-precondition", InputDigest: "b", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, Error: "failed_precondition: Sign in through a trusted browser session before starting a drafting agent", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "typed-auth-refusal", IdempotencyKey: "typed-auth-refusal", InputDigest: "c", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, ErrorCode: "authentication_required", Retryable: true, CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "unknown-auth-like-error", IdempotencyKey: "unknown-auth-like-error", InputDigest: "d", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, Error: "authentication service unavailable", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "conflicting-auth-receipt", IdempotencyKey: "conflicting-auth-receipt", InputDigest: "e", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, Error: "start message workflow: unauthenticated: 401 Unauthorized", TokensKnown: true, TokensUsed: 7, CreatedAt: now.Add(-time.Second), UpdatedAt: now},
	}
	for _, job := range jobs {
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.FailedJobs != 5 || got.FailuresByCode["authentication_required"] != 3 || got.FailuresByCode["unclassified"] != 2 ||
		got.RetryEligibleJobs != 3 || got.ExecutionStartKnownJobs != 3 || got.ExecutionStartUnknownJobs != 2 ||
		got.TokenUsageKnownJobs != 4 || got.TokenUsageUnknownJobs != 1 || got.TokensUsedTotal != 7 ||
		got.ChargeKnownJobs != 3 || got.ChargeUnknownJobs != 2 || got.ZeroWorkRefusals != 3 {
		t.Fatalf("authentication refusal receipts were not projected consistently: %+v", got)
	}
}

func TestMetricsProjectKnownLegacyOutputAndAccountingErrors(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, job := range []reviewjobs.Job{
		{ID: "legacy-invalid-json", IdempotencyKey: "legacy-invalid-json", InputDigest: "a", Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed, Error: "invalid; invalid_json: final output is neither a whole JSON document nor one JSON fence", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "legacy-accounting-unknown", IdempotencyKey: "legacy-accounting-unknown", InputDigest: "b", Operation: operation, State: reviewjobs.Failed, Error: "terminal child usage is unavailable and no durable recovery source exists", CreatedAt: now.Add(-time.Second), UpdatedAt: now},
		{ID: "legacy-empty-error", IdempotencyKey: "legacy-empty-error", InputDigest: "c", Operation: operation, State: reviewjobs.Failed, CreatedAt: now.Add(-time.Second), UpdatedAt: now},
	} {
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.FailuresByCode["invalid_structured_output"] != 1 || got.FailuresByCode["accounting_unknown"] != 1 || got.FailuresByCode["unclassified"] != 1 || got.RetryEligibleJobs != 1 {
		t.Fatalf("known legacy failures were not projected without inventing a category: %+v", got)
	}
}

// [REQ:GCT-P1-011] Percentile reporting withholds unsupported tail quantiles.
func TestDurationPercentilesWithholdUnsupportedTailQuantiles(t *testing.T) {
	one := []time.Duration{7 * time.Millisecond}
	p50, p95, p99 := durationPercentiles(one)
	if p50 == nil || *p50 != 7 || p95 != nil || p99 != nil {
		t.Fatalf("one-sample percentiles = %v/%v/%v, want 7/nil/nil", p50, p95, p99)
	}
	twenty := make([]time.Duration, 20)
	for i := range twenty {
		twenty[i] = time.Duration(i+1) * time.Millisecond
	}
	p50, p95, p99 = durationPercentiles(twenty)
	if p50 == nil || *p50 != 10 || p95 == nil || *p95 != 19 || p99 != nil {
		t.Fatalf("20-sample percentiles = %v/%v/%v, want 10/19/nil", p50, p95, p99)
	}
	hundred := make([]time.Duration, 100)
	for i := range hundred {
		hundred[i] = time.Duration(i+1) * time.Millisecond
	}
	_, _, p99 = durationPercentiles(hundred)
	if p99 == nil || *p99 != 99 {
		t.Fatalf("100-sample p99 = %v, want 99", p99)
	}
}

func TestRecentTerminalDurationSamplesRetainNewestCompletionsWithinLimit(t *testing.T) {
	base := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	var samples recentTerminalDurationSamples
	cases := []terminalDurationSample{
		{completedAt: base.Add(3 * time.Second), jobID: "newest", duration: 3 * time.Second},
		{completedAt: base.Add(time.Second), jobID: "oldest", duration: time.Second},
		{completedAt: base.Add(2 * time.Second), jobID: "middle", duration: 2 * time.Second},
	}
	for index, sample := range cases {
		capped := rememberRecentTerminalDurationSample(&samples, sample, 2)
		if capped != (index == 2) {
			t.Fatalf("sample %s capped=%t, want %t", sample.jobID, capped, index == 2)
		}
	}
	kept := map[string]bool{}
	for _, sample := range samples {
		kept[sample.jobID] = true
	}
	if len(kept) != 2 || !kept["middle"] || !kept["newest"] || kept["oldest"] {
		t.Fatalf("bounded terminal samples retained %v", kept)
	}
}

// [REQ:GCT-P1-011] Terminal-duration metrics preserve missing samples and
// expose only percentiles supported by the sample count.
func TestMetricsExposeTerminalDurationPercentilesAndUnknownSamples(t *testing.T) {
	svc, store, _, _, db := serviceFixtureWithDB(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	created := now.Add(-time.Hour)
	for i := 1; i <= 20; i++ {
		id := fmt.Sprintf("terminal-duration-%02d", i)
		job := reviewjobs.Job{
			ID: id, IdempotencyKey: id, InputDigest: id, Operation: operation,
			RepositoryID: "repo-duration", State: reviewjobs.Succeeded, CreatedAt: created,
		}
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatalf("create duration sample %d: %v", i, err)
		}
		finished := created.Add(time.Duration(i) * time.Second).Format(time.RFC3339Nano)
		if _, err := db.ExecContext(ctx, `UPDATE gct_review_jobs SET updated_at=? WHERE id=?`, finished, id); err != nil {
			t.Fatalf("set finish time for sample %d: %v", i, err)
		}
	}
	unknown := reviewjobs.Job{
		ID: "terminal-duration-unknown", IdempotencyKey: "terminal-duration-unknown", InputDigest: "unknown",
		Operation: operation, RepositoryID: "repo-duration", State: reviewjobs.Failed, CreatedAt: created,
	}
	if _, _, err := store.Create(ctx, unknown); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE gct_review_jobs SET updated_at=? WHERE id=?`, created.Add(-time.Second).Format(time.RFC3339Nano), unknown.ID); err != nil {
		t.Fatal(err)
	}

	got, err := svc.Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.TerminalJobs != 21 || got.TerminalDurationCount != 20 || got.TerminalDurationSamples != 20 || got.TerminalDurationUnknown != 1 || got.TerminalDurationCapped {
		t.Fatalf("terminal duration sample inventory = %+v", got)
	}
	if got.TerminalDurationMillis != 210_000 || got.TerminalDurationP50MS == nil || *got.TerminalDurationP50MS != 10_000 || got.TerminalDurationP95MS == nil || *got.TerminalDurationP95MS != 19_000 || got.TerminalDurationP99MS != nil {
		t.Fatalf("terminal duration total/percentiles = %+v", got)
	}
}

// [REQ:GCT-P1-011] Queue age and queue-to-first-stage measurements come from
// durable queue timestamps and withhold unsupported percentile tails.
func TestMetricsExposeDurableQueueAgeAndQueueToStagePercentiles(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	const sampleCount = 20
	for i := 0; i < sampleCount; i++ {
		id := fmt.Sprintf("queued-%02d", i)
		repo := "repo-metrics"
		entry := reviewjobs.WorktreeQueueEntry{
			ID: id, RepositoryID: repo, SelectionID: "selection-" + id,
			SelectionPayload: "{}", SnapshotDigest: "digest-" + id,
			Paths: []string{fmt.Sprintf("file-%02d.go", i)}, RequestKey: "request-" + id,
			State: reviewjobs.WorktreeQueueQueued,
		}
		if _, _, err := store.EnqueueCapturedSelection(ctx, entry); err != nil {
			t.Fatalf("enqueue timing sample %d: %v", i, err)
		}
		queue, err := store.ListWorktreeQueue(ctx, repo)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.UpdateWorktreeQueueEntry(ctx, repo, id, queue.Entries[0].ID, queue.Revision, reviewjobs.WorktreeQueueStaged, ""); err != nil {
			t.Fatalf("stage timing sample %d: %v", i, err)
		}
	}
	now := time.Now().UTC().Add(time.Second)
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActiveQueueAgeCount != sampleCount || got.ActiveQueueAgeUnknown != 0 || got.ActiveQueueAgeP50MS == nil {
		t.Fatalf("active queue age metrics = %+v", got)
	}
	if got.QueueToStageCount != sampleCount || got.QueueToStageUnknown != 0 || got.QueueToStageCapped {
		t.Fatalf("queue-to-stage sample inventory = %+v", got)
	}
	if got.QueueToStageP50MS == nil || got.QueueToStageP95MS == nil || got.QueueToStageP99MS != nil {
		t.Fatalf("queue-to-stage quantiles = %v/%v/%v", got.QueueToStageP50MS, got.QueueToStageP95MS, got.QueueToStageP99MS)
	}
}

// [REQ:GCT-P1-011] Queue-to-attached-job latency uses durable queue/job times.
func TestMetricsExposeQueueToAttachedSuggestionJobLatency(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	entry := reviewjobs.WorktreeQueueEntry{
		ID: "queue-job-timing", RepositoryID: "repo-timing", SnapshotDigest: "snapshot-timing",
		Paths: []string{"timed.go"}, RequestKey: "queue-timing", State: reviewjobs.WorktreeQueueQueued,
		SelectionID: "selection-timing", SelectionPayload: `{"snapshot":"immutable"}`,
	}
	queued, revision, err := store.EnqueueCapturedSelection(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	jobCreated := queued.CreatedAt.Add(40 * time.Millisecond)
	job := reviewjobs.Job{
		ID: "job-timing", IdempotencyKey: "job-key-timing", InputDigest: "job-digest-timing",
		Operation: operation, RepositoryID: queued.RepositoryID, State: reviewjobs.Queued,
		CreatedAt: jobCreated,
	}
	replacement := reviewjobs.WorktreeQueueEntry{
		ID: queued.ID, RepositoryID: queued.RepositoryID, JobID: job.ID,
		SnapshotDigest: queued.SnapshotDigest, Paths: queued.Paths,
		RequestKey: "start-timing", State: queued.State,
	}
	if err = store.ClaimWorktreeSelectionStart(ctx, queued.RepositoryID, queued.ID, queued.SelectionID, queued.SnapshotDigest, replacement.RequestKey); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = store.CreateWorktreeJobAndReplaceQueueEntry(ctx, job, queued.ID, revision, replacement); err != nil {
		t.Fatalf("attach suggestion job: %v", err)
	}
	now := jobCreated.Add(time.Second)
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.QueueToAttachedJobCount != 1 || got.QueueToAttachedJobUnknown != 0 || got.QueueToAttachedJobCapped || got.QueueToAttachedJobP50MS == nil || *got.QueueToAttachedJobP50MS != 40 {
		t.Fatalf("queue-to-attached-job metrics = %+v", got)
	}
}

// [REQ:GCT-P1-011] Provider-start measurements separate known, unknown, and
// still-pending intervals.
func TestMetricsSeparateAgentManagerStartCallDurationUnknownAndPending(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	startedAt := now.Add(-time.Second)
	returnedAt := startedAt.Add(125 * time.Millisecond)
	jobs := []reviewjobs.Job{
		{
			ID: "start-complete", IdempotencyKey: "start-complete", InputDigest: "complete",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Running,
			DispatchAttempted: true, DispatchAttemptedKnown: true,
			ProviderStartCallStartedAt: &startedAt, ProviderStartCallReturnedAt: &returnedAt,
		},
		{
			ID: "start-legacy", IdempotencyKey: "start-legacy", InputDigest: "legacy",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Running,
			DispatchAttempted: true, DispatchAttemptedKnown: true,
		},
		{
			ID: "start-pending", IdempotencyKey: "start-pending", InputDigest: "pending",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Dispatching,
			DispatchAttempted: true, DispatchAttemptedKnown: true, ProviderStartCallStartedAt: &startedAt,
		},
		{
			ID: "start-not-attempted", IdempotencyKey: "start-not-attempted", InputDigest: "not-attempted",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Queued,
			DispatchAttemptedKnown: true,
		},
	}
	for _, job := range jobs {
		job.CreatedAt = now.Add(-time.Minute)
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatalf("create %s: %v", job.ID, err)
		}
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProviderStartCallSampleCount != 1 || got.ProviderStartCallUnknown != 1 || got.ProviderStartCallPending != 1 || got.ProviderStartCallCapped {
		t.Fatalf("provider start coverage = samples %d unknown %d pending %d capped %t", got.ProviderStartCallSampleCount, got.ProviderStartCallUnknown, got.ProviderStartCallPending, got.ProviderStartCallCapped)
	}
	if got.ProviderStartCallP50MS == nil || *got.ProviderStartCallP50MS != 125 || got.ProviderStartCallP95MS != nil || got.ProviderStartCallP99MS != nil {
		t.Fatalf("provider start percentiles = %v/%v/%v", got.ProviderStartCallP50MS, got.ProviderStartCallP95MS, got.ProviderStartCallP99MS)
	}
}

func TestMetricsTracksDispatchingUntilOwnerHandleIsSaved(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	staleAt := now.Add(-10 * time.Minute)
	dispatching, _, err := store.Create(ctx, reviewjobs.Job{
		ID: "dispatching-no-handle", IdempotencyKey: "dispatching-no-handle", InputDigest: "d",
		Operation: operation, RepositoryID: "repo", State: reviewjobs.Dispatching,
		CreatedAt: staleAt, UpdatedAt: staleAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: store, now: func() time.Time { return now }}
	before, err := svc.Metrics(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if before.StuckDispatch != 1 || before.StuckReconciliation != 0 {
		t.Fatalf("stale dispatch without an owner handle was not counted correctly: %+v", before)
	}

	updated := dispatching
	if err := updated.Transition(reviewjobs.Running); err != nil {
		t.Fatal(err)
	}
	updated.ExecutionID = "owner-execution"
	changed, err := store.UpdateAdvisory(ctx, dispatching, updated)
	if err != nil || !changed {
		t.Fatalf("save owner acknowledgement: changed=%t err=%v", changed, err)
	}
	afterAck, err := svc.Metrics(ctx, time.Now().Add(time.Minute), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if afterAck.StuckDispatch != 0 || afterAck.StuckReconciliation != 0 {
		t.Fatalf("owner acknowledgement did not clear the stale-dispatch signal: %+v", afterAck)
	}
	afterReconciliationDelay, err := svc.Metrics(ctx, time.Now().Add(6*time.Minute), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if afterReconciliationDelay.StuckDispatch != 0 || afterReconciliationDelay.StuckReconciliation != 1 {
		t.Fatalf("owner-backed job did not move to reconciliation monitoring: %+v", afterReconciliationDelay)
	}
}

func TestMetricsTracksQueuedAdmissionsAwaitingRecovery(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	staleAt := now.Add(-10 * time.Minute)
	if _, _, err := store.Create(ctx, reviewjobs.Job{
		ID: "queued-before-dispatch", IdempotencyKey: "queued-before-dispatch", InputDigest: "q",
		Operation: operation, RepositoryID: "repo", State: reviewjobs.Queued,
		CreatedAt: staleAt, UpdatedAt: staleAt,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.StuckDispatch != 1 {
		t.Fatalf("old queued admission was invisible to stuck-dispatch monitoring: %+v", got)
	}
}

func TestMetricsCountsProviderWaitWithoutCallingItFailedOrStuck(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	old := now.Add(-20 * time.Minute)
	_, _, err := store.Create(ctx, reviewjobs.Job{
		ID: "awaiting-provider", IdempotencyKey: "awaiting-provider", InputDigest: "p",
		Operation: operation, RepositoryID: "repo", State: reviewjobs.AwaitingProvider,
		ErrorCode: "provider_admission_maintenance", ExecutionStartedKnown: true,
		ExecutionStarted: false, TokensKnown: true, ChargeKnown: true,
		CreatedAt: old, UpdatedAt: old,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.AwaitingProviderJobs != 1 || got.TerminalJobs != 0 || got.FailedJobs != 0 || got.FailuresByCode["provider_admission_maintenance"] != 1 || got.ZeroWorkRefusals != 1 || got.StuckDispatch != 0 || got.StuckReconciliation != 0 {
		t.Fatalf("provider wait should be visible, non-failed, zero-work, and not stuck: %+v", got)
	}
}

func TestMetricsClassifiesOnlyProvenLegacyMaintenanceRowsAsProviderWait(t *testing.T) {
	_, store, _, _ := serviceFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	old := now.Add(-20 * time.Minute)
	for _, job := range []reviewjobs.Job{
		{
			ID: "legacy-proven-wait", IdempotencyKey: "legacy-proven-wait", InputDigest: "p",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed,
			ErrorCode: "provider_admission_maintenance", ExecutionStartedKnown: true,
			ExecutionStarted: false, TokensKnown: true, TokensUsed: 0, ChargeKnown: false,
			CreatedAt: old, UpdatedAt: old,
		},
		{
			ID: "legacy-unknown-failure", IdempotencyKey: "legacy-unknown-failure", InputDigest: "u",
			Operation: operation, RepositoryID: "repo", State: reviewjobs.Failed,
			CreatedAt: old, UpdatedAt: old,
		},
	} {
		if _, _, err := store.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	got, err := (&Service{store: store, now: func() time.Time { return now }}).Metrics(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got.Jobs != 2 || got.AwaitingProviderJobs != 1 || got.TerminalJobs != 1 || got.FailedJobs != 1 || got.FailuresByCode["provider_admission_maintenance"] != 1 || got.FailuresByCode["unclassified"] != 1 || got.ZeroWorkRefusals != 0 || got.StuckDispatch != 0 || got.StuckReconciliation != 0 {
		t.Fatalf("legacy projection metrics lost proof, charged certainty, or unknown history: %+v", got)
	}
}
