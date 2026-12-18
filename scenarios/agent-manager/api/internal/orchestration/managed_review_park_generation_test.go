package orchestration

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/webconsole"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/orchestration/testutil/mocks"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

type reviewParkGenerationSessions struct {
	webconsole.SessionController
	info               webconsole.SessionInfo
	observation        webconsole.NativeAgentObservation
	observationErr     error
	goalWrites         int
	goalExpectedOwner  string
	goalObjective      string
	goalStatus         string
	requestedObjective string
}

type retainedReviewReader struct {
	schedule domain.ManagedReviewSchedule
	err      error
}

func (r retainedReviewReader) GetRetainedReview(context.Context, string) (domain.ManagedReviewSchedule, error) {
	return r.schedule, r.err
}

type countingRetainedReviewReader struct {
	schedule domain.ManagedReviewSchedule
	reads    int
}

func (r *countingRetainedReviewReader) GetRetainedReview(context.Context, string) (domain.ManagedReviewSchedule, error) {
	r.reads++
	return r.schedule, nil
}

type reviewTimerConfirmFault struct {
	repository.IdempotencyRepository
	repository.ManagedReviewTimerIntentRepository
	fail bool
}

func TestManagedReviewTimerRecoveryDrainsBeyondFirstHundredIntents(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	store := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository)
	const want = 105
	for i := 0; i < want; i++ {
		commissionID := "recovery-page-commission"
		intent := &domain.ManagedReviewTimerIntent{
			State: domain.ManagedReviewTimerIntentAwaitingSettlement,
			RunID: uuid.New(), TaskID: uuid.New(), CommissionID: commissionID,
			ReservationKey:      repository.ResearchDispatchReservationPrefix + commissionID,
			WebConsoleSessionID: "web-session", OwnerGeneration: "owner-generation",
			ThreadID: "thread", TurnID: "turn", CallID: fmt.Sprintf("call-%03d", i),
		}
		registered, _, err := store.RegisterManagedReviewTimerIntent(ctx, intent)
		if err != nil {
			t.Fatalf("register intent %d: %v", i, err)
		}
		settlement := domain.ManagedReviewTurnSettlement{OwnerGeneration: "owner-generation", ThreadID: "thread", TurnID: "turn",
			TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "review commission", GoalStatus: "paused", ObservedAt: time.Now().UTC()}
		if _, _, err := store.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement); err != nil {
			t.Fatalf("settle intent %d: %v", i, err)
		}
	}

	reader := &countingRetainedReviewReader{schedule: domain.ManagedReviewSchedule{CommissionID: "recovery-page-commission", Known: true}}
	owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency))
	owner.SetManagedReviewScheduleReader(reader)
	if err := owner.RecoverManagedReviewTimerIntents(ctx); err != nil {
		t.Fatal(err)
	}
	if reader.reads != want {
		t.Fatalf("recovery visited %d of %d intents beyond batch boundaries", reader.reads, want)
	}
}

func (r *reviewTimerConfirmFault) ConfirmManagedReviewTimerPark(ctx context.Context, key string, receipt domain.ManagedReviewTimerParkReceipt) (*domain.ManagedReviewTimerIntent, bool, error) {
	if r.fail {
		r.fail = false
		return nil, false, errors.New("injected lost receipt write")
	}
	return r.ManagedReviewTimerIntentRepository.ConfirmManagedReviewTimerPark(ctx, key, receipt)
}

