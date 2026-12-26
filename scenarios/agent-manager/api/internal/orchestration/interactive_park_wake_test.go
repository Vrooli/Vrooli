package orchestration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/webconsole"
	"agent-manager/internal/domain"
	"agent-manager/internal/identity"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/orchestration/testutil/mocks"
	"agent-manager/internal/repository"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
)

type failNextRunStatusEventStore struct {
	event.Store
	err       error
	remaining atomic.Int32
}

func (s *failNextRunStatusEventStore) Append(ctx context.Context, runID uuid.UUID, events ...*domain.RunEvent) error {
	for _, evt := range events {
		if evt != nil && evt.EventType == domain.EventTypeStatus && s.remaining.CompareAndSwap(1, 0) {
			return s.err
		}
	}
	return s.Store.Append(ctx, runID, events...)
}

type recordingNativeGoalSessions struct {
	*recordingSessions
	goalStatus        string
	goalWrites        int
	lastExpectedOwner string
}

func (s *recordingNativeGoalSessions) SetNativeGoalForSession(_ context.Context, _, _, expectedOwner, _, status string, _ webconsole.NativeGoalOrigin, _ *int64) (string, error) {
	s.goalWrites++
	s.lastExpectedOwner = expectedOwner
	s.goalStatus = status
	return status, nil
}

func (s *recordingNativeGoalSessions) SendPromptForNativeOwner(ctx context.Context, session, thread, owner, prompt, source string) (webconsole.PromptSubmission, error) {
	return (&cancellationAwareNativeWakeSessions{s.recordingSessions}).SendPromptForNativeOwner(ctx, session, thread, owner, prompt, source)
}

func TestReviewTimerRefusalPreservesInteractiveNativeGoal(t *testing.T) {
	ctx := t.Context()
	runs, sessions, svc, run := setupNativeGoalContinuation(t, "finish the parked task", false)
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	registerReviewCodexRunner(t, svc)
	sessions.nativeOwner = "fixture-owner"
	sessions.nativeThread = run.SessionID
	native := &recordingNativeGoalSessions{recordingSessions: sessions, goalStatus: "active"}
	svc.interactiveSessions = native

	_, err := svc.ParkRun(ctx, ParkRunInput{RunID: run.ID, Producer: ProducerReviewTimer,
		Key: time.Now().Add(-time.Second).Format(time.RFC3339Nano), ExpectedNativeOwnerGeneration: "fixture-owner",
		ExpectedNativeGoalObjective: reviewObjectiveForTest(t, svc, run)})
	if err == nil || !strings.Contains(err.Error(), "review time must allow the parked turn to end") {
		t.Fatalf("elapsed review timer returned %v", err)
	}
	if native.goalStatus != "active" {
		t.Fatalf("refused timer changed native goal status to %q", native.goalStatus)
	}
	retained, err := svc.GetRun(ctx, run.ID)
	if err != nil || retained.Status != domain.RunStatusRunning || retained.AwaitHandle != nil {
		t.Fatalf("refused timer changed stored run: run=%+v err=%v", retained, err)
	}
}

type reviewManagedCodexRunner struct{ *mocks.TranscriptReplayRunner }

func (*reviewManagedCodexRunner) PID(uuid.UUID) int { return 0 }

func TestReviewTimerWriteFailurePreservesNativePause(t *testing.T) {
	runs, sessions, svc, run := setupNativeGoalContinuation(t, "review at deadline", false)
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := runs.Update(t.Context(), run); err != nil {
		t.Fatal(err)
	}
	registerReviewCodexRunner(t, svc)
	sessions.nativeOwner = "fixture-owner"
	sessions.nativeThread = run.SessionID
	native := &recordingNativeGoalSessions{recordingSessions: sessions, goalStatus: "paused"}
	svc.interactiveSessions = native
	svc.runs = &failOnceRunUpdateRepository{RunRepository: runs, failNext: true}

	key := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	_, err := svc.ParkRun(t.Context(), ParkRunInput{RunID: run.ID, Producer: ProducerReviewTimer,
		Key: key, ExpectedNativeOwnerGeneration: "fixture-owner", ExpectedNativeGoalObjective: reviewObjectiveForTest(t, svc, run)})
	if err == nil || !strings.Contains(err.Error(), "injected run state persistence failure") {
		t.Fatalf("expected park persistence error, got %v", err)
	}
	if native.goalStatus != "paused" {
		t.Fatalf("failed park changed native goal to %q", native.goalStatus)
	}
	stored, err := runs.Get(t.Context(), run.ID)
	if err != nil || stored.Status != domain.RunStatusRunning || stored.AwaitHandle != nil {
		t.Fatalf("failed park changed run: %+v, %v", stored, err)
	}
}

