//go:build integration

package orchestration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/phases"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/orchestration/testutil/mocks"
	"agent-manager/internal/repository"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
)

// The child process exits with its driver suspended at the selected durable
// boundary. The parent has no access to that driver's in-memory state.
type suspendDecision struct {
	event.Store
	boundary string
	reached  chan struct{}
}

func (s *suspendDecision) Append(ctx context.Context, id uuid.UUID, batch ...*domain.RunEvent) error {
	verdict := len(batch) > 0 && batch[0].EventType == domain.EventTypeGoalLoopVerdict
	if verdict && s.boundary == "before" {
		close(s.reached)
		select {}
	}
	err := s.Store.Append(ctx, id, batch...)
	if verdict && err == nil {
		close(s.reached)
		select {}
	}
	return err
}

func openDecisionDB(t *testing.T, dir string) (*database.Repositories, event.Store) {
	t.Helper()
	raw, err := sqlx.Connect("sqlite", "file:"+filepath.Join(dir, "runs.db")+"?_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { raw.Close() })
	db := database.NewDB(raw, logrus.New())
	if err := db.InitializeSchema(); err != nil {
		t.Fatal(err)
	}
	repos, events, _ := testutil.SetupTestReposWithDB(t, db)
	return repos, events
}

func TestEngineDecisionProcessRestart(t *testing.T) {
	if dir := os.Getenv("AM_TEST_DECISION_CHILD_DIR"); dir != "" {
		boundary := os.Getenv("AM_TEST_DECISION_BOUNDARY")
		repos, events := openDecisionDB(t, dir)
		gate := &suspendDecision{Store: events, boundary: boundary, reached: make(chan struct{})}
		registry := runner.NewRegistry()
		if err := registry.Register(mocks.NewTranscriptReplayRunner(domain.RunnerTypeOpenCode)); err != nil {
			t.Fatal(err)
		}
		rec := NewReconciler(repos.Runs, registry, WithReconcilerEvents(gate), WithReconcilerRunStateRoot(dir))
		store, err := config.NewOrchestrationSettingsStore(filepath.Join(dir, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		settings := store.Get()
		settings.GoalLoop.Enabled = true
		settings.GoalLoop.MaxTurns = 1
		if err := store.Update(settings); err != nil {
			t.Fatal(err)
		}
		svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(gate), WithOrchestrationSettings(store), WithRunStateRoot(dir))
		svc.SetReconciler(rec)
		run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
		end := time.Now().Add(time.Hour)
		run.SessionID = "recovered-session"
		run.ResolvedConfig = &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Until: "verify targets", Admission: &domain.RunAdmission{CreateCaller: &domain.CreateRunCaller{Kind: researchDispatchCallerKind}, ResearchDeadline: &end}}
		report := "GOAL-STATUS: continue - inspect targets"
		if boundary == "terminal" {
			report = "GOAL-STATUS: blocked - missing input"
		}
		run.TranscriptPath = filepath.Join(dir, "transcript.ndjson")
		if err := os.WriteFile(run.TranscriptPath, []byte("message:"+report+"\ndone:checked\n"), 0600); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		if err := repos.Runs.Update(ctx, run); err != nil {
			t.Fatal(err)
		}
		phases.MarkEngineGoalProcess(phases.WithEngineGoalTurn(ctx), run)
		if ok, err := repos.Runs.UpdateRunnerStreamState(ctx, run); err != nil || !ok {
			t.Fatalf("bind %v %v", ok, err)
		}
		if err := events.Append(ctx, run.ID, domain.NewGoalStatusChangedEvent(run.ID, run.ResolvedConfig.Until, "active", 0, "engine session "+run.SessionID)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- rec.RecoverInFlightRuns(ctx) }()
		select {
		case <-gate.reached:
			return
		case err := <-done:
			t.Fatalf("driver passed boundary: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("driver did not reach boundary")
		}
	}
	for _, boundary := range []string{"before", "after", "terminal"} {
		t.Run(boundary, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEngineDecisionProcessRestart$")
			cmd.Env = append(os.Environ(), "AM_TEST_DECISION_CHILD_DIR="+dir, "AM_TEST_DECISION_BOUNDARY="+boundary)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("child: %v %s", err, out)
			}
			repos, events := openDecisionDB(t, dir)
			store, err := config.NewOrchestrationSettingsStore(filepath.Join(dir, "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			registry := runner.NewRegistry()
			mock := runner.NewMockRunner(domain.RunnerTypeOpenCode)
			mock.SetAvailable(true, "test")
			mock.SetCapabilities(runner.Capabilities{SupportsContinuation: true})
			calls := make(chan runner.ContinueRequest, 3)
			mock.ContinueFunc = func(ctx context.Context, req runner.ContinueRequest) (*runner.ExecuteResult, error) {
				calls <- req
				err := req.EventSink.Emit(domain.NewMessageEvent(req.RunID, "assistant", "GOAL-STATUS: continue - more work"))
				return &runner.ExecuteResult{Success: true, SessionID: "recovered-session"}, err
			}
			if err := registry.Register(mock); err != nil {
				t.Fatal(err)
			}
			rec := NewReconciler(repos.Runs, registry, WithReconcilerEvents(events), WithReconcilerRunStateRoot(dir))
			svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithRunners(registry), WithOrchestrationSettings(store), WithIdempotency(repos.Idempotency), WithRunStateRoot(dir), newCurrentModelPolicyFixtureOption(t))
			svc.SetReconciler(rec)
			filter := repository.RunListFilter{PendingEngineDecision: true}
			pending, err := repos.Runs.List(ctx, filter)
			if err != nil || len(pending) != 1 {
				t.Fatalf("pending=%d: %v", len(pending), err)
			}
			id := pending[0].ID
			count := func(kind domain.RunEventType) []*domain.RunEvent {
				rows, err := events.Get(ctx, id, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{kind}})
				if err != nil {
					t.Fatal(err)
				}
				return rows
			}
			initial := len(count(domain.EventTypeGoalLoopVerdict))
			var projected int
			for _, row := range count(domain.EventTypeMetric) {
				if row.Data.(*domain.MetricEventData).Name == "goal.loop.repeated_step" {
					projected++
				}
			}
			if projected != initial {
				t.Fatalf("saved %d verdicts but %d review signals", initial, projected)
			}
			if (boundary == "before" && initial != 0) || (boundary != "before" && initial != 1) {
				t.Fatalf("unexpected initial verdict count %d", initial)
			}
			if err := rec.RecoverInFlightRuns(ctx); err != nil {
				t.Fatal(err)
			}
			want, c, n := "budget", 1, 2
			if boundary == "terminal" {
				want, c, n = "goal_blocked", 0, 1
			}
			for {
				rows := count(domain.EventTypeGoalStatusChanged)
				if len(rows) > 1 {
					stop := rows[1].Data.(*domain.GoalStatusChangedEventData)
					if len(rows) != 2 || stop.Status != "stopped" || stop.LastReason != want || len(calls) != c || len(count(domain.EventTypeGoalLoopVerdict)) != n {
						t.Fatalf("stop=%+v calls=%d", stop, len(calls))
					}
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("missing stop")
				case <-time.After(20 * time.Millisecond):
				}
			}
			if err := rec.RecoverInFlightRuns(ctx); err != nil {
				t.Fatal(err)
			}
			if len(count(domain.EventTypeGoalStatusChanged)) != 2 || len(calls) != c {
				t.Fatal("duplicate recovery")
			}
		})
	}
}
