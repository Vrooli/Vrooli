package lifecycle

import (
	"context"
	"errors"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

func latestStartOperation(t *testing.T, home, scenario string) scenarioruntime.StartOperation {
	t.Helper()
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	op, err := store.GetLatestStartOperation(context.Background(), scenario, "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	return op
}

func stepStatuses(op scenarioruntime.StartOperation) map[string]string {
	out := map[string]string{}
	for _, step := range op.Steps() {
		out[step.Name] = step.Status
	}
	return out
}

func TestStartOperationRecorderSerializesConcurrentProgressEvents(t *testing.T) {
	ctx := context.Background()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: t.TempDir()})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: "alpha", Operation: lifecycleOperationStart})
	if err != nil {
		_ = store.Close()
		t.Fatalf("begin start operation: %v", err)
	}
	rec := &startOperationRecorder{store: store, op: op, scenario: "alpha", instanceSlug: "alpha"}
	const writers = 48
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			rec.Publish(ProgressEvent{
				Kind: EventDependencyCancelled, Scenario: "alpha", Dependency: "dependency-" + strconv.Itoa(index),
				DependencyKind: DependencyKindScenario, DependencyPolicy: "best-effort", Reason: "cancelled-" + strconv.Itoa(index),
				Index: index + 1, Total: writers,
			})
		}(i)
	}
	close(start)
	wg.Wait()
	if got := rec.op.Status; got != scenarioruntime.StartOperationStatusRunning {
		t.Fatalf("operation status after progress events = %q, want running", got)
	}
	if len(rec.steps) != 1 || rec.steps[0].Evidence["dependency_outcome"] != "cancelled" {
		t.Fatalf("dependency progress evidence = %+v", rec.steps)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close runtime registry: %v", err)
	}
}

type stopOutcomeWriteFailureState struct{ failed bool }

type stopOutcomeFailOnceStore struct {
	scenarioRuntimeStore
	state *stopOutcomeWriteFailureState
}

func (s *stopOutcomeFailOnceStore) UpdateStartOperation(ctx context.Context, op scenarioruntime.StartOperation) (scenarioruntime.StartOperation, error) {
	if op.Operation == lifecycleOperationStop && op.IsTerminal() && !s.state.failed {
		s.state.failed = true
		return scenarioruntime.StartOperation{}, errors.New("fixture terminal write failure")
	}
	return s.scenarioRuntimeStore.UpdateStartOperation(ctx, op)
}

func TestRuntimeIdentityStepPersistsExactServingProvenance(t *testing.T) {
	rec := &startOperationRecorder{op: scenarioruntime.StartOperation{}}
	evidence := map[string]string{
		"runtime_instance_id":       "browser-live-4",
		"selected_release_id":       "release-current",
		"served_release_id":         "release-current",
		"expected_build_identity":   "sha256:release-current",
		"served_build_identity":     "sha256:release-current",
		"served_start_operation_id": "start-42",
	}
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	rec.completeStepWithEvidence(scenarioruntime.StartStepRuntimeIdentity, at, evidence)
	var durable scenarioruntime.StartOperation
	durable.WithSteps(rec.steps)
	steps := durable.Steps()
	if len(steps) != 1 || steps[0].Name != scenarioruntime.StartStepRuntimeIdentity || steps[0].Status != scenarioruntime.StartStepDone {
		t.Fatalf("runtime identity receipt steps = %+v", steps)
	}
	for key, want := range evidence {
		if got := steps[0].Evidence[key]; got != want {
			t.Errorf("evidence[%q] = %q, want %q", key, got, want)
		}
	}
}

func TestFailedRuntimeIdentityStepPersistsExactRollbackReceipt(t *testing.T) {
	at := time.Date(2026, 11, 16, 12, 5, 0, 0, time.UTC)
	rec := &startOperationRecorder{steps: []scenarioruntime.StartOperationStep{{
		Name: scenarioruntime.StartStepRuntimeIdentity, Status: scenarioruntime.StartStepRunning, StartedAt: at,
		Evidence: map[string]string{"selected_release_id": "candidate"},
	}}}
	rec.failRuntimeIdentityStep(at.Add(time.Second), true, "prior", "start-rollback", "")
	var durable scenarioruntime.StartOperation
	durable.WithSteps(rec.steps)
	steps := durable.Steps()
	if len(steps) != 1 || steps[0].Status != scenarioruntime.StartStepFailed {
		t.Fatalf("failed identity receipt = %+v", steps)
	}
	if got := steps[0].Evidence["selected_release_id"]; got != "candidate" {
		t.Fatalf("candidate evidence = %q, want candidate", got)
	}
	if got := steps[0].Evidence["rollback_attempted"]; got != "true" {
		t.Fatalf("rollback attempted = %q, want true", got)
	}
	if got := steps[0].Evidence["rollback_release_id"]; got != "prior" {
		t.Fatalf("rollback release = %q, want prior", got)
	}
	if got := steps[0].Evidence["rollback_operation_id"]; got != "start-rollback" {
		t.Fatalf("rollback operation = %q, want exact operation", got)
	}
}