func TestManagedReviewTimerOutboxRetriesExactParkAfterLostConfirmationWrite(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	taskID, runID := uuid.New(), uuid.New()
	if err := repos.Tasks.Create(ctx, &domain.Task{ID: taskID, Title: "managed review", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	run := &domain.Run{ID: runID, TaskID: taskID, Tag: runID.String(), RunMode: domain.RunModeInPlace,
		ExecutionMode: domain.ExecutionModeInteractive, WebConsoleSessionID: "web-session", SessionID: "thread",
		Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, ApprovalState: domain.ApprovalStateNone,
		ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex, Until: "review the retained commission"}}
	if err := repos.Runs.Create(ctx, run); err != nil {
		t.Fatal(err)
	}
	replay := mocks.NewTranscriptReplayRunner(domain.RunnerTypeCodex)
	caps := replay.Capabilities()
	caps.SpawnCapabilities = []runner.SpawnCapability{{ExecutionMode: string(domain.ExecutionModeInteractive), SandboxModes: []string{string(domain.SandboxModeOff), string(domain.SandboxModeTracking), string(domain.SandboxModeProtected)}, NativeObjective: true}}
	replay.SetCapabilities(caps)
	registry := runner.NewRegistry()
	if err := registry.Register(replay); err != nil {
		t.Fatal(err)
	}
	objective := nativeObjectiveFor(run, caps)
	sessions := &reviewParkGenerationSessions{info: webconsole.SessionInfo{ID: "web-session", LaunchMode: "codex_app_server", ControlMode: "native_capable", NativeOwner: "owner-generation", NativeThreadID: "thread"},
		observation: webconsole.NativeAgentObservation{State: webconsole.NativeAgentIdle, Generation: "replacement-generation"}, goalObjective: objective, goalStatus: "active"}
	store := &reviewTimerConfirmFault{IdempotencyRepository: repos.Idempotency, ManagedReviewTimerIntentRepository: repos.Idempotency.(repository.ManagedReviewTimerIntentRepository), fail: true}
	owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithInteractiveSessions(sessions), WithRunners(registry), WithIdempotency(store))
	deadline := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	owner.SetManagedReviewScheduleReader(retainedReviewReader{schedule: domain.ManagedReviewSchedule{CommissionID: "commission", Known: true, Deadline: deadline, Subjects: []string{"worker"}}})
	intent := &domain.ManagedReviewTimerIntent{State: domain.ManagedReviewTimerIntentAwaitingSettlement, RunID: runID, TaskID: taskID, CommissionID: "commission", ReservationKey: repository.ResearchDispatchReservationPrefix + "commission", WebConsoleSessionID: "web-session", OwnerGeneration: "owner-generation", ThreadID: "thread", TurnID: "turn", CallID: "call"}
	registered, _, err := store.RegisterManagedReviewTimerIntent(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	settlement := domain.ManagedReviewTurnSettlement{OwnerGeneration: "owner-generation", ThreadID: "thread", TurnID: "turn", TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: objective, GoalStatus: "paused", ObservedAt: time.Now().UTC().Add(time.Second)}
	failed, _, err := owner.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err == nil || failed == nil || failed.State != domain.ManagedReviewTimerIntentScheduleRetained {
		t.Fatalf("retained schedule did not survive pre-park owner refusal = %#v err=%v", failed, err)
	}
	beforeRetry, err := owner.GetRun(ctx, runID)
	if err != nil || beforeRetry.Status != domain.RunStatusRunning || beforeRetry.AwaitHandle != nil {
		t.Fatalf("refused park changed the run before owner generation matched: %#v err=%v", beforeRetry, err)
	}
	wantKey := deadline.Format(time.RFC3339Nano)
	wantParkDeadline := deadline.Add(DefaultParkTTL)
	// A fresh owner retries the outbox after restart. It must read the exact
	// schedule despite a changed source projection. First retry commits ParkRun,
	// then the injected lost receipt write simulates a crash boundary.
	sessions.observation.Generation = "owner-generation"
	restarted := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithInteractiveSessions(sessions), WithRunners(registry), WithIdempotency(store))
	restarted.SetManagedReviewScheduleReader(retainedReviewReader{schedule: domain.ManagedReviewSchedule{CommissionID: "commission", Known: true, Deadline: deadline.Add(time.Hour), Subjects: []string{"new-worker"}}})
	if err := restarted.RecoverManagedReviewTimerIntents(ctx); err == nil {
		t.Fatal("injected lost confirmation write was not surfaced")
	}
	parked, err := restarted.GetRun(ctx, runID)
	if err != nil || parked.Status != domain.RunStatusParked || parked.AwaitHandle == nil {
		t.Fatalf("ParkRun did not durably commit before injected lost receipt: %#v err=%v", parked, err)
	}
	if parked.AwaitHandle.Key != wantKey || parked.AwaitHandle.Producer != ProducerReviewTimer || parked.AwaitHandle.Deadline == nil || !parked.AwaitHandle.Deadline.Equal(wantParkDeadline) || sessions.goalExpectedOwner != "owner-generation" || sessions.requestedObjective != objective {
		t.Fatalf("park did not use exact immutable descriptor/native fence: handle=%#v expectedOwner=%q objective=%q", parked.AwaitHandle, sessions.goalExpectedOwner, sessions.requestedObjective)
	}
	if err := restarted.RecoverManagedReviewTimerIntents(ctx); err != nil {
		t.Fatalf("restart did not confirm persisted exact handle: %v", err)
	}
	confirmed, _, err := restarted.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err != nil || confirmed.State != domain.ManagedReviewTimerIntentParkConfirmed || confirmed.ParkReceipt == nil || confirmed.ParkReceipt.Key != wantKey || !confirmed.ParkReceipt.Deadline.Equal(wantParkDeadline) {
		t.Fatalf("restart failed exact park confirmation: %#v err=%v", confirmed, err)
	}
	if sessions.goalWrites != 1 {
		t.Fatalf("restart retried a newer native goal write after park; writes=%d", sessions.goalWrites)
	}
	replayedIntent, _, err := restarted.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err != nil || replayedIntent.State != domain.ManagedReviewTimerIntentParkConfirmed || replayedIntent.ParkReceipt == nil || replayedIntent.ParkReceipt.Key != wantKey || sessions.goalWrites != 1 {
		t.Fatalf("duplicate callback did not return same confirmed park without another effect: %#v writes=%d err=%v", replayedIntent, sessions.goalWrites, err)
	}
}

