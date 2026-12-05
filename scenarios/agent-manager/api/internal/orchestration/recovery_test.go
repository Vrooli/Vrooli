package orchestration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	"agent-manager/internal/adapters/runner/core"
	"agent-manager/internal/adapters/sandbox"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/obs"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/orchestration/testutil/mocks"
	"agent-manager/internal/repository"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

func TestTranscriptEvidenceReplayRestoresOnlyMissingFactsWithoutAccounting(t *testing.T) {
	rec, repos, events := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	native := core.NewRunner(codecs.NewCodexForTest(), nil, nil)
	registry := runner.NewRegistry()
	if err := registry.Register(native); err != nil {
		t.Fatal(err)
	}
	rec.runners = registry
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	run.ExecutionMode = domain.ExecutionModeCodecPipe
	state, err := runstate.Open(run.ID, runstate.OpenOptions{RootDir: rec.runStateRoot, RunnerType: domain.RunnerTypeCodex, WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	first := `{"type":"item.started","item":{"id":"retained-tool","type":"command_execution","command":"echo factual","status":"in_progress"}}` + "\n"
	second := `{"type":"item.completed","item":{"id":"retained-tool","type":"command_execution","command":"echo factual","status":"completed","aggregated_output":"done","exit_code":0}}` + "\n"
	usage := `{"type":"turn.completed","usage":{"input_tokens":123,"output_tokens":45}}` + "\n"
	body := first + second + usage
	if _, err = state.TranscriptWriter().WriteString(body); err != nil {
		t.Fatal(err)
	}
	run.TranscriptPath = state.Snapshot().TranscriptPath
	run.TranscriptCursor = int64(len(body))
	if err = state.PersistCursor(run.TranscriptCursor, 0); err != nil {
		t.Fatal(err)
	}
	if err = repos.Runs.Update(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	parser := native.NewTranscriptParser()
	parser.ParseTranscriptLine(run.ID, first)
	result := parser.ParseTranscriptLine(run.ID, second)
	runner.AssignTranscriptEventIDs(run.ID, run.TranscriptPath, int64(len(first)), second, result.Events)
	if err = events.Append(t.Context(), run.ID, result.Events...); err != nil {
		t.Fatal(err)
	}
	before, _ := repos.Runs.Get(t.Context(), run.ID)
	beforeState := state.Snapshot()
	service := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events))
	service.SetReconciler(rec)
	digest := sha256.Sum256([]byte(first + second))
	selection := TranscriptReplayRange{ThroughByte: int64(len(first + second)), SHA256: hex.EncodeToString(digest[:])}
	for attempt := 0; attempt < 2; attempt++ {
		result, err := service.RecoverRun(t.Context(), run.ID, selection)
		if err != nil {
			t.Fatal(err)
		}
		receipt := result.TranscriptReplay
		wantInserted, wantReplayed := int64(1), int64(1)
		if attempt == 1 {
			wantInserted, wantReplayed = 0, 2
		}
		if receipt.EventsInserted != wantInserted || receipt.EventsReplayed != wantReplayed || receipt.EventsIgnored != 0 || int64(len(receipt.InsertedEventIDs)) != wantInserted || receipt.EventsWithPublicationTime != wantInserted {
			t.Fatalf("replay receipt: %+v", receipt)
		}
	}
	after, _ := repos.Runs.Get(t.Context(), run.ID)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeState, state.Snapshot()) {
		t.Fatal("historical evidence changed execution/accounting/checkpoints")
	}
	if count, err := events.Count(t.Context(), run.ID); err != nil || count != 2 {
		t.Fatalf("duplicate or accounting events: count%d err%v", count, err)
	}
	// Context-dependent usage/message records must fail instead of guessing state
	// or recounting historical budgets.
	usageHash := sha256.Sum256([]byte(usage))
	if _, err := rec.replayTranscriptEvidence(t.Context(), run, TranscriptReplayRange{FromByte: int64(len(first + second)), ThroughByte: int64(len(body)), SHA256: hex.EncodeToString(usageHash[:])}); err == nil {
		t.Fatal("context-dependent range accepted")
	}
	for _, bad := range []TranscriptReplayRange{{FromByte: 1, ThroughByte: int64(len(body)), SHA256: selection.SHA256}, {ThroughByte: int64(len(body) - 1), SHA256: selection.SHA256}, {ThroughByte: int64(len(body) + 1), SHA256: selection.SHA256}, {ThroughByte: 1<<20 + 1, SHA256: selection.SHA256}, {ThroughByte: int64(len(body)), SHA256: strings.Repeat("0", 64)}} {
		if _, err := rec.replayTranscriptEvidence(t.Context(), run, bad); err == nil {
			t.Fatalf("invalid source selection accepted %+v", bad)
		}
	}
}

type temporaryTailReadRuns struct {
	repository.RunRepository
	run      *domain.Run
	reads    int
	observed chan struct{}
}

func (*temporaryTailReadRuns) AttachRecovery(context.Context, uuid.UUID, int64, time.Time) (bool, error) {
	return true, nil
}

func (r *temporaryTailReadRuns) Get(context.Context, uuid.UUID) (*domain.Run, error) {
	r.reads++
	if r.reads == 1 {
		return nil, &domain.DatabaseError{IsTransient: true, Cause: errors.New("busy")}
	}
	next := *r.run
	next.LifecycleVersion++
	close(r.observed)
	return &next, nil
}

func TestRecoveryTailRetainsObservationAcrossTemporaryRunReadFailure(t *testing.T) {
	rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	runs := &temporaryTailReadRuns{RunRepository: rec.runs, run: run, observed: make(chan struct{})}
	rec.runs = runs
	rec.levers.Recovery.TranscriptTailInterval = time.Millisecond
	if err := rec.startTailer(t.Context(), run, "retained-transcript", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runs.observed:
	case <-time.After(time.Second):
		t.Fatal("temporary run read permanently retired observation")
	}
}

type shutdownTailRuns struct {
	repository.RunRepository
	entered, cancelled, release chan struct{}
}

func (*shutdownTailRuns) AttachRecovery(context.Context, uuid.UUID, int64, time.Time) (bool, error) {
	return true, nil
}

func (r *shutdownTailRuns) Get(ctx context.Context, _ uuid.UUID) (*domain.Run, error) {
	close(r.entered)
	<-ctx.Done()
	close(r.cancelled)
	<-r.release
	return nil, ctx.Err()
}

func TestStopJoinsRecoveryTailBeforeReconcilerLoopStarts(t *testing.T) {
	rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	runs := &shutdownTailRuns{
		RunRepository: rec.runs,
		entered:       make(chan struct{}), cancelled: make(chan struct{}), release: make(chan struct{}),
	}
	rec.runs = runs
	defer close(runs.release)
	wait := func(ch <-chan struct{}, label string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}
	if err := rec.startTailer(t.Context(), run, "retained-transcript", nil, nil); err != nil {
		t.Fatal(err)
	}
	wait(runs.entered, "tailer read")
	stopped := make(chan struct{})
	go func() {
		_ = rec.Stop()
		close(stopped)
	}()
	wait(runs.cancelled, "tailer cancellation")
	select {
	case <-stopped:
		t.Fatal("shutdown returned while a tailer callback remained active")
	default:
	}
	if err := rec.startTailer(t.Context(), run, "retained-transcript", nil, nil); err == nil {
		t.Fatal("shutdown admitted a new tailer")
	}
	// Release the callback without risking a double close on test failure.
	runs.release <- struct{}{}
	wait(stopped, "reconciler shutdown")
}