func TestOperationFailureClassifierUsesClosedStageAndCategoryVocabulary(t *testing.T) {
	tests := []struct {
		name, currentStep string
		err               error
		stage             lifecycleFailureStage
		category          lifecycleFailureCategory
	}{
		{"preparation execution", "", errors.New("invalid manifest"), lifecycleFailureStagePreparation, lifecycleFailureExecution},
		{"phase execution", startStepDevelop, errors.New("command failed"), lifecycleFailureStageDevelop, lifecycleFailureExecution},
		{"cancellation", startStepHealth, context.Canceled, lifecycleFailureStageHealth, lifecycleFailureCancelled},
		{"timeout", startStepSetup, context.DeadlineExceeded, lifecycleFailureStageSetup, lifecycleFailureTimedOut},
		{"restart cleanup", startStepStop, errors.New("cleanup failed"), lifecycleFailureStageRuntimeCleanup, lifecycleFailureCleanup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stage, category := classifyOperationFailure(tt.currentStep, tt.err)
			if stage != tt.stage || category != tt.category {
				t.Fatalf("classifyOperationFailure(%q, %v) = (%q, %q), want (%q, %q)", tt.currentStep, tt.err, stage, category, tt.stage, tt.category)
			}
		})
	}
}

func TestFailedOperationStepAddsTypedEvidenceWithoutReplacingExistingEvidence(t *testing.T) {
	at := time.Date(2026, 11, 16, 12, 5, 0, 0, time.UTC)
	rec := &startOperationRecorder{steps: []scenarioruntime.StartOperationStep{{
		Name: startStepDevelop, Status: scenarioruntime.StartStepRunning, StartedAt: at,
		Evidence: map[string]string{"component": "api", "command": "make run"},
	}}}
	rec.failRunningStepsWithEvidence(at.Add(time.Second), lifecycleFailureStageDevelop, lifecycleFailureExecution)
	step := rec.steps[0]
	if step.Status != scenarioruntime.StartStepFailed || step.EndedAt == nil {
		t.Fatalf("failed step = %+v", step)
	}
	want := map[string]string{
		"component": "api", "command": "make run",
		"stage": string(lifecycleFailureStageDevelop), "category": string(lifecycleFailureExecution),
	}
	for key, value := range want {
		if got := step.Evidence[key]; got != value {
			t.Errorf("evidence[%q] = %q, want %q", key, got, value)
		}
	}
}

func TestDependencyStartGetsIndependentOperationAndFenceOwnership(t *testing.T) {
	parentRecorder := &startOperationRecorder{op: scenarioruntime.StartOperation{OperationID: "parent-start"}}
	parentFence := &providerFence{operationID: "parent-fence"}
	prior := &scenarioruntime.StartOperation{OperationID: "prior-parent"}
	opts := clearDependencyOperationOwnership(StartOptions{
		Operation: lifecycleOperationRestart, startRecorder: parentRecorder,
		lifecycleOperationID: "parent-start", providerFenceOperationID: "parent-fence",
		lifecycleLogRunID: "parent-log-run",
		providerFence:     parentFence, priorStartOperation: prior,
		priorStartOperationErr: errors.New("parent snapshot error"),
		InstanceStorageRoot:    "/sandbox/state/alpha",
	})
	if opts.Operation != lifecycleOperationRestart {
		t.Fatalf("dependency operation kind = %q, want inherited restart semantics", opts.Operation)
	}
	if opts.startRecorder != nil || opts.lifecycleOperationID != "" || opts.lifecycleLogRunID != "" || opts.providerFenceOperationID != "" || opts.providerFence != nil || opts.priorStartOperation != nil || opts.priorStartOperationErr != nil || opts.InstanceStorageRoot != "" {
		t.Fatalf("dependency inherited parent operation ownership: %+v", opts)
	}
}

