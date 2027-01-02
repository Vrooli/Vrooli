package runreport

import (
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"

	"github.com/google/uuid"
)

func TestPendingGoalAndInstructionsCannotInflateCohort(t *testing.T) {
	id := uuid.New()
	decision, err := eventlog.BuildEvent(id, eventlog.GoalLoopVerdictPayload{
		Verdict: "continue", ContextTokens: 350, WindowTokens: 1000, Guidance: &eventlog.GoalLoopGuidance{CompactPercent: 35, ContextPressure: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	stop, err := eventlog.BuildEvent(id, eventlog.GoalLoopVerdictPayload{
		Verdict: "pending_verification", StopReason: "pending_verification", Terminal: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	progress := deriveGoalProgress(&domain.Run{ID: id}, []*domain.RunEvent{
		{Timestamp: time.Now(), Data: &domain.MessageEventData{Role: "user", Content: "Say goal met only when verified."}},
		decision,
		{Timestamp: time.Now(), Data: &domain.MessageEventData{Role: "assistant", Content: "Goal achieved"}},
		stop,
	})
	if progress.Loop == nil || *progress.Loop != (GoalLoopEvidence{Decisions: 2, Measured: 1, Pressure: 1, ContextTokens: 350, WindowTokens: 1000, CompactPercent: 35, StopReason: "pending_verification"}) {
		t.Fatalf("lost context or decision: %+v", progress.Loop)
	}
	c := BuildGoalCohort([]*RunReport{{Goal: progress}})
	if c.GoalRuns != 1 || c.MetRuns != 0 || c.Restatements != 0 {
		t.Fatalf("false completion: %+v", c)
	}
}

func TestGoalFirstMetUsesBoundedEvidence(t *testing.T) {
	start := time.Unix(100, 0)
	id := uuid.New()
	marker := func(status, objective string) *domain.RunEvent {
		e := domain.NewGoalStatusChangedEvent(id, objective, status, 0, "")
		e.Timestamp = start.Add(time.Minute)
		return e
	}
	msg := func(role, turn string) *domain.RunEvent {
		return &domain.RunEvent{Timestamp: start, Data: &domain.MessageEventData{Role: role, TurnID: turn, Content: "check the goal"}}
	}
	usage := func(n int) *domain.RunEvent {
		return &domain.RunEvent{Timestamp: start.Add(time.Minute), EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{InputTokens: n}}
	}
	run := &domain.Run{ID: id, StartedAt: &start}
	p := deriveGoalProgress(run, []*domain.RunEvent{
		marker("active", "resolve"), msg("assistant", "a"), msg("assistant", "a"), msg("user", ""), msg("assistant", "b"), usage(100),
		marker("complete", "resolve"), usage(900), msg("user", ""), msg("assistant", "c"), marker("active", "resolve"), marker("active", "revise"),
	})
	if p.FirstMetEventIndex != 6 || p.FirstMetTurnIndex != 1 || p.TimeToFirstMet != time.Minute || p.TokenCostBeforeFirstMet != 100 || p.InterventionsBeforeMet != 1 || !p.Regression || !p.Restatement {
		t.Fatalf("first met: %+v", p)
	}
	if c := BuildGoalCohort([]*RunReport{{Goal: p}}); c.MetRuns != 1 || c.AverageTokensToFirstMet != 100 {
		t.Fatalf("cohort: %+v", c)
	}
}