type pendingRunRecoveryStub struct{ ids []uuid.UUID }

func TestReconcilerRecognizesRecordedLegacyContinuationProcess(t *testing.T) {
	rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
	run.Tag = "canonical-run-tag"
	native := core.NewRunner(codecs.NewOpenCodeForTest(), nil, nil)
	registry := runner.NewRegistry()
	if err := registry.Register(native); err != nil {
		t.Fatal(err)
	}
	rec.runners = registry
	cmd := startTaggedLegacyExecutor(t, "OPENCODE_AGENT_TAG", native.ContinuationTag(runner.ContinueRequest{RunID: run.ID}), "10", false)
	installTestProcess(rec, "opencode", cmd.Process.Pid, native.ContinuationTag(runner.ContinueRequest{RunID: run.ID}), "opencode")
	run.RunnerPID = cmd.Process.Pid
	if !rec.isProcessAlive(t.Context(), run) {
		t.Fatal("recorded continuation declared dead because its tag differs from canonical tag")
	}
	run.ID = uuid.New()
	if rec.isProcessAlive(t.Context(), run) {
		t.Fatal("unrelated PID accepted without matching continuation identity")
	}
}

func TestRestartRecoveryDoesNotTimeoutReattachedLegacyExecutor(t *testing.T) {
	rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)

	native := core.NewRunner(codecs.NewOpenCodeForTest(), nil, nil)
	registry := runner.NewRegistry()
	if err := registry.Register(native); err != nil {
		t.Fatal(err)
	}
	rec.runners = registry
	// The fixture starts stale; normal repository updates cannot erase a
	// newer heartbeat just to manufacture a timeout.
	run.ID = uuid.New()
	old := time.Now().Add(-time.Hour)
	run.LastHeartbeat = &old
	run.LifecycleVersion = 0
	run.EndedAt = &old
	run.ExitCode = intPtr(0)
	run.ErrorMsg = "old attempt metadata"
	run.TerminalClass = domain.RunTerminalClassInterruption
	run.StopReason = domain.RunStopReasonTimeout
	run.ProgressPercent = 42
	run.Result = &domain.RunResult{FinalOutput: "prior accepted output"}
	run.Summary = &domain.RunSummary{TokensUsed: 123, CostEstimate: 0.4}
	attachedAt := time.Now().UTC()
	rec.clock = func() time.Time { return attachedAt }
	run.TranscriptPath = writeRecoveryTranscript(t, "")
	cmd := startTaggedLegacyExecutor(t, "OPENCODE_AGENT_TAG", native.ContinuationTag(runner.ContinueRequest{RunID: run.ID}), "30", false)
	installTestProcess(rec, "opencode", cmd.Process.Pid, native.ContinuationTag(runner.ContinueRequest{RunID: run.ID}), "opencode")
	run.RunnerPID = cmd.Process.Pid
	if err := repos.Runs.Create(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	// A liveness-only recovery read has not attached an owner and must not
	// invent an attachment heartbeat or normalize the row as if it had.
	if _, err := rec.recoverRun(t.Context(), run, false); err != nil {
		t.Fatal(err)
	}
	unattached, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unattached.EndedAt == nil || !unattached.LastHeartbeat.Equal(old) {
		t.Fatal("non-attaching recovery manufactured attachment state")
	}
	rec.config.MaxRecoveryAge = time.Minute
	rec.handleStaleRun(t.Context(), run, &ReconcileStats{})
	rec.CancelInteractiveTail(run.ID)
	got, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunStatusRunning || got.EndedAt != nil || got.ErrorMsg != "" {
		t.Fatalf("healthy reattached process timed out: %+v", got)
	}
	if got.OwnerIdentity == "" || got.OwnerEpoch != 1 {
		t.Fatalf("recovery did not durably claim the live executor: identity=%q epoch=%d", got.OwnerIdentity, got.OwnerEpoch)
	}
	if got.ExitCode != nil || got.TerminalClass != "" || got.StopReason != "" {
		t.Fatal("reattached current turn retains stale terminal fields")
	}
	if got.LastHeartbeat == nil || !got.LastHeartbeat.Equal(attachedAt) {
		t.Fatalf("attachment did not establish an owned heartbeat: %v", got.LastHeartbeat)
	}
	if got.ProgressPercent != 42 || got.Result == nil || got.Result.FinalOutput != "prior accepted output" || got.Summary == nil || got.Summary.TokensUsed != 123 || got.Summary.CostEstimate != 0.4 {
		t.Fatal("reattachment fabricated progress or changed prior evidence")
	}
	if got.StartedAt == nil || !got.StartedAt.Equal(*run.StartedAt) || got.SessionID != run.SessionID || got.RunnerPID != cmd.Process.Pid {
		t.Fatal("reattachment replaced original run/process identity")
	}
	if !rec.isProcessAlive(t.Context(), got) {
		t.Fatal("healthy reattached executor was killed")
	}
}