func TestManagedReviewTimerRefusesReplacedNativeOwnerBeforePark(t *testing.T) {
	ctx := t.Context()
	runs, sessions, svc, run := setupNativeGoalContinuation(t, "review at deadline", false)
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	registerReviewCodexRunner(t, svc)
	// The settlement receipt was captured for a previous generation. The
	// retained session now names its replacement owner.
	sessions.nativeOwner = "replacement-owner"
	sessions.nativeThread = run.SessionID
	native := &recordingNativeGoalSessions{recordingSessions: sessions, goalStatus: "active"}
	svc.interactiveSessions = native
	registry := NewAwaitRegistry(svc, NewReviewTimerWaiter())
	svc.SetAwaitRegistry(registry)
	t.Cleanup(registry.Stop)

	key := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	if _, err := svc.ParkRun(ctx, ParkRunInput{RunID: run.ID, Producer: ProducerReviewTimer, Key: key,
		ExpectedNativeOwnerGeneration: "old-owner-generation", ExpectedNativeGoalObjective: reviewObjectiveForTest(t, svc, run)}); err == nil {
		t.Fatal("review timer for replaced owner generation was accepted")
	}
	stored, err := runs.Get(ctx, run.ID)
	if err != nil || stored == nil || stored.Status != domain.RunStatusRunning || stored.AwaitHandle != nil {
		t.Fatalf("stale generation changed run lifecycle: run=%#v err=%v", stored, err)
	}
	if native.goalWrites != 0 || native.goalStatus != "active" || native.nativeReads != 0 || registry.Watching(run.ID) {
		t.Fatalf("stale generation reached native goal or park effects: goalWrites=%d goal=%q nativeReads=%d watching=%t",
			native.goalWrites, native.goalStatus, native.nativeReads, registry.Watching(run.ID))
	}
}

func TestManagedReviewTimerRefusesChangedNativeObservationBeforePark(t *testing.T) {
	ctx := t.Context()
	runs, sessions, svc, run := setupNativeGoalContinuation(t, "review at deadline", false)
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	registerReviewCodexRunner(t, svc)
	sessions.nativeOwner = "receipt-owner"
	sessions.nativeThread = run.SessionID
	sessions.nativeObservationGeneration = "replacement-owner"
	native := &recordingNativeGoalSessions{recordingSessions: sessions, goalStatus: "active"}
	svc.interactiveSessions = native
	registry := NewAwaitRegistry(svc, NewReviewTimerWaiter())
	svc.SetAwaitRegistry(registry)
	t.Cleanup(registry.Stop)

	key := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	if _, err := svc.ParkRun(ctx, ParkRunInput{RunID: run.ID, Producer: ProducerReviewTimer, Key: key,
		ExpectedNativeOwnerGeneration: "receipt-owner", ExpectedNativeGoalObjective: reviewObjectiveForTest(t, svc, run)}); err == nil {
		t.Fatal("review timer ignored a replaced native observation generation")
	}
	stored, err := runs.Get(ctx, run.ID)
	if err != nil || stored == nil || stored.Status != domain.RunStatusRunning || stored.AwaitHandle != nil {
		t.Fatalf("changed observation generation changed run lifecycle: run=%#v err=%v", stored, err)
	}
	if native.goalWrites != 0 || native.goalStatus != "active" || native.nativeReads != 1 || registry.Watching(run.ID) {
		t.Fatalf("changed observation generation reached native goal or park effects: goalWrites=%d goal=%q nativeReads=%d watching=%t",
			native.goalWrites, native.goalStatus, native.nativeReads, registry.Watching(run.ID))
	}
}

