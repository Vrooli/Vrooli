package facts

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"code-facts/internal/catalog"
	"code-facts/internal/indexcontrol"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	_ "modernc.org/sqlite"
)

type failingRecoveryJobs struct {
	indexcontrol.JobStore
	err error
}

func (store failingRecoveryJobs) RecoverInterrupted(context.Context, time.Time) ([]indexcontrol.Job, error) {
	return nil, store.err
}

type failRecoveryProgressOnce struct {
	indexcontrol.JobStore
	indexcontrol.RecoveryStore
	jobID          string
	fired          chan struct{}
	permanent      bool
	failFinishOnce bool
	once           sync.Once
	finishOnce     sync.Once
}

func (store *failRecoveryProgressOnce) Update(ctx context.Context, job indexcontrol.Job) error {
	if job.ID == store.jobID && job.Progress > 0 {
		failed := false
		store.once.Do(func() {
			failed = true
			close(store.fired)
		})
		if failed || store.permanent {
			return errors.New("injected progress write failure")
		}
	}
	return store.JobStore.Update(ctx, job)
}

func (store *failRecoveryProgressOnce) FinishRecovery(ctx context.Context, jobID string, state indexcontrol.JobState, now time.Time) error {
	if store.failFinishOnce {
		failed := false
		store.finishOnce.Do(func() { failed = true })
		if failed {
			return errors.New("injected recovery metadata finalization failure")
		}
	}
	return store.RecoveryStore.FinishRecovery(ctx, jobID, state, now)
}