func TestRecoveryArtifactFailurePreservesLiveLegacyExecutor(t *testing.T) {
	for _, artifact := range []string{"unreadable", "malformed", "missing", "old_attempt_deadline"} {
		t.Run(artifact, func(t *testing.T) {
			rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
			run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
			run.ID = uuid.New()
			old := time.Now().Add(-2 * time.Hour)
			run.LastHeartbeat, run.StartedAt = &old, &old
			run.ResolvedConfig.Timeout = time.Minute
			switch artifact {
			case "unreadable":
				run.TranscriptPath = t.TempDir() // EISDIR even when tests run as root.
			case "malformed":
				run.TranscriptPath = writeRecoveryTranscript(t, "{\"type\":invalid-json}\n")
			case "missing":
				run.TranscriptPath = filepath.Join(t.TempDir(), "absent.ndjson")
			case "old_attempt_deadline":
				run.TranscriptPath = writeRecoveryTranscript(t, "{\"type\":\"step_finish\",\"part\":{\"type\":\"step-finish\",\"reason\":\"error\",\"output\":\"old attempt deadline exceeded\"}}\n")
			}
			native := core.NewRunner(codecs.NewOpenCodeForTest(), nil, nil)
			registry := runner.NewRegistry()
			if err := registry.Register(native); err != nil {
				t.Fatal(err)
			}
			rec.runners = registry
			legacyTag := native.ContinuationTag(runner.ContinueRequest{RunID: run.ID})
			// PATH isolation proves exact /proc identity is sufficient; process
			// startup waits for that identity before checking the recovery path.
			cmd := startTaggedLegacyExecutor(t, "OPENCODE_AGENT_TAG", legacyTag, "30", true)
			installTestProcess(rec, "opencode", cmd.Process.Pid, legacyTag, "opencode")
			run.RunnerPID = cmd.Process.Pid
			if err := repos.Runs.Create(t.Context(), run); err != nil {
				t.Fatal(err)
			}
			if !rec.isProcessAlive(t.Context(), run) {
				t.Fatal("fixture's exact legacy identity is not recognized")
			}
			rec.config.MaxRecoveryAge = time.Minute
			stats := &ReconcileStats{}
			rec.handleStaleRun(t.Context(), run, stats)
			rec.CancelInteractiveTail(run.ID)
			got, err := repos.Runs.Get(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != domain.RunStatusRunning || got.EndedAt != nil || got.ErrorMsg != "" || got.RunnerPID != cmd.Process.Pid {
				t.Errorf("artifact failure changed the live lifecycle: status=%s ended=%v error=%q pid=%d", got.Status, got.EndedAt, got.ErrorMsg, got.RunnerPID)
			}
			if extractTagFromEnv(cmd.Process.Pid) != legacyTag || !rec.isProcessAlive(t.Context(), got) {
				t.Error("exact legacy executor was killed or replaced")
			}
			if got.TranscriptCursor != 0 {
				t.Error("unverified artifact/terminal was consumed; later owner diagnosis cannot replay it")
			}
			if stats.RunsRecovered != 0 {
				t.Error("artifact failure claimed verified recovery")
			}
			diagnosis := strings.Join(stats.Errors, " ")
			if !strings.Contains(diagnosis, "recovery outcome unknown") || !strings.Contains(diagnosis, "agent-manager owner diagnosis") {
				t.Errorf("missing named owner diagnosis: %q", diagnosis)
			}
		})
	}
}

// startTaggedLegacyExecutor waits for the exact process environment evidence
// consumed by isProcessAlive. Cmd.Start can return while /proc still exposes a
// pre-exec image, so callers must not make a liveness assertion until the tag
// for this exact run is visible on the recorded PID.
func startTaggedLegacyExecutor(t *testing.T, envName, tag, lifetime string, isolatePath bool) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sleep", lifetime)
	cmd.Env = []string{envName + "=" + tag}
	if isolatePath {
		// Command construction resolves sleep before PATH is isolated. This keeps
		// the test from using pgrep or any host cleanup CLI as a fallback.
		t.Setenv("PATH", t.TempDir())
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	deadline := time.Now().Add(time.Second)
	for {
		if got := extractTagFromEnv(cmd.Process.Pid); got == tag {
			return cmd
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("process %d did not expose exact continuation tag %q before deadline", cmd.Process.Pid, tag)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRecoveredCodexTranscriptUsesSavedBillingReceipt(t *testing.T) {
	reconciler, repos, eventStore := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	run.Billing = domain.BillingSnapshot{Basis: domain.ChargeBasisSubscription, Source: "original-owner-snapshot"}
	run.ResolvedConfig.Model = "original-model"
	// The row's immutable billing stamp is authoritative during recovery,
	// even if a different config object would suggest another basis.
	run.ResolvedConfig.Billing = domain.BillingSnapshot{Basis: domain.ChargeBasisMetered}
	run.ID = uuid.New()
	if err := repos.Runs.Create(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	saved, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "transcript.ndjson")
	if err := os.WriteFile(path, []byte("{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":19,\"output_tokens\":4}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	terminal, err := reconciler.drainTranscript(t.Context(), saved, path, nil, codecs.NewCodexForTest())
	if err != nil || terminal == nil || !terminal.Success {
		t.Fatalf("recovered terminal=%+v err=%v", terminal, err)
	}
	events, err := eventStore.Get(t.Context(), run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil {
		t.Fatal(err)
	}
	saved.Status = domain.RunStatusComplete
	state, err := meteredWorkflowChildState(saved, events, time.Now())
	if err != nil || !state.TokensKnown || !state.ChargeMeasured || state.Tokens != 23 || state.ChargeMicroUSD != 0 {
		t.Fatalf("saved receipt lost: %+v %v", state, err)
	}
	for _, evt := range events {
		if usage, ok := evt.Data.(*domain.UsageEventData); ok && usage.Model != "original-model" {
			t.Fatalf("recovered model changed: %+v", usage)
		}
	}
}

func TestContinuationTranscriptBoundarySurvivesOwnerRestart(t *testing.T) {
	reconciler, repos, eventStore := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	root := t.TempDir()
	o := New(nil, repos.Tasks, repos.Runs, WithRunStateRoot(root))
	t.Cleanup(o.dispatcher.Close)
	first, closeFirst, err := o.prepareRunTranscript(t.Context(), run, ".")
	if err != nil {
		t.Fatal(err)
	}
	old := "{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":10}}\n"
	if _, err := first.StdoutFile.WriteString(old); err != nil {
		t.Fatal(err)
	}
	if err := first.OnAdvance(int64(len(old)), 7); err != nil {
		t.Fatal(err)
	}
	closeFirst()
	saved, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, closeSecond, err := o.prepareRunTranscript(t.Context(), saved, ".")
	if err != nil {
		t.Fatal(err)
	}
	defer closeSecond()
	snapshot, err := runstate.Load(run.ID, root)
	if err != nil || snapshot.Cursor.TranscriptCursor != int64(len(old)) || snapshot.Cursor.TranscriptLastSeq != 7 {
		t.Fatalf("continuation reset retained cursor: %+v %v", snapshot, err)
	}
	reloaded, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.TranscriptCursor != int64(len(old)) || reloaded.TranscriptLastSeq != 7 {
		t.Fatalf("durable owner cursor lost: %+v", reloaded)
	}
	// Recovery before the new provider emits anything must not see the
	// original turn's success marker as completion of this continuation.
	terminal, err := reconciler.drainTranscript(t.Context(), reloaded, second.TranscriptPath, nil, codecs.NewCodexForTest())
	if err != nil || terminal != nil {
		t.Fatalf("old completion replayed into correction: %+v %v", terminal, err)
	}
	if _, err := second.StdoutFile.WriteString("{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":5}}\n"); err != nil {
		t.Fatal(err)
	}
	terminal, err = reconciler.drainTranscript(t.Context(), reloaded, second.TranscriptPath, nil, codecs.NewCodexForTest())
	if err != nil || terminal == nil || !terminal.Success {
		t.Fatalf("new terminal lost: %+v %v", terminal, err)
	}
	events, err := eventStore.Get(t.Context(), run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil {
		t.Fatal(err)
	}
	// Only the continuation's own report is drained. Its counter covers the
	// earlier invocation too, so the drain names it but claims no amount.
	var reports []*domain.UsageEventData
	for _, event := range events {
		if usage, ok := event.Data.(*domain.UsageEventData); ok {
			reports = append(reports, usage)
		}
	}
	if len(reports) != 1 || reports[0].Cumulative == nil || reports[0].Cumulative.InputTokens != 5 || reports[0].Counters().Total() != 0 {
		t.Fatalf("recovery duplicated prior invocation: %+v", reports)
	}
}

func (s *pendingRunRecoveryStub) RecoverQueuedRun(_ context.Context, id uuid.UUID) (*domain.Run, error) {
	s.ids = append(s.ids, id)
	return &domain.Run{ID: id}, nil
}

func TestRecoverInFlightRunsReenqueuesPendingRuns(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	stub := &pendingRunRecoveryStub{}
	reconciler.pendingRunRecovery = stub

	run := createRecoveryTestRunWithStatus(t, repos, domain.RunnerTypeCodex, domain.RunStatusPending)

	if err := reconciler.RecoverInFlightRuns(context.Background()); err != nil {
		t.Fatalf("RecoverInFlightRuns: %v", err)
	}
	if len(stub.ids) != 1 || stub.ids[0] != run.ID {
		t.Fatalf("re-enqueued run ids = %v, want [%s]", stub.ids, run.ID)
	}
}

type failedRunnerDiscovery struct{ inertReconcilerProcessEffects }

func (failedRunnerDiscovery) DiscoverRunnerProcesses(context.Context, string) ([]discoveredRunnerProcess, error) {
	return nil, errors.New("process discovery unavailable")
}

func TestRestartRecoveryWithoutTranscriptPreservesInterruptionOrLiveOwner(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		bound, live, discoveryFails bool
	}{
		{name: "crash before transcript binding"},
		{name: "retained path missing", bound: true},
		{name: "live executor without transcript binding", live: true},
		{name: "process discovery unavailable", discoveryFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
			run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
			run.SessionID = "retained-session"
			if tc.bound {
				run.TranscriptPath = filepath.Join(rec.runStateRoot, "missing.ndjson")
			}
			if tc.live {
				installTestProcess(rec, "codex", 123, run.GetTag(), "codex")
			}
			if tc.discoveryFails {
				rec.processEffects = failedRunnerDiscovery{}
			}
			if err := repos.Runs.Update(t.Context(), run); err != nil {
				t.Fatal(err)
			}
			if err := rec.RecoverInFlightRuns(t.Context()); err != nil {
				t.Fatal(err)
			}
			got, err := repos.Runs.Get(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.bound || tc.live || tc.discoveryFails {
				if got.Status != domain.RunStatusRunning || got.LifecycleVersion != run.LifecycleVersion {
					t.Fatalf("recovery changed state without proof of absence: %+v", got)
				}
				return
			}
			if got.Status != domain.RunStatusNeedsReview || got.TerminalClass != domain.RunTerminalClassInterruption ||
				got.StopReason != domain.RunStopReasonCrash || got.LastHandoff != missingRecoveryTranscript ||
				got.SessionID != run.SessionID || got.TranscriptPath != run.TranscriptPath || got.Result != nil {
				t.Fatalf("recovery did not preserve the interrupted run: %+v", got)
			}
		})
	}
}

func TestRestartRecoveryLeavesImportedRunningAndPendingHistoryUntouched(t *testing.T) {
	reconciler, repos, events := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	stub := &pendingRunRecoveryStub{}
	reconciler.pendingRunRecovery = stub
	running := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	running.ExecutionMode = domain.ExecutionModeImported
	if err := repos.Runs.Update(t.Context(), running); err != nil {
		t.Fatal(err)
	}
	pending := createRecoveryTestRunWithStatus(t, repos, domain.RunnerTypeCodex, domain.RunStatusPending)
	pending.ExecutionMode = domain.ExecutionModeImported
	if err := repos.Runs.Update(t.Context(), pending); err != nil {
		t.Fatal(err)
	}
	if err := reconciler.RecoverInFlightRuns(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(stub.ids) != 0 {
		t.Fatalf("imported history was re-enqueued: %v", stub.ids)
	}
	stored, err := repos.Runs.Get(t.Context(), running.ID)
	if err != nil || stored.Status != domain.RunStatusRunning || stored.ExecutionMode != domain.ExecutionModeImported {
		t.Fatalf("imported running record changed: %+v %v", stored, err)
	}
	rows, err := events.Get(t.Context(), running.ID, event.GetOptions{AfterSequence: -1})
	if err != nil || len(rows) != 0 {
		t.Fatalf("imported history gained recovery events: %d %v", len(rows), err)
	}
	result, err := reconciler.RecoverRun(t.Context(), running.ID)
	if err != nil || !result.Idempotent || result.Recovered {
		t.Fatalf("manual recovery should also leave imported history alone: %+v %v", result, err)
	}
}

func TestRecoverPanickedRunFailsOnlyAffectedRunWithStackEvent(t *testing.T) {
	_, repos, eventStore := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	other := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	orchestrator := New(nil, nil, repos.Runs, WithEvents(eventStore))
	orchestrator.recoverPanickedRun(t.Context(), run, obs.PanicFailure{Operation: "injected phase", Value: "boom", Stack: "stacktrace"})

	failed, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domain.RunStatusFailed {
		t.Fatalf("affected status = %s, want failed", failed.Status)
	}
	unchanged, err := repos.Runs.Get(context.Background(), other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != domain.RunStatusRunning {
		t.Fatalf("unaffected run status = %s, want running", unchanged.Status)
	}
	events, err := eventStore.Get(context.Background(), run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil {
		t.Fatal(err)
	}
	foundStack := false
	for _, evt := range events {
		if log, ok := evt.Data.(*domain.LogEventData); ok && strings.Contains(log.Message, "stacktrace") {
			foundStack = true
		}
	}
	if !foundStack {
		t.Fatal("expected recovered panic stack event")
	}
}

func TestRecoverRun_DeadProcessWithTerminalSuccess(t *testing.T) {
	reconciler, repos, eventStore := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	transcriptPath := writeRecoveryTranscript(t, "session:thread-123\nmessage:Recovered final answer\ndone:Recovered final answer\n")
	run.TranscriptPath = transcriptPath
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	result, err := reconciler.RecoverRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}
	if !result.Recovered {
		t.Fatalf("expected recovered result, got %+v", result)
	}

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusComplete {
		t.Fatalf("status = %s, want %s", got.Status, domain.RunStatusComplete)
	}
	if got.SessionID != "thread-123" {
		t.Fatalf("session_id = %q, want %q", got.SessionID, "thread-123")
	}
	if got.Summary == nil || got.Summary.Description != "Recovered final answer" {
		t.Fatalf("summary = %+v, want recovered final answer", got.Summary)
	}
	if got.Result == nil || got.Result.Selection.Status != domain.FinalOutputSelectionSelected || got.Result.FinalOutput != "Recovered final answer" {
		t.Fatalf("result = %+v, want selected recovered final answer", got.Result)
	}
	if got.ExitCode == nil || *got.ExitCode != 0 {
		t.Fatalf("exit_code = %+v, want 0", got.ExitCode)
	}
	if got.TranscriptCursor <= 0 {
		t.Fatalf("transcript cursor = %d, want > 0", got.TranscriptCursor)
	}

	_, _ = eventStore.Get(context.Background(), run.ID, event.GetOptions{})
}

func TestRecoverRun_SandboxedTerminalSuccessUsesRunApplyPolicy(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	provider := mocks.NewFakeSandboxProvider()
	provider.ApplyAtRunEndResult = &sandbox.ApplyAtRunEndResult{Success: true, Applied: 1, TotalSizeBytes: 512}
	reconciler.sandbox = provider
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	sandboxID := uuid.New()
	run.RunMode = domain.RunModeSandboxed
	run.SandboxConfig = domain.DefaultSandboxConfig()
	run.SandboxID = &sandboxID
	run.TranscriptPath = writeRecoveryTranscript(t, "session:thread-sandboxed\nmessage:Recovered change\ndone:Recovered change\n")
	if err := repos.Runs.Update(t.Context(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	if _, err := reconciler.RecoverRun(t.Context(), run.ID); err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}

	got, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatalf("get recovered run: %v", err)
	}
	if provider.ApplyAtRunEndCallCount() != 1 {
		t.Fatalf("recovery bypassed normal auto-apply policy: calls=%d", provider.ApplyAtRunEndCallCount())
	}
	if got.Status != domain.RunStatusComplete || got.ApprovalState != domain.ApprovalStateApproved || got.ChangedFiles != 1 {
		t.Fatalf("recovered run did not retain applied result: status=%s approval=%s changed=%d", got.Status, got.ApprovalState, got.ChangedFiles)
	}
}

func TestRecoverRun_SandboxedManualReviewReturnsToApprovalQueue(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	provider := mocks.NewFakeSandboxProvider()
	provider.GetDiffFunc = func(context.Context, uuid.UUID) (*sandbox.DiffResult, error) {
		return &sandbox.DiffResult{}, nil
	}
	reconciler.sandbox = provider
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	sandboxID := uuid.New()
	config := domain.DefaultSandboxConfig()
	config.ManualReview = true
	run.RunMode = domain.RunModeSandboxed
	run.SandboxConfig = config
	run.SandboxID = &sandboxID
	run.TranscriptPath = writeRecoveryTranscript(t, "session:thread-review\nmessage:Recovered change\ndone:Recovered change\n")
	if err := repos.Runs.Update(t.Context(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	if _, err := reconciler.RecoverRun(t.Context(), run.ID); err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}

	got, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatalf("get recovered run: %v", err)
	}
	if got.Status != domain.RunStatusNeedsReview || got.ApprovalState != domain.ApprovalStatePending {
		t.Fatalf("recovered manual-review run left approval queue: status=%s approval=%s", got.Status, got.ApprovalState)
	}
	if provider.ApplyAtRunEndCallCount() != 0 {
		t.Fatalf("manual-review recovery applied changes before approval: calls=%d", provider.ApplyAtRunEndCallCount())
	}
}

func TestRecoverRun_ConcurrentTerminalReplayDoesNotRepeatFinalization(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	provider := mocks.NewFakeSandboxProvider()
	provider.ApplyAtRunEndResult = &sandbox.ApplyAtRunEndResult{Success: true, Applied: 1, TotalSizeBytes: 512}
	reconciler.sandbox = provider
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	sandboxID := uuid.New()
	run.RunMode = domain.RunModeSandboxed
	run.SandboxConfig = domain.DefaultSandboxConfig()
	run.SandboxConfig.Lifecycle.StopOn = []domain.SandboxLifecycleEvent{"run_completed"}
	run.SandboxID = &sandboxID
	if err := repos.Runs.Update(t.Context(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}
	staleOwner := *run
	terminal := &runner.TranscriptTerminal{Success: true, ExitCode: 0}
	result := &domain.RunResult{
		Success: true, FinalOutput: "recovered output",
		Selection: domain.FinalOutputSelection{Status: domain.FinalOutputSelectionSelected},
	}
	summary := &domain.RunSummary{Description: "recovered output"}

	if _, err := reconciler.commitRecoveredTerminalResult(t.Context(), run, terminal, result, summary); err != nil {
		t.Fatalf("first recovery commit: %v", err)
	}
	if provider.ApplyAtRunEndCallCount() != 1 || provider.StopCallCount() != 1 {
		t.Fatalf("first recovery lifecycle calls: apply=%d stop=%d, want one each", provider.ApplyAtRunEndCallCount(), provider.StopCallCount())
	}

	// Model a second recovery that read the same Running snapshot before the
	// first recovery committed its terminal row. Its version-fenced result is
	// stale, so it must observe the winner without repeating apply or teardown.
	if _, err := reconciler.commitRecoveredTerminalResult(t.Context(), &staleOwner, terminal, result, summary); err != nil {
		t.Fatalf("stale concurrent recovery: %v", err)
	}
	if provider.ApplyAtRunEndCallCount() != 1 || provider.StopCallCount() != 1 {
		t.Fatalf("stale recovery repeated lifecycle calls: apply=%d stop=%d", provider.ApplyAtRunEndCallCount(), provider.StopCallCount())
	}
}

func TestRecoverRun_DeadProcessWithTerminalFailure(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
	run.TranscriptPath = writeRecoveryTranscript(t, "session:session-9\nfail:runner crashed after restart\n")
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	if _, err := reconciler.RecoverRun(context.Background(), run.ID); err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, domain.RunStatusFailed)
	}
	if got.ErrorMsg != "runner crashed after restart" {
		t.Fatalf("error = %q, want %q", got.ErrorMsg, "runner crashed after restart")
	}
	if got.ExitCode == nil || *got.ExitCode != 1 {
		t.Fatalf("exit_code = %+v, want 1", got.ExitCode)
	}
}

func TestRecoverRun_DeadProcessWithoutTerminalEventPreservesRecoverableInterruption(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeClaudeCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeClaudeCode)
	run.TranscriptPath = writeRecoveryTranscript(t, "message:partial output only\n")
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	if _, err := reconciler.RecoverRun(context.Background(), run.ID); err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusNeedsReview {
		t.Fatalf("status = %s, want %s", got.Status, domain.RunStatusNeedsReview)
	}
	if got.TerminalClass != domain.RunTerminalClassInterruption || got.StopReason != domain.RunStopReasonCrash {
		t.Fatalf("recovery classification = (%s,%s), want (%s,%s)", got.TerminalClass, got.StopReason, domain.RunTerminalClassInterruption, domain.RunStopReasonCrash)
	}
	if got.ErrorMsg != "runner exited before terminal event" {
		t.Fatalf("error = %q, want %q", got.ErrorMsg, "runner exited before terminal event")
	}
}

func TestRecoverRun_DeadProcessWithoutTranscriptParserPreservesInterruption(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	run.ResolvedConfig = nil
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	if _, err := reconciler.RecoverRun(context.Background(), run.ID); err != nil {
		t.Fatalf("RecoverRun: %v", err)
	}

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusNeedsReview || got.TerminalClass != domain.RunTerminalClassInterruption || got.StopReason != domain.RunStopReasonCrash {
		t.Fatalf("recovery without parser projected (%s,%s,%s), want needs_review/interruption/crash", got.Status, got.TerminalClass, got.StopReason)
	}
	if got.Result != nil || got.ExitCode != nil {
		t.Fatalf("recovery without terminal evidence invented a result: result=%+v exit=%v", got.Result, got.ExitCode)
	}
}

func TestHandleStaleRun_DrainsTranscriptBeforeFailing(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	stale := time.Now().Add(-15 * time.Minute)
	run.LastHeartbeat = &stale
	run.TranscriptPath = writeRecoveryTranscript(t, "message:stale recovery summary\ndone:stale recovery summary\n")
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	stats := &ReconcileStats{}
	reconciler.handleStaleRun(context.Background(), run, stats)

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusComplete {
		t.Fatalf("status = %s, want %s", got.Status, domain.RunStatusComplete)
	}
	if stats.RunsRecovered != 1 {
		t.Fatalf("runs recovered = %d, want 1", stats.RunsRecovered)
	}
}

type failedRecoveryHydration struct{ repository.RunRepository }

func (failedRecoveryHydration) Get(context.Context, uuid.UUID) (*domain.Run, error) {
	return nil, errors.New("could not hydrate recovery row")
}

func TestHandleStaleRunRequiresHydratedRunnerConfiguration(t *testing.T) {
	rec, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	run.ResolvedConfig = nil // Simulate the partial list projection.
	rec.runs = failedRecoveryHydration{RunRepository: repos.Runs}

	stats := &ReconcileStats{}
	rec.handleStaleRun(t.Context(), run, stats)
	got, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.RunStatusRunning || got.LifecycleVersion != run.LifecycleVersion ||
		len(stats.Errors) != 1 || !strings.Contains(stats.Errors[0], "could not hydrate recovery row") {
		t.Fatalf("failed hydration changed recovery outcome: status=%s version=%d errors=%v", got.Status, got.LifecycleVersion, stats.Errors)
	}
}

func TestHandleStaleRun_DoesNotClaimFailureWhenTranscriptIsUnavailable(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	stale := time.Now().Add(-15 * time.Minute)
	run.LastHeartbeat = &stale
	run.TranscriptPath = filepath.Join(t.TempDir(), "missing-transcript.ndjson")
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	stats := &ReconcileStats{}
	reconciler.handleStaleRun(context.Background(), run, stats)

	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Status != domain.RunStatusRunning {
		t.Fatalf("status = %s, want %s while terminal evidence is unavailable", got.Status, domain.RunStatusRunning)
	}
	if got.EndedAt != nil || got.ExitCode != nil || got.ErrorMsg != "" {
		t.Fatalf("unavailable transcript was projected as a terminal result: ended=%v exit=%v error=%q", got.EndedAt, got.ExitCode, got.ErrorMsg)
	}
	if len(stats.Errors) == 0 {
		t.Fatal("expected recovery evidence failure to remain observable")
	}
}

func TestRecoverRun_LiveProcessTailsTranscriptUntilTerminal(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	transcriptPath := filepath.Join(t.TempDir(), "transcript.ndjson")
	if err := os.WriteFile(transcriptPath, []byte("message:initial live output\n"), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	run.TranscriptPath = transcriptPath
	run.Tag = uuid.NewString()
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	cmd := startTaggedRunnerProcess(t, "codex", run.Tag)
	processEffects := installTestProcess(reconciler, "codex", cmd.Process.Pid, run.Tag, "codex --tag "+run.Tag)
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	result, err := reconciler.recoverRun(context.Background(), run, true)
	if err != nil {
		t.Fatalf("recoverRun: %v", err)
	}
	if !result.Recovered {
		t.Fatalf("expected recovered result, got %+v", result)
	}

	appendRecoveryTranscript(t, transcriptPath, "message:tail completion\ndone:tail completion\n")
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	processEffects.setSnapshot(nil, nil)

	waitForRecoveryStatus(t, repos, run.ID, domain.RunStatusComplete)
	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if got.Summary == nil || got.Summary.Description != "tail completion" {
		t.Fatalf("summary = %+v, want tail completion", got.Summary)
	}
}

func TestCleanupRunStateDirs_RemovesOldTerminalRunDirectories(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeClaudeCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeClaudeCode)
	oldTime := time.Now().Add(-8 * 24 * time.Hour)
	run.Status = domain.RunStatusComplete
	run.UpdatedAt = oldTime
	run.EndedAt = &oldTime
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}

	reconciler.runStateRoot = t.TempDir()
	dir, err := runstate.RunDir(reconciler.runStateRoot, run.ID)
	if err != nil {
		t.Fatalf("run state dir: %v", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir state dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	reconciler.cleanupRunStateDirs(context.Background())

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed, stat err=%v", dir, err)
	}
}

func TestCleanupRunStateDirs_ReclaimsOnlyExpiredOrphans(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeClaudeCode)
	reconciler.runStateRoot = t.TempDir()
	oldOrphan := filepath.Join(reconciler.runStateRoot, uuid.NewString())
	freshOrphan := filepath.Join(reconciler.runStateRoot, uuid.NewString())
	for _, path := range []string{oldOrphan, freshOrphan} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatalf("create orphan dir: %v", err)
		}
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(oldOrphan, old, old); err != nil {
		t.Fatalf("age orphan dir: %v", err)
	}

	// A matching row remains protected regardless of the directory's age.
	known := createRecoveryTestRun(t, repos, domain.RunnerTypeClaudeCode)
	knownDir, err := runstate.RunDir(reconciler.runStateRoot, known.ID)
	if err != nil {
		t.Fatalf("known run dir: %v", err)
	}
	if err := os.MkdirAll(knownDir, 0o755); err != nil {
		t.Fatalf("create known dir: %v", err)
	}
	if err := os.Chtimes(knownDir, old, old); err != nil {
		t.Fatalf("age known dir: %v", err)
	}

	reconciler.cleanupRunStateDirs(context.Background())
	if _, err := os.Stat(oldOrphan); !os.IsNotExist(err) {
		t.Fatalf("expired orphan still exists: %v", err)
	}
	if _, err := os.Stat(freshOrphan); err != nil {
		t.Fatalf("fresh orphan was removed: %v", err)
	}
	if _, err := os.Stat(knownDir); err != nil {
		t.Fatalf("directory with matching row was removed: %v", err)
	}
}

var (
	runStateCacheFiles = []string{
		"runtime/codex/cache/remote_plugin_catalog/catalog.json",
		"runtime/codex/plugins/cache/openai-curated-remote/reference.pptx",
		"codex/cache/remote_plugin_catalog/catalog.json",
		"codex/plugins/cache/openai-curated-remote/reference.docx",
	}
	runStateKeptFiles = []string{
		"transcript.ndjson",
		"runtime/codex/sessions/2026/09/14/rollout-thread.jsonl",
		"runtime/codex/state_5.sqlite",
		"codex/sessions/2026/09/14/rollout-thread.jsonl",
	}
)

func seedRunStateDir(t *testing.T, root string, runID uuid.UUID) string {
	t.Helper()
	dir, err := runstate.RunDir(root, runID)
	if err != nil {
		t.Fatalf("run state dir: %v", err)
	}
	for _, relative := range append(append([]string{}, runStateCacheFiles...), runStateKeptFiles...) {
		path := filepath.Join(dir, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func setRecoveryTestRunStatus(t *testing.T, repos *database.Repositories, run *domain.Run, status domain.RunStatus, endedAt *time.Time) {
	t.Helper()
	run.Status, run.EndedAt = status, endedAt
	if err := repos.Runs.Update(context.Background(), run); err != nil {
		t.Fatalf("update run: %v", err)
	}
}

func requireCachesPrunedStateKept(t *testing.T, dir string) {
	t.Helper()
	for _, relative := range runStateCacheFiles {
		if _, err := os.Stat(filepath.Join(dir, relative)); !os.IsNotExist(err) {
			t.Fatalf("runner cache %s survived: %v", relative, err)
		}
	}
	for _, relative := range runStateKeptFiles {
		if _, err := os.Stat(filepath.Join(dir, relative)); err != nil {
			t.Fatalf("run state %s was removed: %v", relative, err)
		}
	}
}

func TestCleanupRunStateDirs_AgesOutUnknownImportedRuns(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeClaudeCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeClaudeCode)
	setRecoveryTestRunStatus(t, repos, run, domain.RunStatusUnknown, nil)
	reconciler.runStateRoot = t.TempDir()
	dir := seedRunStateDir(t, reconciler.runStateRoot, run.ID)
	reconciler.clock = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }

	reconciler.cleanupRunStateDirs(context.Background())

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("unknown-status run state outlived retention: %v", err)
	}
}

func TestCleanupRunStateDirs_PrunesOnlyCachesWithinRetention(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	ended := time.Now()
	setRecoveryTestRunStatus(t, repos, run, domain.RunStatusComplete, &ended)
	reconciler.runStateRoot = t.TempDir()
	dir := seedRunStateDir(t, reconciler.runStateRoot, run.ID)

	reconciler.cleanupRunStateDirs(context.Background())
	for _, relative := range runStateCacheFiles {
		if _, err := os.Stat(filepath.Join(dir, relative)); err != nil {
			t.Fatalf("cache %s pruned inside the follow-up grace period: %v", relative, err)
		}
	}

	reconciler.clock = func() time.Time { return time.Now().Add(2 * time.Hour) }
	reconciler.cleanupRunStateDirs(context.Background())
	requireCachesPrunedStateKept(t, dir)
}

func TestCleanupRunStateDirs_RestingRuns(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    domain.RunStatus
		idle      time.Duration
		removeDir bool
	}{
		{"abandoned review", domain.RunStatusNeedsReview, 31 * 24 * time.Hour, true},
		{"recent review", domain.RunStatusNeedsReview, 2 * time.Hour, false},
		{"long parked", domain.RunStatusParked, 90 * 24 * time.Hour, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
			run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
			setRecoveryTestRunStatus(t, repos, run, test.status, nil)
			reconciler.runStateRoot = t.TempDir()
			dir := seedRunStateDir(t, reconciler.runStateRoot, run.ID)
			reconciler.clock = func() time.Time { return time.Now().Add(test.idle) }

			reconciler.cleanupRunStateDirs(context.Background())

			if test.removeDir {
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Fatalf("abandoned review state kept: %v", err)
				}
				return
			}
			requireCachesPrunedStateKept(t, dir)
		})
	}
}