func TestManagedReviewTimerUnknownAndKnownEmptyRemainNonActionable(t *testing.T) {
	for _, tc := range []struct {
		name     string
		schedule domain.ManagedReviewSchedule
		state    string
	}{
		{name: "unknown", schedule: domain.ManagedReviewSchedule{Known: false, Reason: "ledger unreadable"}, state: ManagedReviewTimerUnknown},
		{name: "known empty", schedule: domain.ManagedReviewSchedule{Known: true}, state: ManagedReviewTimerNoPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repos, events, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			taskID, runID := uuid.New(), uuid.New()
			_ = repos.Tasks.Create(ctx, &domain.Task{ID: taskID, Title: "managed review", ScopePath: "."})
			_ = repos.Runs.Create(ctx, &domain.Run{ID: runID, TaskID: taskID, Status: domain.RunStatusRunning, ExecutionMode: domain.ExecutionModeInteractive})
			owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency))
			tc.schedule.CommissionID = "commission"
			owner.SetManagedReviewScheduleReader(retainedReviewReader{schedule: tc.schedule})
			intent := &domain.ManagedReviewTimerIntent{State: domain.ManagedReviewTimerIntentAwaitingSettlement, RunID: runID, TaskID: taskID, CommissionID: "commission", ReservationKey: repository.ResearchDispatchReservationPrefix + "commission", WebConsoleSessionID: "web", OwnerGeneration: "owner", ThreadID: "thread", TurnID: "turn", CallID: "call"}
			store := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository)
			registered, _, err := store.RegisterManagedReviewTimerIntent(ctx, intent)
			if err != nil {
				t.Fatal(err)
			}
			settlement := domain.ManagedReviewTurnSettlement{OwnerGeneration: "owner", ThreadID: "thread", TurnID: "turn", TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "objective", GoalStatus: "paused", ObservedAt: time.Now().UTC().Add(time.Second)}
			got, _, err := owner.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
			if err != nil || got.TimerState != tc.state || got.ParkReceipt != nil || got.ParkKey != "" || got.Schedule == nil || got.Schedule.Known != tc.schedule.Known {
				t.Fatalf("schedule state changed/armed: %#v err=%v", got, err)
			}
		})
	}
}

