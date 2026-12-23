package control

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// GoalRunRequest is one call that carries an intent. It resolves the target by
// exact identity or unique name, then executes the goal's cheapest deterministic
// route. It never spends inference: a goal that needs it is reported, not run.
type GoalRunRequest struct {
	Device             string `json:"device"`
	Actor              string `json:"actor"`
	Goal               string `json:"goal"`
	ExpectedForeground string `json:"expect_foreground,omitempty"`
	// Probe permits one bounded semantic read to attempt the semantic-label
	// route before deciding the goal is non-deterministic.
	Probe bool `json:"probe,omitempty"`
	// DryRun resolves and validates the route but suppresses the actuation, so a
	// caller can confirm the cheap path without moving the device.
	DryRun bool `json:"dry_run,omitempty"`
}

// DeviceRun is the executable answer to a goal: the plan (queryable route
// selection) and, when a deterministic route matched, the run that executed it
// through the same flow owner as every other device operation. Executed records
// that a route was dispatched; the run carries the honest outcome.
type DeviceRun struct {
	Plan     DevicePlan `json:"plan"`
	Run      *RunResult `json:"run,omitempty"`
	Executed bool       `json:"executed"`
	// Reason explains why nothing was executed (usually a required observation).
	Reason string `json:"reason,omitempty"`
}

// RunGoal executes the first deterministic route for a goal, or reports the
// observation it needs. It is the executable twin of PlanGoal: it shares the
// same route selection, and it dispatches the resolved route as one native step
// through the flow owner (lease, readback and honest verification), so no route
// is re-interpreted and no inference is spent to choose it. "Choose the cheapest
// reliable route" becomes an operation instead of advice.
func (s *Service) RunGoal(ctx context.Context, request GoalRunRequest) (DeviceRun, error) {
	device, err := s.resolveExactOrUniqueDevice(ctx, request.Device)
	if err != nil {
		return DeviceRun{}, err
	}
	plan, err := s.PlanGoal(ctx, device.ID, request.Goal, request.ExpectedForeground, request.Probe)
	if err != nil {
		return DeviceRun{}, err
	}
	result := DeviceRun{Plan: plan}
	flow, ok := flowFromPlan(plan)
	if !ok {
		result.Reason = planReason(plan)
		return result, nil
	}
	flow.SuppressActuation = request.DryRun
	actor := firstNonEmpty(strings.TrimSpace(request.Actor), "device-goal")
	run, err := s.Run(ctx, flow, device.ID, actor)
	if err != nil {
		// A route was selected but no attempt could be made (for example the
		// declared transport is not loadable). Report the plan without claiming
		// the goal ran.
		return result, err
	}
	result.Executed = true
	result.Run = &run
	return result, nil
}

// planReason is the honest explanation for a plan that resolved no route.
func planReason(plan DevicePlan) string {
	if len(plan.NeedsObservation) > 0 {
		return "no deterministic route without " + strings.Join(plan.NeedsObservation, ", ") + " observation; bounded inference is required to satisfy this goal"
	}
	return "no deterministic route matched; the goal requires bounded inference over the observed world model"
}

// flowFromPlan encodes a resolved route as the single native step the flow owner
// already executes. The step kind selects the handler inside the flow owner, so
// this needs no per-transport branch: it only moves the route's action or value
// onto the step field that the declared operation reads. The transport is left
// unset so the flow owner resolves the current effect route (including the
// wireless-to-USB fallback and recovery) rather than being pinned to the plan's
// declared transport.
func flowFromPlan(plan DevicePlan) (Flow, bool) {
	if plan.Route == nil {
		return Flow{}, false
	}
	route := *plan.Route
	step := Step{ID: route.StepKind, Kind: route.StepKind, TimeoutMS: 30000}
	switch route.StepKind {
	case "key":
		// A key route carries its key in Value, not Action.
		value, ok := route.Value.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return Flow{}, false
		}
		step.Target = value
	case "media-volume":
		// A relative direction is a Target string; an absolute level is a typed
		// value the media operation reads from Arguments.
		switch value := route.Value.(type) {
		case string:
			step.Target = value
		case float64:
			step.Arguments = map[string]any{"value": value}
		default:
			if strings.TrimSpace(route.Action) == "" {
				return Flow{}, false
			}
			step.Target = route.Action
		}
	default:
		if strings.TrimSpace(route.Action) == "" {
			return Flow{}, false
		}
		step.Target = route.Action
	}
	return Flow{
		ID:            "goal-" + uuid.NewString(),
		Name:          firstNonEmpty(route.Source, "goal") + " goal",
		MaxDurationMS: 60000,
		Steps:         []Step{step},
	}, true
}
