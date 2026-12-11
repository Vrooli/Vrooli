package quint_test

import (
	"strings"
	"testing"

	"flow-verifier/internal/flows/kinds/temporal/contract"
	"flow-verifier/internal/flows/kinds/temporal/model"
	"flow-verifier/internal/testkit"
	"flow-verifier/internal/verification/quint"
)

func TestRenderKeepsTransitionTableOutOfVerifiedInvariants(t *testing.T) {
	c := testkit.ValidRawContract()
	c.States = []contract.State{{ID: "idle", Quint: "Idle", Initial: true}}
	c.Events = []contract.Event{{ID: "tick", Quint: "Tick"}}
	c.TransitionDefaults = contract.TransitionDefaults{Invalid: &contract.DefaultTransition{To: model.SelfTarget, WantError: true}}
	c.Transitions = []contract.Transition{{From: contract.StringList{"idle"}, Event: contract.StringList{"tick"}, To: model.SelfTarget, WantError: boolPtr(true)}}
	c.Invariants = []contract.Invariant{{ID: "type_ok", Quint: "TypeOK", Description: "Type OK."}}
	c.Traces = []contract.Trace{{Name: "idle", Initial: "idle", Steps: nil}}
	c.Model.MaxSteps = 1
	c.Model.TraceCount = 1
	c.Model.Verify = contract.Verify{Invariants: []string{"TypeOK"}}
	flow := testkit.MustCompile(t, c)
	rendered := quint.Render(flow)
	for _, declaration := range []string{"type Status = | Idle", "type Event = | Tick"} {
		if !strings.Contains(rendered, declaration) {
			t.Fatalf("singleton must declare a constructor, not a type alias: missing %q", declaration)
		}
	}
	if strings.Contains(rendered, "AllDeclaredTransitionsCovered") {
		t.Fatalf("rendered model still contains fake invariant:\n%s", rendered)
	}
	if !strings.Contains(rendered, "run transitionTable") {
		t.Fatalf("rendered model does not contain transitionTable run:\n%s", rendered)
	}
}

func TestRenderProductTransitionsUseStateAndEventTags(t *testing.T) {
	c := testkit.ValidRawContract()
	c.Product = &contract.Product{
		Variables: []contract.ProductVariable{{
			ID:    "decision",
			Quint: "decision",
			Values: []contract.ProductValue{
				{ID: "pending", Quint: "Pending"},
				{ID: "started", Quint: "Started"},
			},
		}},
		Initial: map[string]string{"decision": "pending"},
		Transitions: []contract.ProductTransition{{
			FromStatus: "idle",
			Event:      "start",
			From:       map[string]string{"decision": "pending"},
			ToStatus:   "busy",
			To:         map[string]string{"decision": "started"},
		}},
		Invariants: []contract.ProductInvariant{{
			ID:          "decision_domain",
			Quint:       "DecisionDomainInvariant",
			Description: "Decision remains in its declared domain.",
			Expression:  "decision.in(Set(Pending, Started))",
		}},
		Traces: []contract.ProductTrace{{
			Name:          "start_decision",
			InitialStatus: "idle",
			Initial:       map[string]string{"decision": "pending"},
			Steps: []contract.ProductTraceStep{{
				Event:      "start",
				WantStatus: "busy",
				State:      map[string]string{"decision": "started"},
			}},
		}},
	}
	rendered := quint.Render(testkit.MustCompile(t, c))
	for _, want := range []string{
		"pure def nextDecision(stateTag: str, eventTag: str, decision: DecisionDomain)",
		"stateTag == \"Idle\" and eventTag == \"Start\"",
		"nextDecision(\"Idle\", \"Start\", Pending)",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("generated product transition is missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "nextDecision(s: Status, e: Event") {
		t.Fatalf("product transition still accepts sum-state values directly:\n%s", rendered)
	}
}

func boolPtr(value bool) *bool {
	return &value
}