func TestReviewTimerWakesExactManagedCodexThread(t *testing.T) {
	ctx := t.Context()
	runs, sessions, svc, run := setupNativeGoalContinuation(t, "review the retained decision at its deadline", true)
	svc.runStateRoot = t.TempDir()
	state, err := runstate.Open(run.ID, runstate.OpenOptions{RootDir: svc.runStateRoot, RunnerType: domain.RunnerTypeCodex})
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Close(); err != nil {
		t.Fatal(err)
	}
	registerReviewCodexRunner(t, svc)
	svc.identitySecret = []byte("test-review-managed-codex-identity")
	now := time.Now()
	token, err := identity.GenerateToken(&identity.Claims{
		RunID: run.ID, TaskID: run.TaskID, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix(),
		Meta: map[string]string{"web_console_session_id": run.WebConsoleSessionID},
	}, svc.identitySecret)
	if err != nil {
		t.Fatal(err)
	}
	run.IdentityTokenHash = identity.HashToken(token)
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	sessions.nativeOwner = "review-parent-owner"
	sessions.nativeThread = run.SessionID
	native := &recordingNativeGoalSessions{recordingSessions: sessions, goalStatus: "active"}
	svc.interactiveSessions = native
	registry := NewAwaitRegistry(svc, NewReviewTimerWaiter())
	svc.SetAwaitRegistry(registry)
	t.Cleanup(registry.Stop)

	for review := 1; review <= 2; review++ {
		reviewAt := time.Now().UTC().Add(DefaultParkTurnEndGrace + time.Second)
		key := reviewAt.Format(time.RFC3339Nano)
		parked, err := svc.ParkRunFromAgent(ctx, ParkRunFromAgentRequest{
			RunID: run.ID, Producer: ProducerReviewTimer, Key: key, IdentityToken: token,
		})
		if err != nil || parked.Refused || parked.Run.Status != domain.RunStatusParked || native.goalStatus != "paused" {
			t.Fatalf("managed review %d park: run=%+v native goal=%q err=%v", review, parked, native.goalStatus, err)
		}
		awaitManagedCodexReview(t, svc, sessions, run, reviewAt, review)
		if native.goalStatus != "paused" {
			t.Fatalf("review %d prompt changed the native goal from paused to %q", review, native.goalStatus)
		}
	}
}

func registerReviewCodexRunner(t *testing.T, svc *Orchestrator) {
	t.Helper()
	replay := mocks.NewTranscriptReplayRunner(domain.RunnerTypeCodex)
	caps := replay.Capabilities()
	caps.SpawnCapabilities = []runner.SpawnCapability{{ExecutionMode: string(domain.ExecutionModeInteractive),
		SandboxModes: []string{string(domain.SandboxModeOff), string(domain.SandboxModeTracking), string(domain.SandboxModeProtected)}, NativeObjective: true}}
	replay.SetCapabilities(caps)
	if err := svc.runners.Register(&reviewManagedCodexRunner{replay}); err != nil {
		t.Fatal(err)
	}
}

func reviewObjectiveForTest(t *testing.T, svc *Orchestrator, run *domain.Run) string {
	t.Helper()
	selected, err := svc.runners.Get(domain.RunnerTypeCodex)
	if err != nil || selected == nil {
		t.Fatalf("resolve review Codex runner: %v", err)
	}
	return nativeObjectiveFor(run, selected.Capabilities())
}

func awaitManagedCodexReview(t *testing.T, svc *Orchestrator, sessions *recordingSessions, run *domain.Run, reviewAt time.Time, review int) {
	t.Helper()
	key := reviewAt.Format(time.RFC3339Nano)
	wait := time.NewTimer(time.Until(reviewAt) + 5*time.Second)
	defer wait.Stop()
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-wait.C:
			t.Fatalf("managed Codex run did not receive timer continuation %d", review)
		case <-poll.C:
			resumed, err := svc.GetStoredRun(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if resumed.Status == domain.RunStatusParked {
				continue
			}
			if resumed.Status != domain.RunStatusRunning || resumed.SessionID != run.SessionID ||
				resumed.WebConsoleSessionID != run.WebConsoleSessionID || resumed.AwaitHandle != nil ||
				resumed.LastAwaitKey != ProducerReviewTimer+":"+key || resumed.LastAwaitResolvedAt == nil ||
				resumed.LastAwaitResolvedAt.Before(reviewAt) || !strings.Contains(resumed.LastAwaitResult, key) {
				t.Fatalf("review %d did not preserve the run, thread and receipt: %+v", review, resumed)
			}
			sessions.mu.Lock()
			defer sessions.mu.Unlock()
			if len(sessions.promptText) != review || !strings.Contains(sessions.promptText[review-1], key) ||
				len(sessions.sessionIDs) != review || sessions.sessionIDs[review-1] != run.WebConsoleSessionID {
				t.Fatalf("review %d delivered to wrong receiver: sessions=%v prompts=%v", review, sessions.sessionIDs, sessions.promptText)
			}
			t.Logf("review %d delivery lag at receipt: %s", review, resumed.LastAwaitResolvedAt.Sub(reviewAt))
			return
		}
	}
}