func TestManagedReviewTimerDoesNotParkRunAfterNormalInteractiveCompletion(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	taskID, runID := uuid.New(), uuid.New()
	if err := repos.Tasks.Create(ctx, &domain.Task{ID: taskID, Title: "managed review", ScopePath: "."}); err != nil {
		t.Fatal(err)
	}
	ended := time.Now().UTC()
	if err := repos.Runs.Create(ctx, &domain.Run{ID: runID, TaskID: taskID, Status: domain.RunStatusComplete, Phase: domain.RunPhaseCompleted, EndedAt: &ended, ExecutionMode: domain.ExecutionModeInteractive}); err != nil {
		t.Fatal(err)
	}
	owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency))
	deadline := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	owner.SetManagedReviewScheduleReader(retainedReviewReader{schedule: domain.ManagedReviewSchedule{CommissionID: "commission", Known: true, Deadline: deadline, Subjects: []string{"worker"}}})
	store := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository)
	intent := &domain.ManagedReviewTimerIntent{State: domain.ManagedReviewTimerIntentAwaitingSettlement, RunID: runID, TaskID: taskID, CommissionID: "commission", ReservationKey: repository.ResearchDispatchReservationPrefix + "commission", WebConsoleSessionID: "web", OwnerGeneration: "owner", ThreadID: "thread", TurnID: "turn", CallID: "call"}
	registered, _, err := store.RegisterManagedReviewTimerIntent(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	settlement := domain.ManagedReviewTurnSettlement{OwnerGeneration: "owner", ThreadID: "thread", TurnID: "turn", TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "objective", GoalStatus: "paused", ObservedAt: time.Now().UTC().Add(time.Second)}
	retained, _, err := owner.ConsumeManagedReviewTimerIntent(ctx, registered.Key, settlement)
	if err == nil || retained == nil || retained.State != domain.ManagedReviewTimerIntentScheduleRetained || retained.ParkReceipt != nil || retained.ParkKey != deadline.Format(time.RFC3339Nano) {
		t.Fatalf("completed managed run was falsely reported parked: intent=%#v err=%v", retained, err)
	}
	current, err := owner.GetRun(ctx, runID)
	if err != nil || current.Status != domain.RunStatusComplete || current.AwaitHandle != nil {
		t.Fatalf("timer attempted to reopen or mutate completed run: %#v err=%v", current, err)
	}
}

func TestManagedReviewTimerActiveCallRefusesACompletedRun(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	run := createManagedResearchOwnerFixture(t, ctx, repos, "commission-old-run", "web-session", "thread", domain.RunStatusRunning)
	completedAt := time.Now().UTC()
	run.Status, run.Phase, run.EndedAt = domain.RunStatusComplete, domain.RunPhaseCompleted, &completedAt
	if err := repos.Runs.Update(ctx, run); err != nil {
		t.Fatal(err)
	}
	reads := 0
	owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency))
	owner.SetManagedReviewScheduleReader(reviewScheduleReaderFunc(func(context.Context, string) (domain.ManagedReviewSchedule, error) {
		reads++
		return domain.ManagedReviewSchedule{CommissionID: "commission-old-run", Known: true}, nil
	}))
	if outcome, err := owner.ArmManagedReviewTimerCall(ctx, "web-session", "owner", "thread", "turn-old", "call-old", "objective"); err == nil || outcome != nil || reads != 0 {
		t.Fatalf("completed run reached schedule/park action: outcome=%+v scheduleReads=%d err=%v", outcome, reads, err)
	}
	current, err := owner.GetRun(ctx, run.ID)
	if err != nil || current.Status != domain.RunStatusComplete || current.AwaitHandle != nil {
		t.Fatalf("old run was reopened or parked: %#v err=%v", current, err)
	}
}