func TestCleanupRunStateDirs_SkipsRunsUnderRecoveryTailing(t *testing.T) {
	reconciler, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	ended := time.Now()
	setRecoveryTestRunStatus(t, repos, run, domain.RunStatusComplete, &ended)
	reconciler.runStateRoot = t.TempDir()
	dir := seedRunStateDir(t, reconciler.runStateRoot, run.ID)
	reconciler.recoveryMu.Lock()
	if reconciler.tailers == nil {
		reconciler.tailers = map[uuid.UUID]context.CancelFunc{}
	}
	reconciler.tailers[run.ID] = func() {}
	reconciler.recoveryMu.Unlock()
	reconciler.clock = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }

	reconciler.cleanupRunStateDirs(context.Background())

	for _, relative := range append(append([]string{}, runStateCacheFiles...), runStateKeptFiles...) {
		if _, err := os.Stat(filepath.Join(dir, relative)); err != nil {
			t.Fatalf("state of a run under recovery tailing was removed (%s): %v", relative, err)
		}
	}
}

func newRecoveryTestReconciler(t *testing.T, rt domain.RunnerType) (*Reconciler, *database.Repositories, event.Store) {
	t.Helper()

	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)

	registry := runner.NewRegistry()
	if err := registry.Register(mocks.NewTranscriptReplayRunner(rt)); err != nil {
		t.Fatalf("register runner: %v", err)
	}

	reconciler := NewReconciler(
		repos.Runs,
		registry,
		WithReconcilerEvents(eventStore),
		WithReconcilerRunStateRoot(t.TempDir()),
		WithReconcilerConfig(ReconcilerConfig{
			Interval:          time.Hour,
			StaleThreshold:    time.Minute,
			MaxRecoveryAge:    10 * time.Minute,
			OrphanGracePeriod: time.Minute,
			MaxStaleRuns:      10,
			PendingThreshold:  time.Minute,
			KillOrphans:       true,
			AutoRecover:       true,
		}),
	)

	return reconciler, repos, eventStore
}