func parkInteractiveRunForWake(t *testing.T) (*recordingSessions, *Orchestrator, *domain.Run) {
	t.Helper()

	runs, sessions, svc, run := setupNativeGoalContinuation(t, "finish the exact parked task", true)
	svc.runStateRoot = t.TempDir()
	run.Status = domain.RunStatusRunning
	run.Phase = domain.RunPhaseExecuting
	run.EndedAt = nil
	if err := runs.Update(context.Background(), run); err != nil {
		t.Fatalf("mark interactive run running before park: %v", err)
	}
	parked, err := svc.ParkRun(context.Background(), ParkRunInput{
		RunID:    run.ID,
		Producer: "test-genie",
		Key:      "interactive-wake",
	})
	if err != nil {
		t.Fatalf("ParkRun: %v", err)
	}
	if parked.Status != domain.RunStatusParked || parked.AwaitHandle == nil {
		t.Fatalf("parked interactive run = status %s, handle %+v", parked.Status, parked.AwaitHandle)
	}
	return sessions, svc, parked
}

func wakeCodecContinueCounter(t *testing.T, svc *Orchestrator) *atomic.Int32 {
	t.Helper()
	selected, err := svc.runners.Get(domain.RunnerTypeClaudeCode)
	if err != nil {
		t.Fatalf("get test runner: %v", err)
	}
	wrapped, ok := selected.(*nativeObjectiveReplayRunner)
	if !ok {
		t.Fatalf("test runner type = %T, want native objective wrapper", selected)
	}
	wrapped.capabilities.SupportsContinuation = true
	replay, ok := wrapped.Runner.(*mocks.TranscriptReplayRunner)
	if !ok {
		t.Fatalf("wrapped runner type = %T, want transcript replay runner", wrapped.Runner)
	}
	calls := &atomic.Int32{}
	replay.ContinueFunc = func(context.Context, runner.ContinueRequest) (*runner.ExecuteResult, error) {
		calls.Add(1)
		return &runner.ExecuteResult{Success: true}, nil
	}
	return calls
}

func TestWakeRunContinuesParkedInteractiveSessionInPlaceAndReplayIsNoOp(t *testing.T) {
	ctx := context.Background()
	sessions, svc, parked := parkInteractiveRunForWake(t)
	codecContinues := wakeCodecContinueCounter(t, svc)

	// A parked run can still have its prior interactive tail registered. Wake
	// must drain that exact old driver before attaching the next turn's driver.
	oldCtx, oldDriver := svc.interactiveDrivers.register(context.Background(), parked.ID)
	oldDriverDone := make(chan struct{})
	go func() {
		<-oldCtx.Done()
		svc.interactiveDrivers.finish(parked.ID, oldDriver)
		close(oldDriverDone)
	}()

	const result = "the exact producer returned this result"
	woken, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: result})
	if err != nil {
		t.Fatalf("WakeRun: %v", err)
	}
	if woken.Status != domain.RunStatusRunning || woken.AwaitHandle != nil {
		t.Fatalf("woken interactive run = status %s handle %+v, want running with no await handle", woken.Status, woken.AwaitHandle)
	}
	if woken.LastAwaitKey != "test-genie:interactive-wake" || woken.LastAwaitResult != result || woken.LastAwaitResolvedAt == nil {
		t.Fatalf("wake bookkeeping = key %q result %q resolved %v", woken.LastAwaitKey, woken.LastAwaitResult, woken.LastAwaitResolvedAt)
	}
	if woken.LastWakeSeq != parked.TranscriptLastSeq {
		t.Fatalf("LastWakeSeq=%d, want exact parked transcript sequence %d", woken.LastWakeSeq, parked.TranscriptLastSeq)
	}
	select {
	case <-oldDriverDone:
	case <-time.After(time.Second):
		t.Fatal("prior parked interactive driver was not cancelled and drained")
	}

	sessions.mu.Lock()
	promptText := append([]string(nil), sessions.promptText...)
	sessionIDs := append([]string(nil), sessions.sessionIDs...)
	promptSources := append([]string(nil), sessions.promptSrc...)
	sessions.mu.Unlock()
	if len(promptText) != 1 || !strings.Contains(promptText[0], result) {
		t.Fatalf("interactive wake prompts = %q, want one formatted prompt containing the exact result", promptText)
	}
	if len(sessionIDs) != 1 || sessionIDs[0] != parked.WebConsoleSessionID {
		t.Fatalf("wake session IDs = %q, want retained session %q", sessionIDs, parked.WebConsoleSessionID)
	}
	if len(promptSources) != 1 || promptSources[0] != interactiveRunSource(parked.ID) {
		t.Fatalf("wake prompt sources = %q, want exact run attribution %q", promptSources, interactiveRunSource(parked.ID))
	}
	if codecContinues.Load() != 0 {
		t.Fatalf("parked interactive wake used codec Continue %d times", codecContinues.Load())
	}

	// Replaying the same notification sees the durable running state and cannot
	// type a second prompt into the retained session.
	if _, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "duplicate must be ignored"}); err != nil {
		t.Fatalf("duplicate WakeRun: %v", err)
	}
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	if len(sessions.promptText) != 1 {
		t.Fatalf("duplicate wake typed another prompt: %q", sessions.promptText)
	}
}

