package fix

import (
	"testing"
	"time"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/tasks/shared"
)

func TestDefaultLoopConfig(t *testing.T) {
	cfg := DefaultLoopConfig(0)
	if cfg.MaxIterations != 5 {
		t.Fatalf("expected default max iterations 5, got %d", cfg.MaxIterations)
	}
	if cfg.IterationTimeout != 15*time.Minute {
		t.Fatalf("unexpected iteration timeout: %v", cfg.IterationTimeout)
	}
	if cfg.DeployTimeout != 10*time.Minute {
		t.Fatalf("unexpected deploy timeout: %v", cfg.DeployTimeout)
	}
}

func TestLoopState_ShouldContinue(t *testing.T) {
	state := NewLoopState(DefaultLoopConfig(2))
	if !state.ShouldContinue() {
		t.Fatal("expected continue with no iterations")
	}

	state.StartIteration()
	state.RecordIteration(domain.FixIterationRecord{Outcome: "continue"})
	if !state.ShouldContinue() {
		t.Fatal("expected continue after first continue outcome")
	}

	state.StartIteration()
	state.RecordIteration(domain.FixIterationRecord{Outcome: "continue"})
	if state.ShouldContinue() {
		t.Fatal("expected stop after max iterations reached")
	}
}

func TestDetermineOutcome(t *testing.T) {
	state := NewLoopState(DefaultLoopConfig(3))
	state.CurrentIteration = 2

	if got := DetermineOutcome(state, &shared.AgentResult{Output: `{"iteration_report":{"outcome":"gave_up"}}`}, true); got != shared.FixStatusSuccess {
		t.Fatalf("health pass should win, got %q", got)
	}

	if got := DetermineOutcome(state, &shared.AgentResult{Output: `{"iteration_report":{"outcome":"gave_up"}}`}, false); got != shared.FixStatusAgentGaveUp {
		t.Fatalf("expected agent gave up, got %q", got)
	}

	state.CurrentIteration = 3
	if got := DetermineOutcome(state, &shared.AgentResult{Output: `{"iteration_report":{"outcome":"continue"}}`}, false); got != shared.FixStatusMaxIterations {
		t.Fatalf("expected max iterations, got %q", got)
	}
}
