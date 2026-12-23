package orchestration_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	agentconfig "agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"

	"github.com/google/uuid"
)

// emitAssistantMessage records one assistant turn with distinct provider turn
// identity, so the run's own final-output resolver selects the latest turn (the
// engine goal loop reads exactly that).
func emitAssistantMessage(sink runner.EventSink, runID uuid.UUID, turnID, content string) error {
	evt := domain.NewMessageEvent(runID, "assistant", content)
	if md, ok := evt.Data.(*domain.MessageEventData); ok {
		md.TurnID = turnID
		md.ConversationID = "goal-loop-conversation"
		md.ProviderOrigin = "mock"
		md.Terminal = true
	}
	return sink.Emit(evt)
}

// TestEngineGoalLoop_RestatesThenRequestsVerification proves the engine goal loop end
// to end on a codec-pipe run: turn one reports `continue`, the engine restates
// the contract and runs a second turn, and the claim awaits independent verification with the
// queryable verdict signal recorded.
func TestEngineGoalLoop_RestatesThenRequestsVerification(t *testing.T) {
	testEngineGoalBoundary(t, false)
}

func TestEngineGoalLoop_DisabledDuringInvocation(t *testing.T) {
	testEngineGoalBoundary(t, true)
}

func testEngineGoalBoundary(t *testing.T, disable bool) {
	ctx := context.Background()
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)

	settingsPath := filepath.Join(t.TempDir(), "orchestration-settings.json")
	settingsStore, err := agentconfig.NewOrchestrationSettingsStore(settingsPath)
	if err != nil {
		t.Fatalf("settings store: %v", err)
	}
	settings := settingsStore.Get()
	settings.GoalLoop.Enabled = true
	settings.GoalLoop.MaxTurns = 5
	settings.GoalLoop.MaxConsecutiveUnknown = 2
	if err := settingsStore.Update(settings); err != nil {
		t.Fatalf("enable goal loop: %v", err)
	}
	if !settingsStore.Get().GoalLoop.Enabled {
		t.Fatalf("settings store did not retain goalLoop.enabled")
	}

	registry := runner.NewRegistry()
	mock := runner.NewMockRunner(domain.RunnerTypeClaudeCode)
	mock.SetAvailable(true, "mock available")
	caps := mock.Capabilities()
	caps.SupportsContinuation = true
	mock.SetCapabilities(caps)

	var mu sync.Mutex
	executes, continues := 0, 0
	mock.ExecuteFunc = func(ctx context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		if !req.EngineGoalLoop || !strings.Contains(req.Prompt, orchestration.GoalStatusMarker) {
			return nil, fmt.Errorf("missing initial engine contract")
		}
		mu.Lock()
		executes++
		mu.Unlock()
		if disable {
			current := settingsStore.Get()
			current.GoalLoop.Enabled = false
			if err := settingsStore.Update(current); err != nil {
				return nil, err
			}
		}
		if err := emitAssistantMessage(req.EventSink, req.RunID, "turn-1", "starting the work\nGOAL-STATUS: continue - more to do"); err != nil {
			return nil, err
		}
		return &runner.ExecuteResult{Success: true, ExitCode: 0, SessionID: "goal-loop-session"}, nil
	}
	mock.ContinueFunc = func(ctx context.Context, req runner.ContinueRequest) (*runner.ExecuteResult, error) {
		if !req.EngineGoalLoop {
			return nil, fmt.Errorf("missing continuation engine scope")
		}
		mu.Lock()
		continues++
		mu.Unlock()
		if err := req.EventSink.Emit(domain.NewToolResultEvent(req.RunID, "test", "check-1", "passed", nil)); err != nil {
			return nil, err
		}
		if err := emitAssistantMessage(req.EventSink, req.RunID, "turn-2", "all done\nGOAL-STATUS: achieved"); err != nil {
			return nil, err
		}
		return &runner.ExecuteResult{Success: true, ExitCode: 0, SessionID: "goal-loop-session"}, nil
	}
	if err := registry.Register(mock); err != nil {
		t.Fatalf("register runner: %v", err)
	}

	svc := orchestration.New(
		repos.Profiles,
		repos.Tasks,
		repos.Runs,
		orchestration.WithEvents(eventStore),
		orchestration.WithRunners(registry),
		orchestration.WithCheckpoints(repos.Checkpoints),
		orchestration.WithIdempotency(repos.Idempotency),
		orchestration.WithOrchestrationSettings(settingsStore),
		newTestRolePolicyOption(t),
		orchestration.WithRunStateRoot(t.TempDir()),
		fixtureOwnerIdentityOption(),
	)

	task := mustCreateTask(t, svc, ctx, &domain.Task{Title: "engine goal loop", ScopePath: "/tmp", ProjectRoot: "/tmp"})
	profile := mustCreateProfile(t, svc, ctx, &domain.AgentProfile{
		Name:          "goal-loop-profile",
		ProfileKey:    "goal-loop-" + uuid.NewString()[:8],
		RoleRef:       "code.default",
		SandboxConfig: &domain.SandboxConfig{Mode: domain.SandboxModeOff},
	})
	inPlace := domain.RunModeInPlace
	run, err := svc.CreateRun(ctx, authenticatedCreateRunFixture(orchestration.CreateRunRequest{
		TaskID:         task.ID,
		AgentProfileID: &profile.ID,
		Prompt:         "do the work",
		RunMode:        &inPlace,
		Until:          "the work is done and reported",
	}))
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	if run.ResolvedConfig == nil || strings.TrimSpace(run.ResolvedConfig.Until) == "" {
		t.Fatalf("run did not retain the completion contract: %+v", run.ResolvedConfig)
	}

	wantStop, wantContinues := `"verdict":"pending_verification"`, 1
	if disable {
		wantStop, wantContinues = `"stopReason":"goal_loop_disabled"`, 0
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		events, err := svc.GetRunEvents(ctx, run.ID, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{domain.EventTypeGoalLoopVerdict}, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var terminal string
		for _, evt := range events {
			if payload, ok := evt.Data.(*domain.TypedEventData); ok && strings.Contains(string(payload.Body), `"terminal":true`) {
				terminal = string(payload.Body)
			}
		}
		if terminal != "" {
			if !strings.Contains(terminal, wantStop) {
				t.Fatalf("expected %s, got %s", wantStop, terminal)
			}
			if !disable && len(events) < 2 {
				t.Fatal("missing first verdict")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no terminal verdict for %s", run.ID)
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	e, c := executes, continues
	mu.Unlock()
	if e != 1 || c != wantContinues {
		t.Fatalf("executes=%d continues=%d, want 1 and %d", e, c, wantContinues)
	}
	final, err := svc.GetRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if final.Status != domain.RunStatusComplete {
		t.Fatalf("final status = %s (err %q), want complete", final.Status, final.ErrorMsg)
	}

}