func TestWakeRunInteractiveContinuesCommittedWakeWhenStatusEventAppendFails(t *testing.T) {
	ctx := context.Background()
	sessions, svc, parked := parkInteractiveRunForWake(t)
	codecContinues := wakeCodecContinueCounter(t, svc)
	eventErr := errors.New("interactive wake status event append unavailable")
	failingStore := &failNextRunStatusEventStore{Store: svc.events, err: eventErr}
	failingStore.remaining.Store(1)
	svc.events = failingStore

	woken, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "reread current effort feedback"})
	if !errors.Is(err, eventErr) {
		t.Fatalf("WakeRun error = %v, want committed status-event error", err)
	}
	if woken == nil || woken.Status != domain.RunStatusRunning || woken.AwaitHandle != nil {
		t.Fatalf("WakeRun did not return the committed running owner: %+v", woken)
	}
	if codecContinues.Load() != 0 {
		t.Fatalf("interactive status event failure incorrectly fell through to codec Continue: %d", codecContinues.Load())
	}
	sessions.mu.Lock()
	got := append([]string(nil), sessions.promptText...)
	sessions.mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "reread current effort feedback") {
		t.Fatalf("committed interactive wake did not submit one retained-session prompt: %q", got)
	}
	svc.interactiveDrivers.cancelAndWait(parked.ID)
}

func TestWakeRunInteractiveMissingSessionRetainsParkedAwait(t *testing.T) {
	ctx := context.Background()
	sessions, svc, parked := parkInteractiveRunForWake(t)
	codecContinues := wakeCodecContinueCounter(t, svc)
	sessions.getNotFound = true

	if _, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "must not dispatch"}); err == nil || !domain.IsPreEffectRefusal(err) {
		t.Fatalf("missing interactive session error = %v, want pre-effect refusal", err)
	}
	stored, err := svc.GetStoredRun(ctx, parked.ID)
	if err != nil {
		t.Fatalf("read parked run after missing session: %v", err)
	}
	if stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.AwaitHandle.Key != parked.AwaitHandle.Key {
		t.Fatalf("missing-session wake changed parked owner: status=%s handle=%+v", stored.Status, stored.AwaitHandle)
	}
	if stored.LastAwaitResolvedAt != nil || stored.LastAwaitResult != "" {
		t.Fatalf("missing-session wake persisted a resolution: key=%q result=%q at=%v", stored.LastAwaitKey, stored.LastAwaitResult, stored.LastAwaitResolvedAt)
	}
	if codecContinues.Load() != 0 {
		t.Fatalf("missing-session wake used codec Continue %d times", codecContinues.Load())
	}
	if got := sessions.callLog(); len(got) != 0 {
		t.Fatalf("missing-session wake reached prompt transport: %v", got)
	}
}

