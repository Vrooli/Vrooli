package jobs

import (
	"math"
	"testing"
)

func TestValidateCountsRequireInt32Representability(t *testing.T) {
	for _, job := range []Job{
		{Attempts: -1},
		{Attempts: math.MaxInt32 + 1},
		{BudgetUnits: -1},
		{BudgetUnits: math.MaxInt32 + 1},
	} {
		if err := validateCounts(job); err == nil {
			t.Fatalf("validateCounts accepted out-of-range values: %#v", job)
		}
	}
	if err := validateCounts(Job{Attempts: math.MaxInt32, BudgetUnits: math.MaxInt32}); err != nil {
		t.Fatalf("validateCounts rejected int32 boundary: %v", err)
	}
}

func TestJobStateMachineRequiresReviewBeforeApply(t *testing.T) {
	job, err := New("j1", "w1", "recipe_extract", "w1:recipe:r1:2")
	if err != nil {
		t.Fatal(err)
	}
	job, err = job.Transition(Running)
	if err != nil {
		t.Fatal(err)
	}
	job, err = job.Transition(WaitingForReview)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = job.Transition(Succeeded); err == nil {
		t.Fatal("review job must not skip explicit apply/retry state")
	}
	if _, err = job.Transition(Canceled); err != nil {
		t.Fatal(err)
	}
}