// TestStartWritesOperationRecord proves a real successful start leaves a
// succeeded record with done steps, a verdict, and phase-duration history.
func TestStartWritesOperationRecord(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root := t.TempDir()
	home := t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner := newNativeFixtureRunner(t, root, home, io.Discard)
	cleanupRunner(t, runner, "alpha", StopOptions{})

	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start: %v", err)
	}

	op := latestStartOperation(t, home, "alpha")
	if op.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("status = %q, want succeeded (op=%+v)", op.Status, op)
	}
	if op.Verdict != "healthy" {
		t.Fatalf("verdict = %q, want healthy", op.Verdict)
	}
	if op.Operation != "start" {
		t.Fatalf("operation = %q, want start", op.Operation)
	}
	if op.InitiatorPID == nil {
		t.Fatal("initiator pid must be recorded")
	}
	if op.FinishedAt == nil {
		t.Fatal("finished_at must be set on success")
	}
	statuses := stepStatuses(op)
	for _, step := range []string{startStepSetup, startStepDevelop, startStepHealth} {
		if statuses[step] != scenarioruntime.StartStepDone {
			t.Fatalf("step %s = %q, want done (steps=%v)", step, statuses[step], statuses)
		}
	}

	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	estimates, err := store.PhaseDurationEstimates(context.Background(), "alpha", "")
	if err != nil {
		t.Fatalf("PhaseDurationEstimates: %v", err)
	}
	for _, phase := range []string{startStepSetup, startStepDevelop, startStepHealth} {
		if _, ok := estimates[phase]; !ok {
			t.Fatalf("phase %s has no recorded duration (estimates=%v)", phase, estimates)
		}
	}

	// A warm second start (reuse) also records a succeeded operation.
	if _, err := runner.Start("alpha", StartOptions{}); err != nil {
		t.Fatalf("Start(warm): %v", err)
	}
	warm := latestStartOperation(t, home, "alpha")
	if warm.OperationID == op.OperationID {
		t.Fatal("warm start must create a new operation record")
	}
	if warm.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("warm status = %q, want succeeded", warm.Status)
	}

	// Restart records operation=restart including the stop step.
	if _, err := runner.Restart("alpha", StartOptions{}); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	restart := latestStartOperation(t, home, "alpha")
	if restart.Operation != lifecycleOperationRestart {
		t.Fatalf("restart operation = %q, want restart", restart.Operation)
	}
	if got := stepStatuses(restart)[startStepStop]; got != scenarioruntime.StartStepDone {
		t.Fatalf("restart stop step = %q, want done", got)
	}
}

func TestStopWritesSucceededOperationRecord(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixture(t, root, "alpha")
	runner, err := NewRunner(root, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	if err := runner.Stop("alpha", StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	op := latestStartOperation(t, home, "alpha")
	if op.Operation != lifecycleOperationStop || op.Status != scenarioruntime.StartOperationStatusSucceeded || op.Verdict != "stopped" || op.FinishedAt == nil {
		t.Fatalf("stop operation = %+v, want succeeded stop with terminal time", op)
	}
	steps := op.Steps()
	if len(steps) != 1 || steps[0].Name != startStepStop || steps[0].Status != scenarioruntime.StartStepDone || steps[0].Evidence["runtime_cleanup"] != "completed" {
		t.Fatalf("stop steps = %+v, want completed cleanup evidence", steps)
	}
}

func TestStopWritesFailedOperationWithStageAndCategory(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	failure := errors.New("process records unavailable")
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.readScenarioRecords = func(string, string) ([]process.Record, error) { return nil, failure }
	})
	if err := runner.Stop("alpha", StopOptions{}); !errors.Is(err, failure) {
		t.Fatalf("Stop error = %v, want %v", err, failure)
	}
	op := latestStartOperation(t, home, "alpha")
	if op.Operation != lifecycleOperationStop || op.Status != scenarioruntime.StartOperationStatusFailed || op.FinishedAt == nil || op.Error == "" {
		t.Fatalf("failed stop operation = %+v", op)
	}
	steps := op.Steps()
	if len(steps) != 1 || steps[0].Name != startStepStop || steps[0].Status != scenarioruntime.StartStepFailed || steps[0].Evidence["stage"] != string(lifecycleFailureStageRuntimeCleanup) || steps[0].Evidence["category"] != string(lifecycleFailureCleanup) {
		t.Fatalf("failed stop steps = %+v, want typed stage and category", steps)
	}
}

func TestStopRequiresDurableOperationAdmissionBeforeCleanup(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	cleanupCalled := false
	runner := newLifecycleRunnerForTest(t, root, home, func(deps *lifecycleDeps) {
		deps.runtimeRegistry = func(context.Context, string) (scenarioRuntimeStore, error) {
			return nil, errors.New("registry unavailable")
		}
		deps.readScenarioRecords = func(string, string) ([]process.Record, error) {
			cleanupCalled = true
			return nil, nil
		}
	})
	if err := runner.Stop("alpha", StopOptions{}); err == nil || !strings.Contains(err.Error(), "requires a durable lifecycle-operation record") {
		t.Fatalf("Stop error = %v, want durable admission failure", err)
	}
	if cleanupCalled {
		t.Fatal("stop cleanup began without durable operation admission")
	}
}

func TestStopRetriesFailedTerminalWriteBeforeReturning(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	state := &stopOutcomeWriteFailureState{}
	runner := newLifecycleRunnerForTest(t, root, home, nil)
	openStore := runner.runtimeDeps().runtimeRegistry
	runner.deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) {
		store, err := openStore(ctx, home)
		if err != nil {
			return nil, err
		}
		return &stopOutcomeFailOnceStore{scenarioRuntimeStore: store, state: state}, nil
	}
	if err := runner.Stop("alpha", StopOptions{}); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !state.failed {
		t.Fatal("fixture did not exercise terminal-write recovery")
	}
	op := latestStartOperation(t, home, "alpha")
	if op.Operation != lifecycleOperationStop || op.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("stop outcome after retry = %+v, want durable succeeded record", op)
	}
}