func TestInteractiveWakeAmbiguityCannotBeAutomaticallyReplayed(t *testing.T) {
	for _, beforeEffect := range []bool{false, true} {
		name := "lost acknowledgement"
		if beforeEffect {
			name = "native pre-effect refusal"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			sessions, svc, parked := parkInteractiveRunForWake(t)
			sessions.promptErr = errors.New("receiver acknowledgement lost")
			if beforeEffect {
				sessions.promptErr = webconsole.ErrNativePromptRefused
			}
			_, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "retained producer result"})
			if err == nil || domain.IsPreEffectRefusal(err) != beforeEffect {
				t.Fatalf("wake failure classification = %v", err)
			}
			stored, err := svc.GetStoredRun(ctx, parked.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.LastAwaitResult != "retained producer result" || stored.WebConsoleSessionID != parked.WebConsoleSessionID || stored.SessionID != parked.SessionID {
				t.Fatalf("delivery failure lost parked recovery evidence: %+v", stored)
			}
			receipt, err := svc.idempotency.(repository.ContinuationIdempotencyRepository).CheckContinuation(ctx, fmt.Sprintf("interactive-wake/%s/%d", parked.ID, parked.LifecycleVersion))
			if err != nil || receipt == nil {
				t.Fatalf("wake receipt absent: %+v %v", receipt, err)
			}
			if beforeEffect {
				if receipt.Status != domain.IdempotencyStatusFailed {
					t.Fatalf("pre-effect refusal was not retryable: %+v", receipt)
				}
				return
			}
			if receipt.Status != domain.IdempotencyStatusPending || !strings.Contains(stored.LastHandoff, "agent recovery") {
				t.Fatalf("uncertain delivery lost pending reservation: %+v %q", receipt, stored.LastHandoff)
			}
			if _, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "retained producer result"}); err == nil {
				t.Fatal("unknown delivery reservation permitted replay")
			}
			if calls := sessions.callLog(); len(calls) != 1 || calls[0] != "sendprompt" {
				t.Fatalf("unknown delivery was replayed or terminated executor: %v", calls)
			}
		})
	}
}

type failInteractiveWakeCommit struct {
	repository.RunRepository
	fail bool
}

func (r *failInteractiveWakeCommit) UpdateInteractiveContinuation(ctx context.Context, run *domain.Run, status domain.RunStatus, prior *time.Time) error {
	if r.fail {
		r.fail = false
		return domain.NewStateError("Run", "fixture CAS conflict", "continue", "injected post-delivery persistence failure")
	}
	return r.RunRepository.UpdateInteractiveContinuation(ctx, run, status, prior)
}

func TestVerifiedInteractiveWakeCommitFailureRetainsNonReplayReservation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		name := "CAS failure"
		if canceled {
			name = "caller canceled after verified delivery"
		}
		t.Run(name, func(t *testing.T) {
			sessions, svc, parked := parkInteractiveRunForWake(t)
			if !canceled {
				svc.runs = &failInteractiveWakeCommit{RunRepository: svc.runs, fail: true}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if canceled {
				sessions.onPrompt = cancel
			}
			_, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "accepted provider result"})
			if err == nil || domain.IsPreEffectRefusal(err) {
				t.Fatalf("post-delivery failure classified as refusal: %v", err)
			}
			stored, err := svc.GetStoredRun(t.Context(), parked.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.LastAwaitResult != "accepted provider result" || stored.InteractiveInvocationStartedAt != nil || !strings.Contains(stored.LastHandoff, "do not resend") {
				t.Fatalf("post-delivery failure lost durable recovery fence: %+v", stored)
			}
			if _, err := svc.WakeRun(t.Context(), WakeRunInput{RunID: parked.ID, Result: "accepted provider result"}); err == nil {
				t.Fatal("verified but uncommitted wake was replayed")
			}
			if calls := sessions.callLog(); len(calls) != 1 || calls[0] != "sendprompt" {
				t.Fatalf("provider received duplicate or termination effect: %v", calls)
			}
		})
	}
}

