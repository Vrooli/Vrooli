package engine

import (
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func TestBuildApplyPlanUsesConsentAndClosureAsOnePlan(t *testing.T) {
	plan := buildApplyPlan(applyPlanInput{
		Closure: installation.Closure{
			Resources: []installation.Member{
				{Name: "required-db", Required: true, NeededBy: []string{"writer"}},
			},
			Scenarios: []installation.Member{{Name: "writer", Direct: true}},
		},
		Requirements: hostcheck.Requirements{
			Tools:      []hostcheck.Item{{Requirement: hostcheck.Requirement{Name: "git", Required: true}, Status: "required"}, {Requirement: hostcheck.Requirement{Name: "optional-tool"}, Status: "optional"}},
			Safeguards: []hostcheck.Item{{Requirement: hostcheck.Requirement{Name: "firewall"}, Status: "opted_in"}, {Requirement: hostcheck.Requirement{Name: "declined-safeguard"}, Status: "optional"}},
		},
	})
	if got := len(plan); got != 4 {
		t.Fatalf("plan item count = %d, want 4: %#v", got, plan)
	}
	for _, want := range []string{"tool:git", "safeguard:firewall", "resource:required-db", "scenario:writer"} {
		if !hasApplyItem(plan, want) {
			t.Errorf("plan missing %s: %#v", want, plan)
		}
	}
	if hasApplyItem(plan, "tool:optional-tool") || hasApplyItem(plan, "safeguard:declined-safeguard") {
		t.Fatal("plan included an unconsented optional item")
	}
	if len(plan[3].Dependencies) != 1 || plan[3].Dependencies[0] != "resource:required-db" {
		t.Fatalf("scenario dependency = %#v", plan[3].Dependencies)
	}
}

// An app that this starts is set up here afterwards. Without a stored mode it
// would run and be nobody's: not started again, and not counted as a user.
func TestTheSetupPlanSaysHowEveryAppRuns(t *testing.T) {
	input := applyPlanInput{
		Locked: map[string]bool{"base": true},
		Closure: installation.Closure{Scenarios: []installation.Member{
			{Name: "base", Required: true}, {Name: "helper", Required: true}, {Name: "back", Required: true},
			{Name: "napper", Direct: true}, {Name: "steady", Direct: true}, {Name: "new", Direct: true},
		}},
		State: installation.Settings{Scenarios: map[string]operatorstate.ScenarioChoice{
			"back": {Mode: operatorstate.ModePutAway}, "napper": {Mode: operatorstate.ModeWhenNeeded}, "steady": {Mode: operatorstate.ModeAlwaysOn},
		}},
		Observed: map[string]string{"scenario:base": applyStateSatisfied, "scenario:helper": applyStateSatisfied, "scenario:steady": applyStateSatisfied, "scenario:napper": applyStatePending},
	}
	got := map[string]string{}
	for _, item := range buildApplyPlan(input) {
		if item.Action != applydomain.SetMode {
			t.Errorf("%s: %s", item.ID, item.Action)
		}
		got[item.Name] = item.Value + " " + item.State
	}
	for name, want := range map[string]string{
		"base": "always_on " + applyStateSatisfied, "steady": "always_on " + applyStateSatisfied, "new": "always_on " + applyStateNotSet,
		// It runs, and nobody ever said how: that is still to be stored.
		"helper": "when_needed " + applyStateNotSet, "back": "when_needed " + applyStateNotSet,
		// Asleep is how it should be.
		"napper": "when_needed " + applyStateSatisfied,
	} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	// Storing exactly that is not a new choice, so the yes still counts.
	before := planDigest("local", input.State, buildApplyPlan(input))
	for _, item := range buildApplyPlan(input) {
		if !input.Locked[item.Name] {
			input.State.Scenarios[item.Name] = operatorstate.ScenarioChoice{Mode: operatorstate.Mode(item.Value)}
		}
	}
	if after := planDigest("local", input.State, buildApplyPlan(input)); after != before {
		t.Error("doing the plan changes what was agreed")
	}
}

func hasApplyItem(items []applyItem, id string) bool {
	for _, item := range items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func TestBuildApplyPlanKeepsNotApplicableRequirementsAsExplicitItems(t *testing.T) {
	plan := buildApplyPlan(applyPlanInput{
		Requirements: hostcheck.Requirements{
			Tools: []hostcheck.Item{{
				Requirement: hostcheck.Requirement{Name: "linux-only", Required: true},
				Status:      "not_applicable",
			}},
		},
	})
	if len(plan) != 1 || plan[0].ID != "tool:linux-only" {
		t.Fatalf("not-applicable requirement was omitted: %#v", plan)
	}
	if plan[0].State != "not_applicable" {
		t.Fatalf("state = %q, want not_applicable", plan[0].State)
	}
}