func TestReconcileReapsAgedPendingRunWithEvent(t *testing.T) {
	reconciler, repos, eventStore := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRunWithStatus(t, repos, domain.RunnerTypeCodex, domain.RunStatusPending)
	// Keep the test fast while exercising the same age comparison production
	// uses for a genuinely stranded queue entry.
	reconciler.config.PendingThreshold = time.Nanosecond

	reconciler.reconcile(context.Background())
	got, err := repos.Runs.Get(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("get reaped run: %v", err)
	}
	if got.Status != domain.RunStatusFailed {
		t.Fatalf("status = %s, want %s", got.Status, domain.RunStatusFailed)
	}
	if got.ErrorMsg == "" {
		t.Fatal("expected pending reap reason")
	}
	events, err := eventStore.Get(context.Background(), run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil {
		t.Fatalf("get events: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("expected explanatory pending reap event")
	}
}

func createRecoveryTestRun(t *testing.T, repos *database.Repositories, rt domain.RunnerType) *domain.Run {
	return createRecoveryTestRunWithStatus(t, repos, rt, domain.RunStatusRunning)
}

func createRecoveryTestRunWithStatus(t *testing.T, repos *database.Repositories, rt domain.RunnerType, status domain.RunStatus) *domain.Run {
	t.Helper()

	task := &domain.Task{
		ID:          uuid.New(),
		Title:       "Recovery test task",
		Description: "Validate transcript recovery",
		ScopePath:   ".",
		ProjectRoot: ".",
		Status:      domain.TaskStatusQueued,
	}
	if err := repos.Tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	now := time.Now().UTC()
	cfg := domain.DefaultRunConfig()
	cfg.RunnerType = rt
	run := &domain.Run{
		ID:             uuid.New(),
		TaskID:         task.ID,
		Tag:            uuid.NewString(),
		RunMode:        domain.RunModeInPlace,
		Status:         status,
		StartedAt:      &now,
		LastHeartbeat:  &now,
		Phase:          domain.RunPhaseExecuting,
		ApprovalState:  domain.ApprovalStateNone,
		ResolvedConfig: cfg,
	}
	if err := repos.Runs.Create(context.Background(), run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	return run
}

func writeRecoveryTranscript(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "transcript.ndjson")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return path
}

func appendRecoveryTranscript(t *testing.T, path, contents string) {
	t.Helper()

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open transcript append: %v", err)
	}
	defer func() { _ = f.Close() }()

	if _, err := f.WriteString(contents); err != nil {
		t.Fatalf("append transcript: %v", err)
	}
}

func startTaggedRunnerProcess(t *testing.T, runnerName, tag string) *exec.Cmd {
	t.Helper()

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, runnerName)
	script := "#!/bin/sh\nwhile true; do sleep 1; done\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write runner script: %v", err)
	}

	cmd := exec.Command(scriptPath, "--tag", tag)
	cmd.Env = envWithoutAgentMarkers(os.Environ())
	if err := cmd.Start(); err != nil {
		t.Fatalf("start runner script: %v", err)
	}

	time.Sleep(150 * time.Millisecond)
	return cmd
}

