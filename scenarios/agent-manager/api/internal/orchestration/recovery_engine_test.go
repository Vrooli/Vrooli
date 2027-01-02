package orchestration

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/orchestration/phases"
)

func TestRecoveryEngineOwnership(t *testing.T) {
	for _, scenario := range []string{"engine", "manual", "single turn", "prior single turn", "foreign session", "disabled", "stale generation", "expired", "stopped", "wrong kernel", "before verdict", "before continuation", "before public stop", "saved disabled"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			rec, repos, events := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
			store, err := config.NewOrchestrationSettingsStore(filepath.Join(t.TempDir(), "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			settings := store.Get()
			settings.GoalLoop.Enabled = scenario != "disabled" && scenario != "saved disabled"
			settings.GoalLoop.MaxTurns = 2
			if err := store.Update(settings); err != nil {
				t.Fatal(err)
			}
			registry := runner.NewRegistry()
			mock := runner.NewMockRunner(domain.RunnerTypeOpenCode)
			mock.SetAvailable(true, "test")
			mock.SetCapabilities(runner.Capabilities{SupportsContinuation: true})
			calls := make(chan runner.ContinueRequest, 3)
			mock.ContinueFunc = func(ctx context.Context, req runner.ContinueRequest) (*runner.ExecuteResult, error) {
				calls <- req
				err := req.EventSink.Emit(domain.NewMessageEvent(req.RunID, "assistant", "GOAL-STATUS: continue - finish checks"))
				return &runner.ExecuteResult{Success: true, SessionID: "original"}, err
			}
			if err := registry.Register(mock); err != nil {
				t.Fatal(err)
			}
			svc := New(repos.Profiles, repos.Tasks, repos.Runs, WithEvents(events), WithRunners(registry), WithIdempotency(repos.Idempotency), WithOrchestrationSettings(store), WithRunStateRoot(rec.runStateRoot), newCurrentModelPolicyFixtureOption(t))
			run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
			end := time.Now().Add(time.Hour)
			if scenario == "expired" {
				end = time.Now().Add(-time.Minute)
			}
			run.ResolvedConfig = &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Until: "finish research", Admission: &domain.RunAdmission{CreateCaller: &domain.CreateRunCaller{Kind: researchDispatchCallerKind}, ResearchDeadline: &end}}
			run.SessionID = "original"
			run.TranscriptPath = writeRecoveryTranscript(t, "message:GOAL-STATUS: continue - inspect results\ndone:checked\n")
			if err := repos.Runs.Update(ctx, run); err != nil {
				t.Fatal(err)
			}
			processCtx := ctx
			if scenario != "manual" && scenario != "single turn" && scenario != "prior single turn" {
				processCtx = phases.WithEngineGoalTurn(ctx)
			}
			phases.MarkEngineGoalProcess(processCtx, run)
			if updated, err := repos.Runs.UpdateRunnerStreamState(ctx, run); err != nil || !updated {
				t.Fatalf("bind: %v, %v", updated, err)
			}
			if scenario == "stale generation" {
				for _, status := range []domain.RunStatus{domain.RunStatusComplete, domain.RunStatusRunning} {
					run.Status = status
					if err := repos.Runs.Update(ctx, run); err != nil {
						t.Fatal(err)
					}
				}
			}
			session := "original"
			if scenario == "foreign session" {
				session = "different"
			}
			kernel, status := run.ResolvedConfig.Until, "active"
			if scenario == "wrong kernel" {
				kernel = "another goal"
			}
			if scenario == "stopped" {
				status = "stopped"
			}
			activation := domain.NewGoalStatusChangedEvent(run.ID, kernel, status, 0, "engine session "+session)
			if scenario == "single turn" || scenario == "prior single turn" {
				generation := run.LifecycleVersion
				if scenario == "prior single turn" {
					generation--
				}
				activation.Data.(*domain.GoalStatusChangedEventData).SingleTurnLifecycle = &generation
			}
			if err := events.Append(ctx, run.ID, activation); err != nil {
				t.Fatal(err)
			}
			// This was already the second invocation when the owner exited.
			if err := events.Append(ctx, run.ID, eventlog.MustBuildEvent(run.ID, eventlog.GoalLoopVerdictPayload{Verdict: "continue", Turn: 0, Reason: "read packet"})); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "before verdict", "before continuation", "before public stop", "saved disabled":
				// Commit a real terminal result with no driver attached, as if
				// the previous owner exited immediately after finalization.
				finished, err := rec.RecoverRun(ctx, run.ID)
				if err != nil || finished.Run.Status != domain.RunStatusComplete {
					t.Fatalf("commit: %v %v", finished, err)
				}
				if scenario != "before verdict" {
					v := eventlog.GoalLoopVerdictPayload{SettledLifecycle: finished.Run.LifecycleVersion, Turn: 1, Verdict: "continue", Reason: "inspect results"}
					if scenario == "before public stop" {
						v.Verdict, v.StopReason, v.Terminal = "pending_verification", "pending_verification", true
					}
					if err := events.Append(ctx, run.ID, eventlog.MustBuildEvent(run.ID, v)); err != nil {
						t.Fatal(err)
					}
				}
			}
			svc.SetReconciler(rec)
			if err := rec.RecoverInFlightRuns(ctx); err != nil {
				t.Fatal(err)
			}
			want := ""
			switch scenario {
			case "engine", "before verdict", "before continuation":
				want = "budget"
			case "expired":
				want = "allowance_expired"
			case "before public stop":
				want = "pending_verification"
			case "disabled", "saved disabled", "single turn":
				want = "goal_loop_disabled"
			}
			limit := time.Now().Add(5 * time.Second)
			for {
				statuses, err := events.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}})
				if err != nil {
					t.Fatal(err)
				}
				got, err := repos.Runs.Get(ctx, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				if want == "" {
					if len(statuses) != 1 || len(calls) != 0 || got.Status != domain.RunStatusComplete {
						t.Fatalf("unowned turn resumed: %d statuses %d calls %s", len(statuses), len(calls), got.Status)
					}
					return
				}
				if len(statuses) > 1 {
					stop := statuses[len(statuses)-1].Data.(*domain.GoalStatusChangedEventData)
					if stop.Status != "stopped" || stop.LastReason != want || (want == "budget" && stop.Iteration != 2) {
						all, _ := events.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1})
						for _, e := range all {
							t.Logf("%s %+v", e.EventType, e.Data)
						}
						t.Fatalf("wrong stop %+v, calls=%d", stop, len(calls))
					}
					break
				}
				if time.Now().After(limit) {
					t.Fatalf("no engine stop: status=%s version=%d binding=%v calls=%d error=%s", got.Status, got.LifecycleVersion, got.EngineGoalLifecycle, len(calls), got.ErrorMsg)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if result, err := rec.RecoverRun(ctx, run.ID); err != nil || !result.Idempotent {
				t.Fatalf("repeat recovery: %v, %v", result, err)
			}
			if err := rec.RecoverInFlightRuns(ctx); err != nil {
				t.Fatal(err)
			}
			rows, err := events.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}})
			if err != nil || len(rows) != 2 {
				t.Fatalf("replayed public stop: %d %v", len(rows), err)
			}
			verdicts, err := events.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1, EventTypes: []domain.RunEventType{domain.EventTypeGoalLoopVerdict}})
			if err != nil {
				t.Fatal(err)
			}
			if want == "pending_verification" && len(verdicts) != 2 {
				t.Fatalf("repeated terminal decision: %d", len(verdicts))
			}
			if want == "budget" {
				if len(verdicts) != 3 {
					t.Fatalf("repeated continuation verdict: %d", len(verdicts))
				}
				if len(calls) != 1 || !(<-calls).EngineGoalLoop {
					t.Fatal("expected one engine continuation")
				}
			} else if len(calls) != 0 {
				t.Fatal("disabled engine restarted")
			}
		})
	}
}

