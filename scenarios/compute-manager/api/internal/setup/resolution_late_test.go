package setup

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/operatordecision"
	_ "modernc.org/sqlite"
)

// The operator may answer a provider-step decision after it expired: the step
// closed on the expiry, and the late answer still records it.
func TestASetupStepThatExpiredRecordsTheOperatorsLateAnswer(t *testing.T) {
	db, err := sql.Open("sqlite", "file:setup-late-answer?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	repo := NewRepository(db)
	if _, err := repo.StartStep(ctx, StepRecord{ProviderID: "hetzner", StepID: "payment", AskID: "ask-1", EventTime: now, State: "pending", UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	effect := ResolutionEffect{Repo: repo, Now: func() time.Time { return now }}
	resolution := operatordecision.DecisionResolution{Correlation: map[string]string{"provider_id": "hetzner", "step_id": "payment"}}

	expired := resolution
	expired.State = operatordecision.StateExpired
	if _, err := effect.Apply(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if step, _ := repo.Step(ctx, "hetzner", "payment"); step.State != "closed" {
		t.Fatalf("an expiry closes the step: %+v", step)
	}

	// A redelivered expiry or an on-time-looking answer does not reopen it.
	onTime := resolution
	onTime.State, onTime.Answer = operatordecision.StateAnswered, "complete"
	if _, err := effect.Apply(ctx, onTime); err != nil {
		t.Fatal(err)
	}
	if step, _ := repo.Step(ctx, "hetzner", "payment"); step.State != "closed" {
		t.Fatalf("only a late answer follows an expiry: %+v", step)
	}

	late := onTime
	late.Late = true
	if _, err := effect.Apply(ctx, late); err != nil {
		t.Fatal(err)
	}
	step, _ := repo.Step(ctx, "hetzner", "payment")
	if step.State != "complete" || step.Answer != "complete" {
		t.Fatalf("the late answer records the step: %+v", step)
	}
}