// TestRecorderStopStepMatchesInstanceSlug proves the recorder opens its stop
// step for exactly its own instance: stop events carry the INSTANCE slug
// (scenario@variant for non-live), so a variant's own stop is recorded and a
// dependency's stop never opens the top-level record's stop step.
func TestRecorderStopStepMatchesInstanceSlug(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()

	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: "alpha", Variant: "shadow"})
	if err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	rec := &startOperationRecorder{
		runner: &Runner{}, store: store, op: op, scenario: "alpha",
		instanceSlug: scenarioruntime.InstanceKey{Scenario: "alpha", Variant: "shadow"}.Slug(),
	}
	at := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	// A dependency's stop must not open this record's stop step.
	rec.Publish(ProgressEvent{Kind: EventStopStarted, Scenario: "some-dependency", At: at})
	if got := stepStatuses(rec.op); got[startStepStop] != "" {
		t.Fatalf("dependency stop opened the stop step: %v", got)
	}
	// The bare scenario slug is not this instance either (live vs shadow).
	rec.Publish(ProgressEvent{Kind: EventStopStarted, Scenario: "alpha", At: at})
	if got := stepStatuses(rec.op); got[startStepStop] != "" {
		t.Fatalf("live-instance stop opened the shadow record's stop step: %v", got)
	}
	// This instance's own stop (restart's leading step / mid-plan stop) is.
	rec.Publish(ProgressEvent{Kind: EventStopStarted, Scenario: "alpha@shadow", At: at})
	if got := stepStatuses(rec.op); got[startStepStop] != scenarioruntime.StartStepRunning {
		t.Fatalf("own stop step = %q, want running (%v)", got[startStepStop], got)
	}

	persisted, err := store.GetLatestStartOperation(ctx, "alpha", "shadow")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if got := stepStatuses(persisted)[startStepStop]; got != scenarioruntime.StartStepRunning {
		t.Fatalf("persisted stop step = %q, want running", got)
	}
}

func TestResourceDependencyProgressIsPersistedForStatusAndWait(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	rec := &startOperationRecorder{store: store, op: op, scenario: "alpha", instanceSlug: "alpha"}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	rec.Publish(ProgressEvent{Kind: EventOperationStarted, Scenario: "alpha", At: at})
	rec.Publish(ProgressEvent{Kind: EventResourceReused, Scenario: "alpha", Dependency: "postgres", Index: 2, Total: 4, At: at.Add(time.Second)})

	persisted, err := store.GetLatestStartOperation(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if persisted.CurrentStep != startStepDependencies || persisted.DependencyCurrent != "postgres" || persisted.DependencyIndex != 2 || persisted.DependencyTotal != 4 {
		t.Fatalf("persisted resource dependency progress = step %q dependency %q %d/%d", persisted.CurrentStep, persisted.DependencyCurrent, persisted.DependencyIndex, persisted.DependencyTotal)
	}
	if got := stepStatuses(persisted)[startStepDependencies]; got != scenarioruntime.StartStepRunning {
		t.Fatalf("dependency step status = %q, want running", got)
	}
	view := EvaluateStartOperation(persisted, func(int) bool { return true }, at.Add(2*time.Second), nil)
	if view.DependencyCurrent != "postgres" || view.DependencyIndex != 2 || view.DependencyTotal != 4 {
		t.Fatalf("wait view lost resource dependency progress: %+v", view)
	}
}

func TestDependencyCancellationPersistsStableOutcomeEvidence(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: "alpha"})
	if err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	rec := &startOperationRecorder{store: store, op: op, scenario: "alpha", instanceSlug: "alpha"}
	at := time.Date(2026, 12, 7, 12, 5, 0, 0, time.UTC)
	rec.Publish(ProgressEvent{Kind: EventOperationStarted, Scenario: "alpha", At: at})
	rec.Publish(ProgressEvent{
		Kind: EventDependencyCancelled, Scenario: "alpha", Dependency: "ollama", DependencyKind: DependencyKindResource,
		DependencyPolicy: "try_start", Reason: context.Canceled.Error(), Index: 1, Total: 2, At: at.Add(time.Second),
	})
	rec.Publish(ProgressEvent{Kind: EventOperationFailed, Scenario: "alpha", Err: context.Canceled, At: at.Add(2 * time.Second)})

	persisted, err := store.GetLatestStartOperation(ctx, "alpha", "")
	if err != nil {
		t.Fatalf("GetLatestStartOperation: %v", err)
	}
	if persisted.DependencyCurrent != "ollama" || persisted.DependencyIndex != 1 || persisted.DependencyTotal != 2 {
		t.Fatalf("persisted dependency identity = %q %d/%d, want ollama 1/2", persisted.DependencyCurrent, persisted.DependencyIndex, persisted.DependencyTotal)
	}
	var dependencyStep *scenarioruntime.StartOperationStep
	for _, step := range persisted.Steps() {
		if step.Name == startStepDependencies {
			stepCopy := step
			dependencyStep = &stepCopy
		}
	}
	if dependencyStep == nil {
		t.Fatal("dependency step was not persisted")
	}
	if dependencyStep.Status != scenarioruntime.StartStepFailed || dependencyStep.Evidence["stage"] != string(lifecycleFailureStageDependencies) || dependencyStep.Evidence["category"] != string(lifecycleFailureCancelled) {
		t.Fatalf("dependency cancellation failure evidence = %+v, want failed/dependencies/cancelled", dependencyStep)
	}
	for key, want := range map[string]string{
		"dependency_outcome": "cancelled",
		"dependency_kind":    "resource",
		"dependency_policy":  "try_start",
		"dependency_cause":   context.Canceled.Error(),
	} {
		if got := dependencyStep.Evidence[key]; got != want {
			t.Errorf("dependency evidence[%q] = %q, want %q", key, got, want)
		}
	}
	view := EvaluateStartOperation(persisted, func(int) bool { return true }, at.Add(3*time.Second), nil)
	if len(view.Steps) != 1 || view.Steps[0].Evidence["dependency_outcome"] != "cancelled" {
		t.Fatalf("query view lost cancellation evidence: %+v", view.Steps)
	}
}