type cancelOnInspect struct {
	delegate catalog.FileInspector
	path     string
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (inspector *cancelOnInspect) Inspect(ctx context.Context, path string) (catalog.FileSnapshot, error) {
	if filepath.ToSlash(path) == inspector.path {
		inspector.once.Do(func() { close(inspector.entered) })
		select {
		case <-ctx.Done():
			return catalog.FileSnapshot{}, ctx.Err()
		case <-inspector.release:
			return catalog.FileSnapshot{}, context.Canceled
		}
	}
	return inspector.delegate.Inspect(ctx, path)
}

func TestManifestRecoveryReplansAfterInterruptionAndReusesDurableReplacement(t *testing.T) {
	ctx := context.Background()
	repoRoot := t.TempDir()
	const firstPath = "packages/demo/a.go"
	const secondPath = "packages/demo/b.go"
	writeProductionFixture(t, repoRoot, firstPath, "package demo\nfunc OldAlpha() {}\n")
	writeProductionFixture(t, repoRoot, secondPath, "package demo\nfunc OldBeta() {}\n")
	writeProductionFixture(t, repoRoot, "packages/proto/gen/descriptor/image.binpb", "descriptor-image")
	runGit(t, repoRoot, "init", "--quiet")
	runGit(t, repoRoot, "add", ".")
	runGit(t, repoRoot, "-c", "user.name=Code Facts Test", "-c", "user.email=code-facts@test.invalid", "commit", "--quiet", "-m", "initial")
	oldRevision := strings.TrimSpace(gitOutput(t, repoRoot, "rev-parse", "HEAD"))

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "recovery.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	index, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.BeginGeneration(ctx, catalog.Generation{ID: "active-recovery", Policy: indexPolicy, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{firstPath, secondPath, "packages/proto/gen/descriptor/image.binpb"} {
		if err := index.refreshPath(ctx, "active-recovery", path); err != nil {
			t.Fatal(err)
		}
	}
	if err := index.catalog.CompleteGeneration(ctx, "active-recovery", "fixture-source", "fixture-descriptor"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.Activate(ctx, "active-recovery"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.SetGenerationRevision(ctx, "active-recovery", oldRevision); err != nil {
		t.Fatal(err)
	}
	before, err := index.Search(ctx, &factsv1.SearchRequest{Query: "OldAlpha", Limit: 5})
	if err != nil || !searchResponseContainsPath(before, firstPath) {
		t.Fatalf("last complete generation was not queryable before replay: response=%+v err=%v", before, err)
	}

	writeProductionFixture(t, repoRoot, firstPath, "package demo\nfunc NewAlpha() {}\n")
	writeProductionFixture(t, repoRoot, secondPath, "package demo\nfunc NewBeta() {}\n")
	runGit(t, repoRoot, "add", firstPath, secondPath)
	runGit(t, repoRoot, "-c", "user.name=Code Facts Test", "-c", "user.email=code-facts@test.invalid", "commit", "--quiet", "-m", "missed reconciliation")
	newRevision := strings.TrimSpace(gitOutput(t, repoRoot, "rev-parse", "HEAD"))

	oldJobs := []indexcontrol.Job{
		{ID: "interrupted-source-job-1", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "active-recovery", Cursor: firstPath, Progress: 1, Total: 2},
		{ID: "interrupted-source-job-2", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "active-recovery", Cursor: "packages/other/second.go", Progress: 231, Total: 15566},
		{ID: "interrupted-source-job-3", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "active-recovery", Cursor: "packages/third/third.go", Progress: 276, Total: 40014},
		{ID: "interrupted-source-job-4", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "active-recovery", Cursor: "scenarios/fourth/fourth.go", Progress: 796, Total: 35632},
	}
	now := time.Now().UTC()
	for i := range oldJobs {
		oldJobs[i].CreatedAt, oldJobs[i].UpdatedAt = now.Add(time.Duration(i)*time.Second), now.Add(time.Duration(i)*time.Second)
		if err := index.jobs.Create(ctx, oldJobs[i]); err != nil {
			t.Fatal(err)
		}
	}
	blocker := &cancelOnInspect{delegate: catalog.OSFileInspector{}, path: filepath.ToSlash(filepath.Join(repoRoot, filepath.FromSlash(secondPath))), entered: make(chan struct{}), release: make(chan struct{})}
	index.inspector = blocker
	firstBootCtx, cancelFirstBoot := context.WithCancel(ctx)
	if err := index.bootstrap(firstBootCtx); err != nil {
		cancelFirstBoot()
		t.Fatalf("first bootstrap: %v", err)
	}
	select {
	case <-blocker.entered:
	case <-time.After(5 * time.Second):
		cancelFirstBoot()
		t.Fatal("first replay did not reach the second changed file")
	}
	activeJobs, err := index.jobs.ListActive(ctx)
	if err != nil {
		cancelFirstBoot()
		t.Fatal(err)
	}
	var recovery indexcontrol.Job
	for _, job := range activeJobs {
		if job.Kind == "reconcile_recovery" {
			recovery = job
		}
	}
	if recovery.ID == "" {
		cancelFirstBoot()
		t.Fatalf("bootstrap did not create recovery job: %+v", activeJobs)
	}
	cancelFirstBoot()
	close(blocker.release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		current, getErr := index.jobs.Get(ctx, recovery.ID)
		if getErr == nil && current.State == indexcontrol.JobInterrupted {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	firstAttempt, err := index.jobs.Get(ctx, recovery.ID)
	if err != nil || firstAttempt.State != indexcontrol.JobInterrupted || firstAttempt.Progress != 1 || firstAttempt.Total != 2 {
		t.Fatalf("first recovery interruption=%+v err=%v, want one of two recomputed audit candidates committed", firstAttempt, err)
	}
	partialActive, err := index.Search(ctx, &factsv1.SearchRequest{Query: "OldBeta", Limit: 5})
	if err != nil || !searchResponseContainsPath(partialActive, secondPath) {
		t.Fatalf("active generation stopped serving during replay: response=%+v err=%v", partialActive, err)
	}

	// A fresh ProductionIndex models process re-entry against the same durable
	// DB. It must reuse the recorded replacement instead of creating another.
	resumedIndex, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	secondBootCtx, cancelSecondBoot := context.WithCancel(ctx)
	defer cancelSecondBoot()
	resumedIndex.recoveryRetryBase = 500 * time.Millisecond
	resumedIndex.recoveryRetryMax = time.Second
	flakyJobs := &failRecoveryProgressOnce{
		JobStore: resumedIndex.jobs, RecoveryStore: resumedIndex.jobs.(indexcontrol.RecoveryStore),
		jobID: recovery.ID, fired: make(chan struct{}), failFinishOnce: true,
	}
	resumedIndex.jobs = flakyJobs
	if err := resumedIndex.bootstrap(secondBootCtx); err != nil {
		cancelSecondBoot()
		t.Fatalf("second bootstrap: %v", err)
	}
	roots, err := resumedIndex.jobs.(indexcontrol.RecoveryStore).RecoveryRoots(ctx, recovery.ID)
	wantRoots := []string{oldJobs[0].ID, oldJobs[1].ID, oldJobs[2].ID, oldJobs[3].ID}
	if err != nil || !slices.Equal(roots, wantRoots) {
		t.Fatalf("recovery supersession roots=%v err=%v", roots, err)
	}
	for _, oldJob := range oldJobs {
		oldAfter, err := resumedIndex.jobs.Get(ctx, oldJob.ID)
		if err != nil || oldAfter.Cursor != oldJob.Cursor || oldAfter.Progress != oldJob.Progress || oldAfter.Total != oldJob.Total || oldAfter.State != indexcontrol.JobFailed {
			t.Fatalf("superseded cursor evidence changed: old=%+v current=%+v err=%v", oldJob, oldAfter, err)
		}
	}
	select {
	case <-flakyJobs.fired:
	case <-time.After(5 * time.Second):
		cancelSecondBoot()
		t.Fatal("recovery did not encounter the injected progress write failure")
	}
	deadline = time.Now().Add(3 * time.Second)
	var retryAt int64
	for time.Now().Before(deadline) {
		if err := db.QueryRow(`SELECT retry_at_unix FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, recovery.ID).Scan(&retryAt); err == nil && retryAt > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if retryAt <= 0 {
		t.Fatal("transient progress-write failure was not persisted as a scheduled retry")
	}
	status, err := indexcontrol.NewSQLiteStatusReader(db, indexcontrol.NewSQLiteJobStore(db)).Status(ctx)
	if err != nil || !slices.Contains(status.Degraded, "reconcile_recovery_retry") {
		t.Fatalf("pending recovery retry not visible as degraded: status=%+v err=%v", status, err)
	}
	deadline = time.Now().Add(10 * time.Second)
	var complete indexcontrol.Job
	for time.Now().Before(deadline) {
		complete, err = resumedIndex.jobs.Get(ctx, recovery.ID)
		if err == nil && complete.State == indexcontrol.JobSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || complete.State != indexcontrol.JobSucceeded || complete.Progress != complete.Total || complete.Total != 2 {
		t.Fatalf("replacement did not finish recomputed audit: %+v err=%v", complete, err)
	}
	terminalUpdateAt := complete.UpdatedAt
	deadline = time.Now().Add(5 * time.Second)
	var recoveryState string
	var recoveryAttempts int
	for time.Now().Before(deadline) {
		_ = db.QueryRow(`SELECT state,retry_attempts FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, recovery.ID).Scan(&recoveryState, &recoveryAttempts)
		if recoveryState == "succeeded" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	completeAfterMetadataRetry, err := resumedIndex.jobs.Get(ctx, recovery.ID)
	if err != nil || recoveryState != "succeeded" || recoveryAttempts < 2 || completeAfterMetadataRetry.UpdatedAt != terminalUpdateAt {
		t.Fatalf("finalization retry reran or left stale metadata: metadata=%q attempts=%d before=%v after=%+v err=%v", recoveryState, recoveryAttempts, terminalUpdateAt, completeAfterMetadataRetry, err)
	}
	var recoveryCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM code_facts_index_jobs WHERE kind='reconcile_recovery'`).Scan(&recoveryCount); err != nil || recoveryCount != 1 {
		t.Fatalf("replacement row count=%d err=%v, want one", recoveryCount, err)
	}
	updatedRevision, err := resumedIndex.catalog.GenerationRevision(ctx, "active-recovery")
	if err != nil || updatedRevision != newRevision {
		t.Fatalf("generation checkpoint=%q err=%v, want %q", updatedRevision, err, newRevision)
	}
	active, err := resumedIndex.catalog.Active(ctx)
	if err != nil || active.ID != "active-recovery" {
		t.Fatalf("active generation changed during replay: %+v err=%v", active, err)
	}
	for _, tc := range []struct{ query, path string }{{"NewAlpha", firstPath}, {"NewBeta", secondPath}} {
		result, err := resumedIndex.Search(ctx, &factsv1.SearchRequest{Query: tc.query, Limit: 5})
		if err != nil || !searchResponseContainsPath(result, tc.path) {
			t.Fatalf("replayed query %q response=%+v err=%v", tc.query, result, err)
		}
	}

	// A permanently failing job store must back off, expose degraded status,
	// and stop scheduling work when its lifecycle context is cancelled.
	writeProductionFixture(t, repoRoot, firstPath, "package demo\nfunc FinalAlpha() {}\n")
	runGit(t, repoRoot, "add", firstPath)
	runGit(t, repoRoot, "-c", "user.name=Code Facts Test", "-c", "user.email=code-facts@test.invalid", "commit", "--quiet", "-m", "another missed reconciliation")
	permanentIndex, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	permanentIndex.recoveryRetryBase = 50 * time.Millisecond
	permanentIndex.recoveryRetryMax = 100 * time.Millisecond
	permanentJob := indexcontrol.Job{ID: "permanent-source-job", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "active-recovery", Cursor: firstPath, Progress: 1, Total: 1, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := permanentIndex.jobs.Create(ctx, permanentJob); err != nil {
		t.Fatal(err)
	}
	persistentFailure := &failRecoveryProgressOnce{
		JobStore: permanentIndex.jobs, RecoveryStore: permanentIndex.jobs.(indexcontrol.RecoveryStore),
		jobID: "reconcile-recovery-" + strings.TrimPrefix(recoveryKey("active-recovery", []string{permanentJob.ID}), "manifest-replay:"),
		fired: make(chan struct{}), permanent: true,
	}
	permanentIndex.jobs = persistentFailure
	permanentCtx, cancelPermanent := context.WithCancel(ctx)
	if err := permanentIndex.bootstrap(permanentCtx); err != nil {
		cancelPermanent()
		t.Fatalf("permanent-failure bootstrap: %v", err)
	}
	select {
	case <-persistentFailure.fired:
	case <-time.After(5 * time.Second):
		cancelPermanent()
		t.Fatal("permanent-failure recovery did not start")
	}
	var attempts int
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := db.QueryRow(`SELECT retry_attempts FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, persistentFailure.jobID).Scan(&attempts); err == nil && attempts >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if attempts < 2 || attempts > 10 {
		cancelPermanent()
		t.Fatalf("permanent retry count=%d, want bounded retries in [2,10]", attempts)
	}
	permanentStatus, err := indexcontrol.NewSQLiteStatusReader(db, indexcontrol.NewSQLiteJobStore(db)).Status(ctx)
	if err != nil || !slices.Contains(permanentStatus.Degraded, "reconcile_recovery_retry") {
		cancelPermanent()
		t.Fatalf("permanent retry not visible as degraded: status=%+v err=%v", permanentStatus, err)
	}
	cancelPermanent()
	time.Sleep(250 * time.Millisecond)
	var settledAttempts, finalAttempts int
	if err := db.QueryRow(`SELECT retry_attempts FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, persistentFailure.jobID).Scan(&settledAttempts); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if err := db.QueryRow(`SELECT retry_attempts FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, persistentFailure.jobID).Scan(&finalAttempts); err != nil || finalAttempts != settledAttempts {
		t.Fatalf("retry continued after lifecycle cancellation: attempts=%d settled=%d err=%v", finalAttempts, settledAttempts, err)
	}
	interruptedPermanent, err := permanentIndex.jobs.Get(ctx, persistentFailure.jobID)
	if err != nil || interruptedPermanent.State != indexcontrol.JobInterrupted {
		t.Fatalf("lifecycle cancellation did not interrupt pending retry: job=%+v err=%v", interruptedPermanent, err)
	}
	var cancelledRetryAt int64
	if err := db.QueryRow(`SELECT retry_at_unix FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, persistentFailure.jobID).Scan(&cancelledRetryAt); err != nil || cancelledRetryAt != 0 {
		t.Fatalf("lifecycle cancellation left scheduled retry time=%d err=%v", cancelledRetryAt, err)
	}
}

func TestBootstrapReportsInterruptedJobStoreFailureWithoutStartingNewWork(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "bootstrap-failure.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repoRoot := t.TempDir()
	index, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := index.catalog.BeginGeneration(ctx, catalog.Generation{ID: "bootstrap-active", Policy: indexPolicy, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.UpsertFiles(ctx, "bootstrap-active", []catalog.SourceFile{{
		ID: "file:bootstrap", Path: "packages/bootstrap.go", Language: "go", Role: catalog.RoleImplementation,
		Scope: "repo", Authority: "authoritative", Owner: "test", Hash: "sha256:fixture", Size: 1, ModTime: now, Searchable: true,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.CompleteGeneration(ctx, "bootstrap-active", "fixture", "descriptor"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.Activate(ctx, "bootstrap-active"); err != nil {
		t.Fatal(err)
	}
	jobStore := index.jobs
	storeErr := errors.New("injected recovery store outage")
	index.jobs = failingRecoveryJobs{JobStore: jobStore, err: storeErr}
	if err := index.bootstrap(ctx); !errors.Is(err, storeErr) {
		t.Fatalf("Bootstrap error = %v, want recovery store error", err)
	}
	var generationCount, jobCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM code_facts_generations`).Scan(&generationCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM code_facts_index_jobs`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if generationCount != 1 || jobCount != 0 {
		t.Fatalf("bootstrap proceeded after recovery failure: generations=%d jobs=%d", generationCount, jobCount)
	}
	index.jobs = jobStore
	retryCtx, cancelRetry := context.WithCancel(ctx)
	if err := index.bootstrap(retryCtx); err != nil {
		cancelRetry()
		t.Fatalf("Bootstrap did not retry after recovery store recovered: %v", err)
	}
	if err := index.bootstrap(retryCtx); err != nil {
		cancelRetry()
		t.Fatalf("successful bootstrap is not idempotent: %v", err)
	}
	cancelRetry()
}

func TestManifestRecoveryRestartHonorsPersistedRetryDeadline(t *testing.T) {
	ctx := context.Background()
	repoRoot := t.TempDir()
	const path = "packages/demo/retry.go"
	writeProductionFixture(t, repoRoot, path, "package demo\nfunc BeforeRetry() {}\n")
	writeProductionFixture(t, repoRoot, "packages/proto/gen/descriptor/image.binpb", "descriptor-image")
	runGit(t, repoRoot, "init", "--quiet")
	runGit(t, repoRoot, "add", ".")
	runGit(t, repoRoot, "-c", "user.name=Code Facts Test", "-c", "user.email=code-facts@test.invalid", "commit", "--quiet", "-m", "initial")
	oldRevision := strings.TrimSpace(gitOutput(t, repoRoot, "rev-parse", "HEAD"))

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "retry-deadline.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	index, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.BeginGeneration(ctx, catalog.Generation{ID: "retry-generation", Policy: indexPolicy, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := index.refreshPath(ctx, "retry-generation", path); err != nil {
		t.Fatal(err)
	}
	if err := index.refreshPath(ctx, "retry-generation", "packages/proto/gen/descriptor/image.binpb"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.CompleteGeneration(ctx, "retry-generation", "fixture", "descriptor"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.Activate(ctx, "retry-generation"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.SetGenerationRevision(ctx, "retry-generation", oldRevision); err != nil {
		t.Fatal(err)
	}
	writeProductionFixture(t, repoRoot, path, "package demo\nfunc AfterRetry() {}\n")
	runGit(t, repoRoot, "add", path)
	runGit(t, repoRoot, "-c", "user.name=Code Facts Test", "-c", "user.email=code-facts@test.invalid", "commit", "--quiet", "-m", "changed")

	oldJob := indexcontrol.Job{ID: "retry-deadline-source", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "retry-generation", Cursor: path, Progress: 0, Total: 1, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := index.jobs.Create(ctx, oldJob); err != nil {
		t.Fatal(err)
	}
	jobID := "reconcile-recovery-" + strings.TrimPrefix(recoveryKey("retry-generation", []string{oldJob.ID}), "manifest-replay:")
	index.recoveryRetryBase, index.recoveryRetryMax = 4*time.Second, 4*time.Second
	retryCtx, cancelRetry := context.WithCancel(ctx)
	flaky := &failRecoveryProgressOnce{JobStore: index.jobs, RecoveryStore: index.jobs.(indexcontrol.RecoveryStore), jobID: jobID, fired: make(chan struct{})}
	index.jobs = flaky
	if err := index.bootstrap(retryCtx); err != nil {
		cancelRetry()
		t.Fatalf("first bootstrap: %v", err)
	}
	select {
	case <-flaky.fired:
	case <-time.After(5 * time.Second):
		cancelRetry()
		t.Fatal("first recovery attempt did not fail its progress write")
	}
	var attempts int
	var retryAt int64
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := db.QueryRow(`SELECT retry_attempts,retry_at_unix FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, jobID).Scan(&attempts, &retryAt); err == nil && retryAt > time.Now().Unix() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if attempts != 1 || retryAt <= time.Now().Unix() {
		cancelRetry()
		t.Fatalf("persisted retry schedule attempts=%d retry_at=%d, want one future retry", attempts, retryAt)
	}
	// Stop the in-memory timer to model process loss while retaining the durable
	// retry deadline. No recovery API or index data is altered.
	index.mu.Lock()
	timer := index.recoveryTimers[jobID]
	if timer != nil {
		timer.Stop()
		delete(index.recoveryTimers, jobID)
	}
	index.mu.Unlock()
	cancelRetry()

	restarted, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	restartedCtx, cancelRestarted := context.WithCancel(ctx)
	defer cancelRestarted()
	if err := restarted.bootstrap(restartedCtx); err != nil {
		t.Fatalf("restart bootstrap: %v", err)
	}
	restarted.mu.Lock()
	_, timerRestored := restarted.recoveryTimers[jobID]
	runningEarly := restarted.recoveryWorkers[jobID]
	restarted.mu.Unlock()
	if !timerRestored || runningEarly {
		t.Fatalf("restart did not honor persisted due time: timer=%v worker=%v", timerRestored, runningEarly)
	}
	var retryAtAfterRestart int64
	if err := db.QueryRow(`SELECT retry_at_unix FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, jobID).Scan(&retryAtAfterRestart); err != nil || retryAtAfterRestart != retryAt {
		t.Fatalf("restart changed due time: before=%d after=%d err=%v", retryAt, retryAtAfterRestart, err)
	}
	time.Sleep(200 * time.Millisecond)
	job, err := restarted.jobs.Get(ctx, jobID)
	if err != nil || job.State != indexcontrol.JobRunning || job.Total != 0 {
		t.Fatalf("retry started before persisted deadline: job=%+v err=%v", job, err)
	}
	deadline = time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		job, err = restarted.jobs.Get(ctx, jobID)
		if err == nil && job.State == indexcontrol.JobSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || job.State != indexcontrol.JobSucceeded {
		t.Fatalf("persisted retry did not resume at due time: job=%+v err=%v", job, err)
	}
	deadline = time.Now().Add(3 * time.Second)
	var recoveryState string
	for time.Now().Before(deadline) {
		_ = db.QueryRow(`SELECT state FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, jobID).Scan(&recoveryState)
		if recoveryState == "succeeded" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if recoveryState != "succeeded" {
		t.Fatalf("persisted recovery metadata did not finalize: state=%q", recoveryState)
	}
}

func TestBootstrapFinalizesTerminalRecoveryAfterRestartWithoutReplayingWork(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "terminal-finalization.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repoRoot := t.TempDir()
	writeProductionFixture(t, repoRoot, "packages/demo/terminal.go", "package demo\nfunc Terminal() {}\n")
	index, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.BeginGeneration(ctx, catalog.Generation{ID: "terminal-generation", Policy: indexPolicy, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := index.refreshPath(ctx, "terminal-generation", "packages/demo/terminal.go"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.CompleteGeneration(ctx, "terminal-generation", "fixture", "descriptor"); err != nil {
		t.Fatal(err)
	}
	if err := index.catalog.Activate(ctx, "terminal-generation"); err != nil {
		t.Fatal(err)
	}
	job := indexcontrol.Job{ID: "terminal-recovery", Kind: "reconcile_recovery", State: indexcontrol.JobRunning, Generation: "terminal-generation", Progress: 7, Total: 7, Cursor: "packages/demo/done.go", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	rootJob := indexcontrol.Job{ID: "terminal-source", Kind: "reconcile", State: indexcontrol.JobRunning, Generation: "terminal-generation", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := index.jobs.Create(ctx, rootJob); err != nil {
		t.Fatal(err)
	}
	rootJob.State = indexcontrol.JobFailed
	if err := index.jobs.Update(ctx, rootJob); err != nil {
		t.Fatal(err)
	}
	store := index.jobs.(indexcontrol.RecoveryStore)
	if _, _, err := store.EnsureRecovery(ctx, "terminal-finalization-key", job, []string{rootJob.ID}); err != nil {
		t.Fatal(err)
	}
	job.State = indexcontrol.JobSucceeded
	job.UpdatedAt = time.Now().UTC()
	if err := index.jobs.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	job, err = index.jobs.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	retryAt := time.Now().Add(2 * time.Second)
	if err := store.RecordRecoveryRetry(ctx, job.ID, "injected FinishRecovery error", retryAt, time.Now()); err != nil {
		t.Fatal(err)
	}

	restarted, err := newProductionIndex(db, repoRoot, NewAdmission())
	if err != nil {
		t.Fatal(err)
	}
	restartedCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := restarted.bootstrap(restartedCtx); err != nil {
		t.Fatalf("bootstrap with pending terminal finalization: %v", err)
	}
	restarted.mu.Lock()
	_, timerRestored := restarted.recoveryTimers[job.ID]
	workerEarly := restarted.recoveryWorkers[job.ID]
	restarted.mu.Unlock()
	if !timerRestored || workerEarly {
		t.Fatalf("terminal finalization did not restore persisted due time: timer=%v worker=%v", timerRestored, workerEarly)
	}
	current, err := restarted.jobs.Get(ctx, job.ID)
	if err != nil || current.State != indexcontrol.JobSucceeded || current.Progress != 7 || current.Total != 7 || current.Cursor != job.Cursor {
		t.Fatalf("bootstrap replayed or changed terminal work evidence: job=%+v err=%v", current, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var state string
	for time.Now().Before(deadline) {
		_ = db.QueryRow(`SELECT state FROM code_facts_index_job_recoveries WHERE replacement_job_id=?`, job.ID).Scan(&state)
		if state == "succeeded" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	final, err := restarted.jobs.Get(ctx, job.ID)
	if err != nil || state != "succeeded" || final.State != job.State || final.Progress != job.Progress || final.Total != job.Total || final.Cursor != job.Cursor || final.UpdatedAt != job.UpdatedAt {
		t.Fatalf("pending finalization did not complete metadata-only retry: state=%q job=%+v err=%v", state, final, err)
	}
}
