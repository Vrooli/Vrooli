package orchestration

import (
	"testing"
	"time"

	"agent-manager/internal/domain"
	"github.com/google/uuid"
)

func TestProjectManagedReviewTimerUsesExactSettledBindingAndSourceDeadline(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	deadline := now.Add(2 * time.Hour)
	intent := settledReviewIntentFixture()
	projection := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: true, Deadline: deadline, Subjects: []string{"worker-a", "worker-b"}}, now)
	if projection.State != ManagedReviewTimerReady || projection.Park == nil {
		t.Fatalf("projection = %#v", projection)
	}
	if projection.Park.RunID != intent.RunID || projection.Park.Producer != ProducerReviewTimer ||
		projection.Park.Key != deadline.Format(time.RFC3339Nano) || !projection.Park.Deadline.Equal(deadline.Add(DefaultParkTTL)) ||
		projection.Park.ExpectedNativeOwnerGeneration != intent.OwnerGeneration ||
		projection.Park.ExpectedNativeGoalObjective != intent.Settlement.GoalObjective {
		t.Fatalf("park input = %#v", projection.Park)
	}
	if len(projection.Subjects) != 2 || projection.Subjects[0] != "worker-a" || projection.Subjects[1] != "worker-b" {
		t.Fatalf("subjects = %#v", projection.Subjects)
	}
}

func TestProjectManagedReviewTimerKeepsUnknownAndKnownEmptyDistinct(t *testing.T) {
	intent := settledReviewIntentFixture()
	unknown := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: false, Reason: "ledger unreadable"}, time.Now())
	empty := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: true}, time.Now())
	if unknown.State != ManagedReviewTimerUnknown || unknown.Reason != "ledger unreadable" || unknown.Park != nil {
		t.Fatalf("unknown projection = %#v", unknown)
	}
	if empty.State != ManagedReviewTimerNoPending || empty.Park != nil {
		t.Fatalf("empty projection = %#v", empty)
	}
}

func TestProjectManagedReviewTimerRejectsUnsettledAndUnsafeDeadlines(t *testing.T) {
	intent := settledReviewIntentFixture()
	pending := *intent
	pending.State = domain.ManagedReviewTimerIntentAwaitingSettlement
	if got := ProjectManagedReviewTimer(&pending, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: true, Deadline: time.Now().Add(time.Hour), Subjects: []string{"worker-a"}}, time.Now()); got.State != ManagedReviewTimerNotSettled {
		t.Fatalf("pending intent projection = %#v", got)
	}
	intent.Settlement.GoalObjective = "changed objective"
	if got := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: true, Deadline: time.Now().Add(time.Hour), Subjects: []string{"worker-a"}}, time.Now()); got.State != ManagedReviewTimerReady {
		t.Fatalf("objective is part of the park owner compare request: %#v", got)
	}
	now := time.Now()
	if got := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: intent.CommissionID, Known: true, Deadline: now.Add(DefaultParkTurnEndGrace), Subjects: []string{"worker-a"}}, now); got.State != ManagedReviewTimerUnknown || got.Park != nil {
		t.Fatalf("unsafe deadline projection = %#v", got)
	}
	wrongCommission := ProjectManagedReviewTimer(intent, domain.ManagedReviewSchedule{CommissionID: "another-commission", Known: true, Deadline: now.Add(time.Hour), Subjects: []string{"worker-a"}}, now)
	if wrongCommission.State != ManagedReviewTimerNotApplicable || wrongCommission.Park != nil {
		t.Fatalf("foreign commission projection = %#v", wrongCommission)
	}
}

func settledReviewIntentFixture() *domain.ManagedReviewTimerIntent {
	return &domain.ManagedReviewTimerIntent{
		State: domain.ManagedReviewTimerIntentSettled,
		RunID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), TaskID: uuid.MustParse("00000000-0000-4000-8000-000000000002"),
		CommissionID: "commission-1", ReservationKey: "research-dispatch/v1/commission-1", WebConsoleSessionID: "web-session",
		OwnerGeneration: "owner-generation", ThreadID: "thread", TurnID: "turn", CallID: "call",
		Settlement: &domain.ManagedReviewTurnSettlement{OwnerGeneration: "owner-generation", ThreadID: "thread", TurnID: "turn",
			TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "commission objective", GoalStatus: "paused", ObservedAt: time.Now()},
	}
}
