package orchestration

import (
	"strings"
	"testing"
)

func TestCompletionVerdictReadsTheLastMarkerLine(t *testing.T) {
	cases := []struct {
		name string
		text string
		want GoalVerdict
	}{
		{"achieved", "did the work\nGOAL-STATUS: achieved", GoalAchieved},
		{"blocked with reason", "stuck\nGOAL-STATUS: blocked - need the API key", GoalBlocked},
		{"continue with reason", "partial\nGOAL-STATUS: continue - still indexing", GoalContinue},
		{"done synonym", "GOAL-STATUS: done", GoalAchieved},
		{"lowercase marker", "goal-status: achieved", GoalAchieved},
		{"last wins", "GOAL-STATUS: continue - more\n...\nGOAL-STATUS: achieved", GoalAchieved},
		{"no marker", "finished everything", GoalUnknown},
		{"empty", "", GoalUnknown},
		{"bogus value", "GOAL-STATUS: maybe", GoalUnknown},
		{"marker mid-sentence ignored for value", "note GOAL-STATUS: achieved here\nmore text", GoalUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := CompletionVerdict(tc.text)
			if got != tc.want {
				t.Fatalf("CompletionVerdict(%q) = %q (%q), want %q", tc.text, got, reason, tc.want)
			}
		})
	}
}

func TestCompletionVerdictKeepsTheReason(t *testing.T) {
	_, reason := CompletionVerdict("GOAL-STATUS: blocked - need the operator's key")
	if reason != "need the operator's key" {
		t.Fatalf("reason = %q", reason)
	}
}

func TestGoalLoopPolicyStopsOnVerdictUnknownAndBudget(t *testing.T) {
	p := GoalLoopPolicy{MaxTurns: 3, MaxUnknown: 1}
	if done, _ := p.Decide(GoalContinue, 0, 0); done {
		t.Fatal("continue with budget left must not stop")
	}
	if done, reason := p.Decide(GoalContinue, 3, 0); !done || reason != "budget" {
		t.Fatalf("budget stop = %v %q", done, reason)
	}
	if done, reason := p.Decide(GoalUnknown, 0, 1); !done || reason != "no_verdict" {
		t.Fatalf("no_verdict stop = %v %q", done, reason)
	}
	if done, reason := p.Decide(GoalAchieved, 99, 0); !done || reason != "pending_verification" {
		t.Fatalf("achieved stop = %v %q", done, reason)
	}
	if done, reason := p.Decide(GoalBlocked, 0, 0); !done || reason != "goal_blocked" {
		t.Fatalf("blocked stop = %v %q", done, reason)
	}
}

func TestGoalRestatementCarriesContractAndAmbition(t *testing.T) {
	got := GoalRestatement("all tests pass and the change is committed")
	if !strings.Contains(got, "all tests pass and the change is committed") {
		t.Fatal("restatement lost the completion contract")
	}
	if !strings.Contains(got, "ambitious") || !strings.Contains(got, GoalStatusMarker) {
		t.Fatal("restatement must push ambition and ask for the marker")
	}
	if empty := GoalRestatement("   "); !strings.Contains(empty, GoalStatusMarker) {
		t.Fatal("restatement with no kernel must still ask for the marker")
	}
}

func TestClassifyGoalTurnEscalatesAfterSeveralContinuations(t *testing.T) {
	cases := []struct {
		turn int
		want GoalTurnCondition
	}{
		{0, GoalConditionNormal},
		{1, GoalConditionNormal},
		{2, GoalConditionNormal},
		{3, GoalConditionRepeated},
		{9, GoalConditionRepeated},
	}
	for _, tc := range cases {
		if got := ClassifyGoalTurn(tc.turn); got != tc.want {
			t.Fatalf("ClassifyGoalTurn(%d) = %v, want %v", tc.turn, got, tc.want)
		}
	}
}

func TestGoalContinuationVariantsAllCarryTheContractAndMarker(t *testing.T) {
	const kernel = "all tests pass and the change is committed"
	for _, condition := range []GoalTurnCondition{GoalConditionNormal, GoalConditionRepeated, GoalConditionMissingMarker} {
		got := GoalContinuation(kernel, condition)
		if !strings.Contains(got, kernel) {
			t.Fatalf("condition %v lost the completion contract: %q", condition, got)
		}
		if !strings.Contains(got, GoalStatusMarker) {
			t.Fatalf("condition %v lost the marker instruction: %q", condition, got)
		}
	}
}

func TestGoalContinuationRepeatedPushesBackOnNoChangeTurns(t *testing.T) {
	got := GoalContinuation("kernel", GoalConditionRepeated)
	if !strings.Contains(got, "most important thing") || !strings.Contains(got, "under-delivery") {
		t.Fatalf("repeated continuation must escalate ambition and reject no-change turns: %q", got)
	}
}

func TestGoalContinuationMissingMarkerReasksForTheStatusLine(t *testing.T) {
	got := GoalContinuation("kernel", GoalConditionMissingMarker)
	if !strings.Contains(got, "status line") {
		t.Fatalf("missing-marker continuation must ask for the status line: %q", got)
	}
}