func TestOperationFailureAfterCallerCancellationPersistsAbandonedWithoutWatcher(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	home := t.TempDir()
	runner, err := NewRunner(home, home, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatalf("open runtime registry: %v", err)
	}
	defer store.Close()
	op, err := store.BeginStartOperation(context.Background(), scenarioruntime.StartOperation{
		Scenario: "alpha", Operation: lifecycleOperationRestart,
	})
	if err != nil {
		t.Fatalf("BeginStartOperation: %v", err)
	}
	rec := &startOperationRecorder{
		runner: runner, ctx: ctx, store: store, op: op, scenario: "alpha", instanceSlug: "alpha",
	}
	at := time.Now().UTC()
	rec.Publish(ProgressEvent{Kind: EventPhaseStarted, Scenario: "alpha", Phase: startStepProviderFence, At: at})
	cancel()
	rec.Publish(ProgressEvent{
		Kind: EventOperationFailed, Scenario: "alpha", Err: context.Canceled,
		FailureStage: lifecycleFailureStageProviderFence, FailureCategory: lifecycleFailureCancelled,
		At: at.Add(time.Second),
	})
	rec.close()

	persisted := latestStartOperation(t, home, "alpha")
	if persisted.Status != scenarioruntime.StartOperationStatusAbandoned || persisted.Error != "restart cancelled" {
		t.Fatalf("operation = %+v, want abandoned/restart cancelled", persisted)
	}
	steps := persisted.Steps()
	if len(steps) != 1 || steps[0].Name != startStepProviderFence || steps[0].Evidence["category"] != string(lifecycleFailureAbandoned) {
		t.Fatalf("steps = %+v, want provider-fence cancellation classified as abandoned", steps)
	}
}