type reviewScheduleReaderFunc func(context.Context, string) (domain.ManagedReviewSchedule, error)

func (f reviewScheduleReaderFunc) GetRetainedReview(ctx context.Context, commission string) (domain.ManagedReviewSchedule, error) {
	return f(ctx, commission)
}

func TestManagedReviewTimerArmsDuringExactActiveCallAndReplaysTypedOutcome(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial domain.ManagedReviewSchedule
		retry   domain.ManagedReviewSchedule
		want    string
	}{
		{name: "known empty leaves run active", initial: domain.ManagedReviewSchedule{Known: true}, want: "no_pending"},
		{name: "unknown can be replayed by same call into exact park", initial: domain.ManagedReviewSchedule{Known: false, Reason: "Research Desk unavailable"}, retry: domain.ManagedReviewSchedule{Known: true, Deadline: time.Now().UTC().Add(2 * time.Hour).Truncate(time.Second), Subjects: []string{"worker"}}, want: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repos, events, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			run := createManagedResearchOwnerFixture(t, ctx, repos, "commission-direct", "web-session", "thread", domain.RunStatusRunning)
			run.ResolvedConfig.RunnerType = domain.RunnerTypeCodex
			run.ResolvedConfig.Until = "review the retained commission"
			if err := repos.Runs.Update(ctx, run); err != nil {
				t.Fatal(err)
			}
			store := repos.Idempotency.(repository.ManagedReviewTimerIntentRepository)
			owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency))
			owner.SetManagedReviewScheduleReader(retainedReviewReader{schedule: func() domain.ManagedReviewSchedule { s := tc.initial; s.CommissionID = "commission-direct"; return s }()})
			if tc.name == "known empty leaves run active" {
				outcome, err := owner.ArmManagedReviewTimerCall(ctx, "web-session", "owner-generation", "thread", "turn", "call", "commission review")
				if err != nil || outcome == nil || outcome.State != tc.want || outcome.ParkReceipt != nil {
					t.Fatalf("outcome=%+v err=%v", outcome, err)
				}
				current, err := owner.GetRun(ctx, run.ID)
				if err != nil || current.Status != domain.RunStatusRunning || current.AwaitHandle != nil {
					t.Fatalf("no-pending changed the run: %#v err=%v", current, err)
				}
				retained, err := store.ListRecoverableManagedReviewTimerIntents(ctx, 10)
				if err != nil || len(retained) != 0 {
					t.Fatalf("known-empty timer remained recoverable: %#v err=%v", retained, err)
				}
				return
			}
			replay := mocks.NewTranscriptReplayRunner(domain.RunnerTypeCodex)
			caps := replay.Capabilities()
			caps.SpawnCapabilities = []runner.SpawnCapability{{ExecutionMode: string(domain.ExecutionModeInteractive), SandboxModes: []string{string(domain.SandboxModeOff), string(domain.SandboxModeTracking), string(domain.SandboxModeProtected)}, NativeObjective: true}}
			replay.SetCapabilities(caps)
			runnerRegistry := runner.NewRegistry()
			if err := runnerRegistry.Register(replay); err != nil {
				t.Fatal(err)
			}
			objective := nativeObjectiveFor(run, caps)
			sessions := &reviewParkGenerationSessions{info: webconsole.SessionInfo{ID: "web-session", LaunchMode: "codex_app_server", ControlMode: "native_capable", NativeOwner: "owner-generation", NativeThreadID: "thread"}, observation: webconsole.NativeAgentObservation{State: webconsole.NativeAgentIdle, Generation: "owner-generation"}, goalObjective: objective, goalStatus: "active"}
			owner = New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency), WithInteractiveSessions(sessions), WithRunners(runnerRegistry))
			schedule := tc.initial
			schedule.CommissionID = "commission-direct"
			owner.SetManagedReviewScheduleReader(retainedReviewReader{schedule: schedule})
			unknown, err := owner.ArmManagedReviewTimerCall(ctx, "web-session", "owner-generation", "thread", "turn", "call", objective)
			if err != nil || unknown == nil || unknown.State != "unknown" || unknown.ParkReceipt != nil || sessions.goalWrites != 0 {
				t.Fatalf("unknown outcome=%+v goalWrites=%d err=%v", unknown, sessions.goalWrites, err)
			}
			retained, err := store.ListRecoverableManagedReviewTimerIntents(ctx, 10)
			if err != nil || len(retained) != 1 || retained[0].State != domain.ManagedReviewTimerIntentScheduleRetained || retained[0].TimerState != ManagedReviewTimerUnknown {
				t.Fatalf("unknown source was not retained for replay: %#v err=%v", retained, err)
			}
			retry := tc.retry
			retry.CommissionID = "commission-direct"
			restarted := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithIdempotency(repos.Idempotency), WithInteractiveSessions(sessions), WithRunners(runnerRegistry))
			restarted.SetManagedReviewScheduleReader(retainedReviewReader{schedule: retry})
			if err := restarted.RecoverManagedReviewTimerIntents(ctx); err != nil {
				t.Fatalf("restart did not replay the exact active call outbox: %v", err)
			}
			armed, err := restarted.ArmManagedReviewTimerCall(ctx, "web-session", "owner-generation", "thread", "turn", "call", objective)
			if err != nil || armed == nil || armed.State != "park_confirmed" || armed.ParkReceipt == nil {
				t.Fatalf("replayed timer outcome=%+v err=%v", armed, err)
			}
			replayOutcome, err := owner.ArmManagedReviewTimerCall(ctx, "web-session", "owner-generation", "thread", "turn", "call", objective)
			if err != nil || replayOutcome == nil || replayOutcome.State != "park_confirmed" || replayOutcome.ParkReceipt == nil || *replayOutcome.ParkReceipt != *armed.ParkReceipt || sessions.goalWrites != 1 {
				t.Fatalf("duplicate replay changed receipt/effect: first=%+v replay=%+v writes=%d err=%v", armed, replayOutcome, sessions.goalWrites, err)
			}
			if _, err := restarted.ArmManagedReviewTimerCall(ctx, "web-session", "owner-generation", "thread", "turn", "call", "changed objective"); err == nil || sessions.goalWrites != 1 {
				t.Fatalf("replay with changed native objective was accepted: writes=%d err=%v", sessions.goalWrites, err)
			}
		})
	}
}