func TestManagedDecisionReplayPreservesVerdictAndMetric(t *testing.T) {
	ctx := t.Context()
	_, repos, events := newRecoveryTestReconciler(t, domain.RunnerTypeOpenCode)
	run := createRecoveryTestRun(t, repos, domain.RunnerTypeOpenCode)
	deps := phases.Deps{Events: events}
	v := eventlog.GoalLoopVerdictPayload{Verdict: "continue", SettledLifecycle: 3, Turn: 1, RepeatedStep: true}
	for _, decision := range []eventlog.GoalLoopVerdictPayload{v, v, {SettledLifecycle: 3, Turn: 2, Verdict: "unknown", Terminal: true, StopReason: "continuation_failed"}} {
		if err := phases.EmitGoalLoopVerdict(ctx, deps, run.ID, decision); err != nil {
			t.Fatal(err)
		}
	}
	v.Reason = "conflicting report"
	if err := phases.EmitGoalLoopVerdict(ctx, deps, run.ID, v); err == nil {
		t.Fatal("conflicting replay changed the decision")
	}
	rows, err := events.Get(ctx, run.ID, event.GetOptions{AfterSequence: -1})
	if err != nil || len(rows) != 4 {
		t.Fatalf("expected exactly two decisions and two signals, got %d, %v", len(rows), err)
	}
	for i, want := range []float64{1, 0} {
		metric, ok := rows[2*i+1].Data.(*domain.MetricEventData)
		if rows[2*i].EventType != domain.EventTypeGoalLoopVerdict || !ok || metric.Name != "goal.loop.repeated_step" || metric.Value != want {
			t.Fatalf("incorrect signal at decision %d", i)
		}
	}
}