func TestInteractiveWakeRequiresDurableReservationBeforeDelivery(t *testing.T) {
	sessions, svc, parked := parkInteractiveRunForWake(t)
	svc.idempotency = nil
	if _, err := svc.WakeRun(t.Context(), WakeRunInput{RunID: parked.ID, Result: "do not submit without durable owner"}); err == nil || !domain.IsPreEffectRefusal(err) {
		t.Fatalf("missing reservation owner did not refuse: %v", err)
	}
	stored, err := svc.GetStoredRun(t.Context(), parked.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.LastAwaitResolvedAt != nil || len(sessions.callLog()) != 0 {
		t.Fatalf("missing owner caused wake effects: run=%+v calls=%v", stored, sessions.callLog())
	}
}

func TestWakeRunCodexRefusesMissingRunScopedTailContextBeforeEffects(t *testing.T) {
	ctx := context.Background()
	sessions, svc, parked := parkInteractiveRunForWake(t)
	parked.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := svc.runs.Update(ctx, parked); err != nil {
		t.Fatalf("mark parked run as Codex: %v", err)
	}
	// Model a failed run-state-root resolution. The prior driver must remain
	// untouched because WakeRun cannot safely attach a Codex transcript tail.
	svc.runStateRoot = ""
	oldCtx, oldDriver := svc.interactiveDrivers.register(context.Background(), parked.ID)
	defer svc.interactiveDrivers.finish(parked.ID, oldDriver)

	if _, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "must remain parked"}); err == nil || !domain.IsPreEffectRefusal(err) || !strings.Contains(err.Error(), "run-scoped transcript directory") {
		t.Fatalf("unscoped Codex wake error = %v, want a pre-effect scope refusal", err)
	}
	stored, err := svc.GetStoredRun(ctx, parked.ID)
	if err != nil {
		t.Fatalf("read retained run: %v", err)
	}
	if stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.LastAwaitResolvedAt != nil || stored.AwaitHandle.Key != parked.AwaitHandle.Key {
		t.Fatalf("unscoped wake changed retained owner: status=%s handle=%+v resolved=%v", stored.Status, stored.AwaitHandle, stored.LastAwaitResolvedAt)
	}
	select {
	case <-oldCtx.Done():
		t.Fatal("unscoped wake cancelled the prior interactive driver before refusing")
	default:
	}
	if got := sessions.callLog(); len(got) != 0 {
		t.Fatalf("unscoped wake reached session effects: %v", got)
	}
}

func TestWakeRunInteractiveStillFencesDifferentCurrentTaskOwner(t *testing.T) {
	ctx := context.Background()
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	sessions := newRecordingSessions()
	svc := New(repos.Profiles, repos.Tasks, repos.Runs,
		WithInteractiveSessions(sessions), WithEvents(eventStore), WithRunners(newNativeObjectiveRegistry(t)),
		WithRunStateRoot(t.TempDir()), newCurrentModelPolicyFixtureOption(t))
	task := interactiveTestTask(t, svc)
	owner := &domain.Run{
		ID: uuid.New(), TaskID: task.ID, Tag: "current-interactive-owner",
		RunMode: domain.RunModeInPlace, Status: domain.RunStatusPending, Phase: domain.RunPhaseQueued,
		ApprovalState: domain.ApprovalStateNone,
	}
	if err := repos.Runs.CreateTaskAttempt(ctx, task, task, owner, nil); err != nil {
		t.Fatalf("create exact current Task attempt: %v", err)
	}
	old := time.Now().Add(-time.Minute)
	runID := uuid.New()
	parked := &domain.Run{
		ID: runID, TaskID: task.ID, Tag: runID.String(), RunMode: domain.RunModeInPlace,
		ExecutionMode: domain.ExecutionModeInteractive, WebConsoleSessionID: "wc-wrong-owner",
		SessionID: "provider-wrong-owner", Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting,
		StartedAt: &old, LastHeartbeat: &old, ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeClaudeCode},
		ApprovalState: domain.ApprovalStateNone, CreatedAt: old, UpdatedAt: old,
	}
	if err := repos.Runs.Create(ctx, parked); err != nil {
		t.Fatalf("create named interactive run: %v", err)
	}
	if _, err := svc.ParkRun(ctx, ParkRunInput{RunID: parked.ID, Producer: "test-genie", Key: "interactive-wrong-owner"}); err != nil {
		t.Fatalf("ParkRun: %v", err)
	}
	codecContinues := wakeCodecContinueCounter(t, svc)

	if _, err := svc.WakeRun(ctx, WakeRunInput{RunID: parked.ID, Result: "must remain with the current owner"}); err == nil || !strings.Contains(err.Error(), "requested Run no longer owns the Task") {
		t.Fatalf("wrong-owner interactive wake error = %v", err)
	}
	stored, err := svc.GetStoredRun(ctx, parked.ID)
	if err != nil || stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil {
		t.Fatalf("wrong-owner wake changed parked run: %+v err=%v", stored, err)
	}
	if codecContinues.Load() != 0 || len(sessions.callLog()) != 0 {
		t.Fatalf("wrong-owner wake reached a runner or session: codec=%d calls=%v", codecContinues.Load(), sessions.callLog())
	}
}