func (s *reviewParkGenerationSessions) GetSession(context.Context, string) (webconsole.SessionInfo, error) {
	return s.info, nil
}

func (s *reviewParkGenerationSessions) ObserveNativeAgent(context.Context, string, string) (webconsole.NativeAgentObservation, error) {
	return s.observation, s.observationErr
}

func (s *reviewParkGenerationSessions) SetNativeGoalForSession(_ context.Context, _, _, expectedOwner, objective, status string, _ webconsole.NativeGoalOrigin, _ *int64) (string, error) {
	s.goalWrites++
	s.goalExpectedOwner = expectedOwner
	s.requestedObjective = objective
	if objective != s.goalObjective {
		return "", errors.New("automatic native goal mutation requires the unchanged existing objective")
	}
	s.goalStatus = status
	return status, nil
}

func TestManagedReviewParkRequiresExpectedLiveNativeGeneration(t *testing.T) {
	for _, tc := range []struct {
		name              string
		expected          string
		sessionGeneration string
		observed          string
		changedObjective  bool
		wantParked        bool
	}{
		{name: "exact generation", expected: "owner-a", sessionGeneration: "owner-a", observed: "owner-a", wantParked: true},
		{name: "replacement session", expected: "owner-old", sessionGeneration: "owner-new", observed: "owner-new"},
		{name: "replacement observation", expected: "owner-a", sessionGeneration: "owner-a", observed: "owner-b"},
		{name: "missing receipt generation", sessionGeneration: "owner-a", observed: "owner-a"},
		{name: "changed native objective", expected: "owner-a", sessionGeneration: "owner-a", observed: "owner-a", changedObjective: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repos, events, cleanup := testutil.SetupTestRepos(t)
			t.Cleanup(cleanup)
			taskID := uuid.New()
			if err := repos.Tasks.Create(ctx, &domain.Task{ID: taskID, Title: "managed review", ScopePath: "."}); err != nil {
				t.Fatal(err)
			}
			runID := uuid.New()
			run := &domain.Run{ID: runID, TaskID: taskID, Tag: runID.String(), RunMode: domain.RunModeInPlace,
				ExecutionMode: domain.ExecutionModeInteractive, WebConsoleSessionID: "web-session", SessionID: "codex-thread",
				Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, ApprovalState: domain.ApprovalStateNone,
				ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex, Until: "review the exact admitted objective"}}
			if err := repos.Runs.Create(ctx, run); err != nil {
				t.Fatal(err)
			}
			replay := mocks.NewTranscriptReplayRunner(domain.RunnerTypeCodex)
			caps := replay.Capabilities()
			caps.SpawnCapabilities = []runner.SpawnCapability{{ExecutionMode: string(domain.ExecutionModeInteractive),
				SandboxModes: []string{string(domain.SandboxModeOff), string(domain.SandboxModeTracking), string(domain.SandboxModeProtected)}, NativeObjective: true}}
			replay.SetCapabilities(caps)
			runnerRegistry := runner.NewRegistry()
			if err := runnerRegistry.Register(replay); err != nil {
				t.Fatal(err)
			}
			objective := nativeObjectiveFor(run, caps)
			nativeObjective := objective
			if tc.changedObjective {
				nativeObjective = "replacement objective"
			}
			sessions := &reviewParkGenerationSessions{
				info: webconsole.SessionInfo{ID: "web-session", LaunchMode: "codex_app_server", ControlMode: "native_capable",
					NativeOwner: tc.sessionGeneration, NativeThreadID: "codex-thread"},
				observation:   webconsole.NativeAgentObservation{State: webconsole.NativeAgentIdle, Generation: tc.observed},
				goalObjective: nativeObjective, goalStatus: "active",
			}
			owner := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithInteractiveSessions(sessions), WithRunners(runnerRegistry))
			key := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
			parked, err := owner.ParkRun(ctx, ParkRunInput{RunID: runID, Producer: ProducerReviewTimer, Key: key,
				ExpectedNativeOwnerGeneration: tc.expected, ExpectedNativeGoalObjective: objective})
			if tc.wantParked {
				if err != nil || parked == nil || parked.Status != domain.RunStatusParked || sessions.goalWrites != 1 || sessions.goalExpectedOwner != tc.expected || sessions.requestedObjective != objective || sessions.goalStatus != "paused" {
					t.Fatalf("exact generation park = run=%#v goalWrites=%d expected=%q objective=%q err=%v", parked, sessions.goalWrites, sessions.goalExpectedOwner, sessions.requestedObjective, err)
				}
				return
			}
			if err == nil || parked != nil {
				t.Fatalf("stale generation or changed objective accepted: run=%#v err=%v", parked, err)
			}
			stored, getErr := repos.Runs.Get(ctx, runID)
			wantGoalWrites := 0
			if tc.changedObjective {
				wantGoalWrites = 1 // The provider owner received the compare request and rejected it before mutation.
			}
			if getErr != nil || stored == nil || stored.Status != domain.RunStatusRunning || stored.AwaitHandle != nil || sessions.goalWrites != wantGoalWrites || sessions.goalStatus != "active" {
				t.Fatalf("stale/missing generation or changed objective reached park effects: run=%#v goalWrites=%d goal=%q err=%v getErr=%v", stored, sessions.goalWrites, sessions.goalStatus, err, getErr)
			}
		})
	}
}