func TestStartOperationContextCancellationMarksAbandoned(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner, err := NewRunner(t.TempDir(), t.TempDir(), io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	rec, err := runner.beginStartOperationRecord("alpha", StartOptions{Context: ctx})
	if err != nil {
		t.Fatalf("beginStartOperationRecord: %v", err)
	}
	if rec == nil {
		t.Fatal("beginStartOperationRecord returned nil")
	}
	at := time.Now().UTC()
	rec.Publish(ProgressEvent{
		Kind: EventRuntimeIdentitySelected, Scenario: "alpha", At: at,
		RuntimeInstanceID: "alpha-live-1", RuntimeReleaseID: "release-1",
	})
	rec.Publish(ProgressEvent{Kind: EventPhaseStarted, Scenario: "alpha", Phase: startStepSetup, At: at.Add(time.Second)})
	cancel()
	select {
	case <-rec.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("context cancellation did not mark the operation")
	}
	op := latestStartOperation(t, runner.Home, "alpha")
	if op.Status != scenarioruntime.StartOperationStatusAbandoned || op.Error != "start cancelled" {
		t.Fatalf("operation = %+v, want abandoned/start cancelled", op)
	}
	var setupStep *scenarioruntime.StartOperationStep
	for _, step := range op.Steps() {
		if step.Name == startStepSetup {
			stepCopy := step
			setupStep = &stepCopy
		}
	}
	if setupStep == nil || setupStep.Status != scenarioruntime.StartStepFailed {
		t.Fatalf("abandoned setup step = %+v, want failed step", setupStep)
	}
	if setupStep.Evidence["stage"] != string(lifecycleFailureStageSetup) || setupStep.Evidence["category"] != string(lifecycleFailureAbandoned) {
		t.Fatalf("abandoned setup evidence = %+v, want stable stage/category", setupStep.Evidence)
	}
	var identityStep *scenarioruntime.StartOperationStep
	for _, step := range op.Steps() {
		if step.Name == scenarioruntime.StartStepRuntimeIdentity {
			stepCopy := step
			identityStep = &stepCopy
		}
	}
	if identityStep == nil || identityStep.Evidence["runtime_instance_id"] != "alpha-live-1" {
		t.Fatalf("abandoned runtime identity evidence = %+v, want original selected instance evidence retained", identityStep)
	}
	rec.close()
}

// TestFailedStartWritesFailedOperationRecord proves a health-failing start
// leaves a failed record carrying the error.
func TestFailedStartWritesFailedOperationRecord(t *testing.T) {
	if runtime.GOOS != "linux" {
		testkitgo.SkipPlatform(t, "lifecycle process management currently targets linux")
	}
	root := t.TempDir()
	home := t.TempDir()
	manifest := lifecycleFixtureManifest("alpha")
	// Break the declared component command so the start fails fast.
	component := manifest.Components["api"]
	component.Run.Argv = []string{"false"}
	manifest.Components["api"] = component
	writeLifecycleFixtureManifest(t, root, manifest)
	runner := newNativeFixtureRunner(t, root, home, io.Discard)
	cleanupRunner(t, runner, "alpha", StopOptions{})

	if _, err := runner.Start("alpha", StartOptions{}); err == nil {
		t.Fatal("expected start to fail")
	}
	op := latestStartOperation(t, home, "alpha")
	if op.Status != scenarioruntime.StartOperationStatusFailed {
		t.Fatalf("status = %q, want failed", op.Status)
	}
	if op.Error == "" {
		t.Fatal("failed record must carry the error")
	}
	if got := stepStatuses(op)[startStepDevelop]; got != scenarioruntime.StartStepFailed {
		t.Fatalf("develop step = %q, want failed", got)
	}
	for _, step := range op.Steps() {
		if step.Name != startStepDevelop {
			continue
		}
		if step.Evidence["stage"] != string(lifecycleFailureStageDevelop) || step.Evidence["category"] != string(lifecycleFailureExecution) {
			t.Fatalf("failed develop step evidence = %+v, want typed stage/category", step.Evidence)
		}
	}
}

// --- EvaluateStartOperation (reader view) ---

func runningOperationFixture(startedAt time.Time) scenarioruntime.StartOperation {
	pid := 12345
	op := scenarioruntime.StartOperation{
		OperationID:  "startop-1",
		Scenario:     "alpha",
		Variant:      "live",
		Operation:    "start",
		Status:       scenarioruntime.StartOperationStatusRunning,
		InitiatorPID: &pid,
		StartedAt:    startedAt,
	}
	return op
}

func TestEvaluateStartOperationAbandonsDeadInitiator(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 1, 0, 0, time.UTC)
	op := runningOperationFixture(now.Add(-time.Minute))

	view := EvaluateStartOperation(op, func(int) bool { return false }, now, nil)
	if view.Status != scenarioruntime.StartOperationStatusAbandoned {
		t.Fatalf("status = %q, want abandoned for dead initiator", view.Status)
	}
	if !view.Terminal() || view.RecommendedNextCheckSeconds != 0 {
		t.Fatalf("abandoned must be terminal with next-check 0, got %+v", view)
	}
	if view.ElapsedSeconds != 60 {
		t.Fatalf("elapsed = %d, want 60", view.ElapsedSeconds)
	}

	// Unknown initiator PID is also not trusted.
	op.InitiatorPID = nil
	view = EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if view.Status != scenarioruntime.StartOperationStatusAbandoned {
		t.Fatalf("status = %q, want abandoned for unknown initiator", view.Status)
	}
}

func TestEvaluateStartOperationSurfacesInitiatorPID(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 1, 0, 0, time.UTC)
	op := runningOperationFixture(now.Add(-time.Minute))

	// The PID is the reader's link between an in-flight operation and the
	// "already running (held by pid N)" lock error, so it must survive
	// evaluation in both directions — live initiator and dead one.
	view := EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if view.InitiatorPID != 12345 {
		t.Fatalf("initiator pid = %d, want 12345", view.InitiatorPID)
	}
	view = EvaluateStartOperation(op, func(int) bool { return false }, now, nil)
	if view.InitiatorPID != 12345 {
		t.Fatalf("abandoned view dropped the initiator pid: %d", view.InitiatorPID)
	}

	op.InitiatorPID = nil
	view = EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if view.InitiatorPID != 0 {
		t.Fatalf("absent initiator pid = %d, want 0", view.InitiatorPID)
	}
}