// Cancel only after the resolved result and reservation have been persisted,
// immediately before the receiver is invoked. All storage is test-private.
type cancelAfterWakeEvidenceUpdate struct {
	repository.RunRepository
	cancel context.CancelFunc
}

func (r *cancelAfterWakeEvidenceUpdate) Update(ctx context.Context, run *domain.Run) error {
	if err := r.RunRepository.Update(ctx, run); err != nil {
		return err
	}
	if run.Status == domain.RunStatusParked && run.LastAwaitResult != "" && r.cancel != nil {
		cancel := r.cancel
		r.cancel = nil
		cancel()
	}
	return nil
}

type cancellationAwareNativeWakeSessions struct{ *recordingSessions }

func (s *cancellationAwareNativeWakeSessions) SendPromptForNativeOwner(ctx context.Context, session, thread, owner, prompt, source string) (webconsole.PromptSubmission, error) {
	if ctx.Err() != nil {
		return webconsole.PromptSubmission{}, fmt.Errorf("%w: %v", webconsole.ErrNativePromptRefused, ctx.Err())
	}
	if owner != s.nativeOwner || thread != s.nativeThread {
		return webconsole.PromptSubmission{}, webconsole.ErrNativePromptRefused
	}
	return s.SendPrompt(ctx, session, prompt, source)
}

func TestInteractiveWakeCanceledBeforeDeliveryReleasesProvenNoEffectReceipt(t *testing.T) {
	sessions, svc, parked := parkInteractiveRunForWake(t)
	if err := svc.runners.Register(mocks.NewTranscriptReplayRunner(domain.RunnerTypeCodex)); err != nil {
		t.Fatal(err)
	}
	parked.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
	if err := svc.runs.Update(t.Context(), parked); err != nil {
		t.Fatal(err)
	}
	sessions.nativeOwner = "cancel-test-owner"
	sessions.nativeThread = parked.SessionID
	svc.interactiveSessions = &cancellationAwareNativeWakeSessions{sessions}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc.runs = &cancelAfterWakeEvidenceUpdate{RunRepository: svc.runs, cancel: cancel}
	input := WakeRunInput{RunID: parked.ID, Result: "same durable producer result"}
	if _, err := svc.WakeRun(ctx, input); err == nil || !domain.IsPreEffectRefusal(err) {
		t.Fatalf("canceled delivery error=%v, want proven pre-effect refusal", err)
	}
	if calls := sessions.callLog(); len(calls) != 0 {
		t.Fatalf("canceled attempt delivered input: %v", calls)
	}
	receipt, err := svc.idempotency.(repository.ContinuationIdempotencyRepository).CheckContinuation(t.Context(), fmt.Sprintf("interactive-wake/%s/%d", parked.ID, parked.LifecycleVersion))
	if err != nil || receipt == nil || receipt.Status != domain.IdempotencyStatusFailed {
		t.Fatalf("canceled no-effect attempt is not durably retryable: receipt=%+v err=%v", receipt, err)
	}
	stored, err := svc.GetStoredRun(t.Context(), parked.ID)
	if err != nil || stored.Status != domain.RunStatusParked || stored.AwaitHandle == nil || stored.LastAwaitResult != input.Result {
		t.Fatalf("canceled wake lost retained result/binding: run=%+v err=%v", stored, err)
	}
	resumed, err := svc.WakeRun(t.Context(), input)
	if err != nil || resumed == nil || resumed.Status != domain.RunStatusRunning {
		t.Fatalf("same wake cannot retry after proven no effect: run=%+v err=%v", resumed, err)
	}
	if calls := sessions.callLog(); len(calls) != 1 || calls[0] != "sendprompt" {
		t.Fatalf("retry did not deliver exactly one prompt: %v", calls)
	}
	svc.interactiveDrivers.cancelAndWait(parked.ID)
}