// envWithoutAgentMarkers prevents a fake child from inheriting the test
// runner's executor identity and being mistaken for a real managed process.
func envWithoutAgentMarkers(env []string) []string {
	clean := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if key == "VROOLI_RUN_ID" || key == "VROOLI_AGENT_IDENTITY_TOKEN" || strings.HasSuffix(key, "_AGENT_TAG") || key == "AGENT_TAG" {
			continue
		}
		clean = append(clean, entry)
	}
	return clean
}

func waitForRecoveryStatus(t *testing.T, repos *database.Repositories, runID uuid.UUID, want domain.RunStatus) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		run, err := repos.Runs.Get(context.Background(), runID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		if run.Status == want {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	run, err := repos.Runs.Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("get run after timeout: %v", err)
	}
	t.Fatalf("timed out waiting for status %s, got %s", want, run.Status)
}

func TestRestartPreservesExternallyAttachedSessionWithoutTranscript(t *testing.T) {
	r, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
	run.ExecutionMode = domain.ExecutionModeAttached
	run.RunnerPID = os.Getpid()
	run.ResolvedConfig = nil
	run.TranscriptPath = ""
	run.HarnessKind = "codex"
	run.HarnessSessionID = "external-session"
	if err := repos.Runs.Update(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	if err := r.RecoverInFlightRuns(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := repos.Runs.Get(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.RunStatusRunning || current.EndedAt != nil || current.ErrorMsg != "" {
		t.Fatalf("restart mistook live attached session for a managed transcript executor: status=%s ended=%v error=%s", current.Status, current.EndedAt, current.ErrorMsg)
	}
}

func TestAttachedRecoveryRepairsOnlyProvenLiveParserMisclassification(t *testing.T) {
	for _, mode := range []string{"live", "owner unavailable", "wrong process", "unrelated lease", "cancellation race", "token replacement race", "real review"} {
		t.Run(mode, func(t *testing.T) {
			r, repos, _ := newRecoveryTestReconciler(t, domain.RunnerTypeCodex)
			run := createRecoveryTestRun(t, repos, domain.RunnerTypeCodex)
			run.ExecutionMode = domain.ExecutionModeAttached
			run.RunnerPID = os.Getpid()
			run.ResolvedConfig = nil
			run.HarnessKind = "codex"
			run.HarnessSessionID = "attached-anchor"
			run.WebConsoleSessionID = "wc"
			run.IdentityTokenHash = "original-anchor"
			if err := repos.Runs.Update(t.Context(), run); err != nil {
				t.Fatal(err)
			}
			if _, err := r.recordRecoveredInterruption(t.Context(), run, missingRecoveryParser); err != nil {
				t.Fatal(err)
			}
			if mode == "real review" {
				run.ErrorMsg = "explicit operator review"
				if err := repos.Runs.Update(t.Context(), run); err != nil {
					t.Fatal(err)
				}
			}
			before, err := repos.Runs.Get(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			binding, err := cliutil.ObserveProcessBinding(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			r.sessionBindingProofReader = SessionBindingProofReaderFunc(func(ctx context.Context, request SessionBindingRequest) (SessionBindingProof, error) {
				if mode == "owner unavailable" {
					return SessionBindingProof{}, context.DeadlineExceeded
				}
				if mode == "cancellation race" || mode == "token replacement race" {
					competing, err := repos.Runs.Get(ctx, request.RunID)
					if err != nil {
						return SessionBindingProof{}, err
					}
					if mode == "cancellation race" {
						now := time.Now()
						competing.CancelRequestedAt = &now
					} else {
						competing.IdentityTokenHash = "replacement-anchor"
					}
					if err := repos.Runs.Update(ctx, competing); err != nil {
						return SessionBindingProof{}, err
					}
				}
				proof := SessionBindingProof{ProofVersion: sessionBindingProofVersion, RunID: request.RunID.String(), HarnessSessionID: request.HarnessSessionID, LeaseSessionID: request.RunID.String(), WebConsoleSessionID: request.WebConsoleSessionID, HarnessKind: request.HarnessKind, OwnerKind: "web-console-session", Binding: binding}
				if mode == "wrong process" {
					proof.Binding.PID++
				}
				if mode == "unrelated lease" {
					proof.LeaseSessionID = "another-session"
				}
				return proof, nil
			})
			if err := r.RecoverInFlightRuns(t.Context()); err != nil {
				t.Fatal(err)
			}
			stillReview, err := repos.Runs.Get(t.Context(), run.ID)
			if err != nil || stillReview.Status != domain.RunStatusNeedsReview {
				t.Fatalf("startup changed resting review: %v %v", stillReview, err)
			}
			// Historical misclassification repair remains explicitly invoked.
			_, _ = r.RecoverRun(t.Context(), run.ID)
			after, err := repos.Runs.Get(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode != "live" {
				if after.Status != domain.RunStatusNeedsReview || after.EndedAt == nil {
					t.Fatalf("unproven recovery changed lifecycle: %+v", after)
				}
				return
			}
			if after.Status != domain.RunStatusRunning || after.EndedAt != nil || after.ErrorMsg != "" || after.LifecycleVersion != before.LifecycleVersion+1 {
				t.Fatalf("verified live session was not restored with lifecycle fencing: %+v", after)
			}
			if after.IdentityTokenHash != before.IdentityTokenHash || after.StartedAt == nil || !after.StartedAt.Equal(*before.StartedAt) || after.OwnerEpoch != before.OwnerEpoch || after.Result != nil {
				t.Fatal("restoration changed credentials, original start, owner or outcome")
			}
		})
	}
}