func TestEvaluateStartOperationSurfacesProviderFenceIdentity(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 1, 0, 0, time.UTC)
	op := runningOperationFixture(now.Add(-time.Minute))
	op.FenceOperationID = "restart-instance-1"

	view := EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if view.FenceOperationID != op.FenceOperationID {
		t.Fatalf("provider fence identity = %q, want %q", view.FenceOperationID, op.FenceOperationID)
	}
	if !strings.Contains(view.InFlightSummary(), "provider fence restart-instance-1") {
		t.Fatalf("in-flight summary = %q, want linked provider fence", view.InFlightSummary())
	}
}

func TestInFlightSummaryReportsRunningOperationOnly(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 1, 0, 0, time.UTC)
	alive := func(int) bool { return true }

	op := runningOperationFixture(now.Add(-time.Minute))
	op.CurrentStep = startStepSetup
	view := EvaluateStartOperation(op, alive, now, nil)
	summary := view.InFlightSummary()
	for _, want := range []string{"start in progress", "pid 12345", "setup step", "60s elapsed"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary %q missing %q", summary, want)
		}
	}

	// A dependency-step operation names the dependency instead of the step.
	op.CurrentStep = startStepDependencies
	op.DependencyCurrent = "postgres"
	op.DependencyIndex = 2
	op.DependencyTotal = 3
	view = EvaluateStartOperation(op, alive, now, nil)
	if summary := view.InFlightSummary(); !strings.Contains(summary, "dependency postgres (2/3)") {
		t.Fatalf("summary %q missing dependency detail", summary)
	}

	// Terminal operations are not in flight and must render nothing: a
	// succeeded corpse reported as activity is the same lie in reverse.
	for _, status := range []scenarioruntime.StartOperationStatus{
		scenarioruntime.StartOperationStatusSucceeded,
		scenarioruntime.StartOperationStatusFailed,
		scenarioruntime.StartOperationStatusAbandoned,
	} {
		terminal := runningOperationFixture(now.Add(-time.Minute))
		terminal.Status = status
		if summary := EvaluateStartOperation(terminal, alive, now, nil).InFlightSummary(); summary != "" {
			t.Fatalf("terminal %q rendered in-flight summary %q", status, summary)
		}
	}

	// A running record whose initiator is dead evaluates to abandoned, so it
	// must not be advertised as in flight either.
	dead := runningOperationFixture(now.Add(-time.Minute))
	if summary := EvaluateStartOperation(dead, func(int) bool { return false }, now, nil).InFlightSummary(); summary != "" {
		t.Fatalf("dead-initiator record rendered in-flight summary %q", summary)
	}
}

func TestEvaluateStartOperationClassifiesLiveStall(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 1, 0, 0, time.UTC)
	op := runningOperationFixture(now.Add(-10 * time.Minute))
	op.CurrentStep = startStepProviderFence
	op.UpdatedAt = now.Add(-tuning.SetupProgressStaleThreshold())
	view := EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if !view.Stalled {
		t.Fatal("live operation without recent progress was not classified as stalled")
	}
	if !strings.Contains(view.StallReason, "no lifecycle progress") || !strings.Contains(view.StallReason, "provider_fence") {
		t.Fatalf("stall reason = %q", view.StallReason)
	}
	if view.ETAKnown || view.RecommendedNextCheckSeconds != recommendedNextCheckUnknown {
		t.Fatalf("stalled owner reported a misleading ETA/check interval: %+v", view)
	}
	if !strings.Contains(view.InFlightSummary(), "stalled:") {
		t.Fatalf("summary = %q, want stalled detail", view.InFlightSummary())
	}

	op.UpdatedAt = now.Add(-tuning.SetupProgressStaleThreshold() + time.Second)
	view = EvaluateStartOperation(op, func(int) bool { return true }, now, nil)
	if view.Stalled {
		t.Fatal("recently updated operation was classified as stalled")
	}

	// A legacy restart can have no stage recorded at all. Even with complete
	// phase history, elapsed time must not be presented as a fresh ETA once the
	// live owner has made no progress for the stall threshold.
	legacy := runningOperationFixture(now.Add(-10 * time.Minute))
	legacy.Operation = "restart"
	legacy.UpdatedAt = now.Add(-tuning.SetupProgressStaleThreshold())
	view = EvaluateStartOperation(legacy, func(int) bool { return true }, now, map[string]time.Duration{
		startStepSetup: time.Minute, startStepDevelop: time.Minute, startStepHealth: time.Minute,
	})
	if !view.Stalled || view.ETAKnown || view.ETASeconds != 0 || view.RecommendedNextCheckSeconds != recommendedNextCheckUnknown {
		t.Fatalf("legacy no-stage stall reported an ETA: %+v", view)
	}
	if !strings.Contains(view.StallReason, "no current stage recorded") {
		t.Fatalf("legacy stall reason lacks stage evidence: %q", view.StallReason)
	}
}

