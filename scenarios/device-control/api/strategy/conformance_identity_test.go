package strategy

import (
	"context"
	"testing"
)

type misboundDeclarationStrategy struct{}

func (misboundDeclarationStrategy) ID() string { return "selected-strategy" }
func (misboundDeclarationStrategy) Describe(context.Context) (Declaration, error) {
	return Declaration{StrategyID: "other-strategy", Status: StatusAvailable}, nil
}

func TestVerifyRejectsDeclarationBoundToDifferentStrategy(t *testing.T) {
	report := Verify(context.Background(), misboundDeclarationStrategy{})
	if report.Status != StatusDegraded {
		t.Fatalf("Verify status=%q, want degraded: %+v", report.Status, report)
	}
	found := false
	for _, failure := range report.Failed {
		if failure == "identity: declaration strategy_id does not match selected strategy" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Verify failures %v omit the strategy identity mismatch", report.Failed)
	}
	if report.StrategyID != "selected-strategy" {
		t.Fatalf("report strategy_id=%q, want the selected adapter identity", report.StrategyID)
	}
}
