package control

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Plan cost classes. A deterministic route spends no inference; the fallback
// spends at least one bounded inference call.
const (
	PlanCostFree   = "free"
	PlanCostTokens = "tokens"
)

// DevicePlan is the router's answer for one goal before any inference: whether
// device-control can satisfy it with a deterministic route, which route it would
// take first, and what (if anything) must be observed to decide. It exposes the
// same ordering the bounded agent uses, so a caller can choose the cheap path
// deliberately instead of paying for a planner.
type DevicePlan struct {
	DeviceID         string     `json:"device_id"`
	Goal             string     `json:"goal"`
	Transport        string     `json:"transport,omitempty"`
	Deterministic    bool       `json:"deterministic"`
	Route            *PlanRoute `json:"route,omitempty"`
	NeedsObservation []string   `json:"needs_observation,omitempty"`
	Cost             PlanCost   `json:"cost"`
	Fallback         PlanCost   `json:"fallback"`
	Notes            []string   `json:"notes,omitempty"`
}

// PlanRoute is one deterministic plan: the native step kind and its target, and
// which rung produced it.
type PlanRoute struct {
	StepKind string `json:"step_kind"`
	Action   string `json:"action,omitempty"`
	Value    any    `json:"value,omitempty"`
	Source   string `json:"source"`
}

// PlanCost is a bounded cost estimate for a route.
type PlanCost struct {
	InferenceCalls int    `json:"inference_calls"`
	Class          string `json:"class"`
}

// PlanGoal resolves a goal against one device's declared capabilities without
// inference. It reports the first deterministic route the agent would take
// (a typed direct route, then a declared step) and, when none applies, what
// observation would be needed. When probe is set it performs one bounded
// semantic read to attempt the semantic-label route; otherwise it only reasons
// from the declaration.
func (s *Service) PlanGoal(ctx context.Context, id, goal, expectedForeground string, probe bool) (DevicePlan, error) {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return DevicePlan{}, fmt.Errorf("a goal is required")
	}
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return DevicePlan{}, err
	}
	plan := DevicePlan{
		DeviceID: id, Goal: goal,
		Cost:     PlanCost{InferenceCalls: 0, Class: PlanCostFree},
		Fallback: PlanCost{InferenceCalls: 1, Class: PlanCostTokens},
	}
	allowed, transport, declaration, adapter := s.planAllowedSteps(ctx, id, device)
	plan.Transport = transport

	if route, ok := directAgentGoalPlanForAssertion(goal, expectedForeground, allowed); ok {
		plan.Deterministic = true
		plan.Route = &PlanRoute{StepKind: route.StepKind, Action: route.Action, Value: route.Value, Source: "typed-direct"}
		return plan, nil
	}
	if route, ok := declaredStepPlan(goal, allowed, declaration); ok {
		plan.Deterministic = true
		plan.Route = &route
		return plan, nil
	}

	// The semantic-label route needs the accessibility tree. Attempt it only when
	// the caller opts into one bounded read; otherwise report the requirement.
	if allowed["semantic-target"] && declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable {
		if !probe {
			plan.NeedsObservation = append(plan.NeedsObservation, strategy.ModalitySemantics)
			plan.Notes = append(plan.Notes, "A bounded semantic observation may resolve one unique visible label; rerun with probe=1 to attempt it.")
			return plan, nil
		}
		if snapshot, ok := s.planSemanticSnapshot(ctx, adapter); ok {
			if route, found := directAgentSemanticLabelPlan(goal, snapshot, allowed); found {
				plan.Deterministic = true
				plan.Route = &PlanRoute{StepKind: route.StepKind, Action: route.Action, Value: route.Value, Source: "semantic-label"}
				return plan, nil
			}
			plan.Notes = append(plan.Notes, "A fresh semantic observation did not resolve one unique visible label for this goal.")
		} else {
			plan.Notes = append(plan.Notes, "A semantic observation could not be established on the selected transport.")
		}
	}
	plan.Notes = append(plan.Notes, "No deterministic route matched; the goal requires bounded inference over the observed world model.")
	return plan, nil
}

// planAllowedSteps resolves the transport, the declaration and the set of
// executable step kinds one goal is routed against. It mirrors the bounded
// agent's own setup: when the transport's adapter loads, it routes against the
// adapter's live declaration and drops agent-ineligible kinds, so the plan and
// the agent read one set of inputs and cannot disagree — not even when the
// retained transport inventory is stale or missing its declared operations.
func (s *Service) planAllowedSteps(ctx context.Context, id string, device Device) (map[string]bool, string, strategy.Declaration, strategy.Strategy) {
	transports := device.Transports
	if len(transports) == 0 {
		transports = []strategy.DeviceTransport{{StrategyID: device.StrategyID, Name: device.Transport, Health: device.Health, HealthReason: device.HealthReason, Capabilities: capabilityMap(device.Capabilities)}}
	}
	var chosen strategy.DeviceTransport
	for _, transport := range transports {
		chosen = transport
		break
	}
	declaration := transportDeclaration(chosen)
	var adapter strategy.Strategy
	steps := strategy.StepKinds(declaration)
	if candidate, ok := s.strategyForFlow(id, firstNonEmpty(chosen.Name, chosen.StrategyID)); ok {
		adapter = candidate
		// The agent describes the adapter for its route; read the same source so
		// a route the plan calls free is exactly the route the agent would take.
		if described, err := candidate.Describe(ctx); err == nil && described.Status == strategy.StatusAvailable {
			declaration = described
		}
		steps = strategy.ExecutableStepKinds(adapter, declaration)
		steps = slices.DeleteFunc(steps, func(kind string) bool { return strategy.Operation(kind).Agent == strategy.AgentNone })
	}
	allowed := make(map[string]bool, len(steps))
	for _, step := range steps {
		allowed[step] = true
	}
	return allowed, chosen.Name, declaration, adapter
}

// declaredStepPlan resolves the media/key fallback the agent and the plan both
// use when no typed direct route applies. It delegates to the one selector so
// the plan and the agent cannot diverge, and projects it as a plan route.
func declaredStepPlan(goal string, allowed map[string]bool, declaration strategy.Declaration) (PlanRoute, bool) {
	plan, ok := declaredAgentStepPlan(goal, allowed, declaration)
	if !ok {
		return PlanRoute{}, false
	}
	return PlanRoute{StepKind: plan.StepKind, Action: plan.Action, Value: plan.Value, Source: "declared-step"}, true
}

// planSemanticSnapshot performs one bounded semantic read directly on the
// adapter, matching the read-only state observer's no-lease model.
func (s *Service) planSemanticSnapshot(ctx context.Context, adapter strategy.Strategy) (strategy.SemanticSnapshot, bool) {
	if adapter == nil {
		return strategy.SemanticSnapshot{}, false
	}
	observer, ok := adapter.(strategy.SemanticObserver)
	if !ok {
		return strategy.SemanticSnapshot{}, false
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	snapshot, err := observer.ObserveSemantics(readCtx)
	if err != nil {
		return strategy.SemanticSnapshot{}, false
	}
	return snapshot, true
}