func TestEvaluateStartOperationRunningETAAndNextCheck(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 0, 30, 0, time.UTC)
	alive := func(int) bool { return true }

	// No history → ETA unknown → next check 30.
	op := runningOperationFixture(now.Add(-30 * time.Second))
	view := EvaluateStartOperation(op, alive, now, nil)
	if view.Status != scenarioruntime.StartOperationStatusRunning {
		t.Fatalf("status = %q, want running", view.Status)
	}
	if view.ETAKnown {
		t.Fatal("ETA must be unknown without history")
	}
	if view.RecommendedNextCheckSeconds != 30 {
		t.Fatalf("next check = %d, want 30 for unknown ETA", view.RecommendedNextCheckSeconds)
	}

	// Full history, develop currently running for 10s of an estimated 20s:
	// remaining = (20-10) + health 15 = 25s.
	developStart := now.Add(-10 * time.Second)
	op.CurrentStep = startStepDevelop
	setupEnd := developStart
	op.WithSteps([]scenarioruntime.StartOperationStep{
		{Name: startStepSetup, Status: scenarioruntime.StartStepDone, StartedAt: now.Add(-30 * time.Second), EndedAt: &setupEnd},
		{Name: startStepDevelop, Status: scenarioruntime.StartStepRunning, StartedAt: developStart},
	})
	estimates := map[string]time.Duration{
		startStepSetup:   40 * time.Second,
		startStepDevelop: 20 * time.Second,
		startStepHealth:  15 * time.Second,
	}
	view = EvaluateStartOperation(op, alive, now, estimates)
	if !view.ETAKnown || view.ETASeconds != 25 {
		t.Fatalf("eta = (%v, %d), want (true, 25)", view.ETAKnown, view.ETASeconds)
	}
	if view.RecommendedNextCheckSeconds != 25 {
		t.Fatalf("next check = %d, want 25 (remaining within clamp)", view.RecommendedNextCheckSeconds)
	}

	// Clamping: tiny remaining clamps to 5, huge clamps to 60.
	estimates[startStepDevelop] = 1 * time.Second
	estimates[startStepHealth] = 1 * time.Second
	view = EvaluateStartOperation(op, alive, now, estimates)
	if view.RecommendedNextCheckSeconds != recommendedNextCheckMin {
		t.Fatalf("next check = %d, want clamp min %d", view.RecommendedNextCheckSeconds, recommendedNextCheckMin)
	}
	estimates[startStepHealth] = 10 * time.Minute
	view = EvaluateStartOperation(op, alive, now, estimates)
	if view.RecommendedNextCheckSeconds != recommendedNextCheckMax {
		t.Fatalf("next check = %d, want clamp max %d", view.RecommendedNextCheckSeconds, recommendedNextCheckMax)
	}

	// A plain start that has not entered setup excludes setup from the ETA
	// (it may be skipped); a restart includes it, and missing develop history
	// makes the whole ETA unknown.
	fresh := runningOperationFixture(now.Add(-time.Second))
	view = EvaluateStartOperation(fresh, alive, now, map[string]time.Duration{
		startStepDevelop: 20 * time.Second,
		startStepHealth:  10 * time.Second,
	})
	if !view.ETAKnown || view.ETASeconds != 30 {
		t.Fatalf("fresh start eta = (%v, %d), want (true, 30) excluding unstarted setup", view.ETAKnown, view.ETASeconds)
	}
	fresh.Operation = "restart"
	view = EvaluateStartOperation(fresh, alive, now, map[string]time.Duration{
		startStepDevelop: 20 * time.Second,
		startStepHealth:  10 * time.Second,
	})
	if view.ETAKnown {
		t.Fatal("restart without setup history must render unknown ETA")
	}
}

func TestEvaluateStartOperationTerminalStates(t *testing.T) {
	now := time.Date(2026, 7, 1, 12, 5, 0, 0, time.UTC)
	finished := now.Add(-time.Minute)
	op := runningOperationFixture(now.Add(-2 * time.Minute))
	op.Status = scenarioruntime.StartOperationStatusSucceeded
	op.Verdict = "healthy"
	op.FinishedAt = &finished

	view := EvaluateStartOperation(op, func(int) bool { return false }, now, nil)
	if view.Status != scenarioruntime.StartOperationStatusSucceeded {
		t.Fatalf("status = %q, want succeeded (dead pid must not reclassify terminal records)", view.Status)
	}
	if view.RecommendedNextCheckSeconds != 0 {
		t.Fatalf("next check = %d, want 0 for terminal", view.RecommendedNextCheckSeconds)
	}
	if view.ElapsedSeconds != 60 {
		t.Fatalf("elapsed = %d, want 60 (start → finish, not start → now)", view.ElapsedSeconds)
	}
}
