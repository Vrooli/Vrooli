package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// AgentSessionPlannerProbe reports one bounded gateway planner inference call
// made under a live session's persisted runtime. It proves the selected
// inference profile reaches AI Gateway and returns a validated plan without
// actuating the device.
type AgentSessionPlannerProbe struct {
	SessionID         string                                `json:"session_id"`
	Runtime           routecapture.Runtime                  `json:"runtime"`
	Goal              string                                `json:"goal,omitempty"`
	StepKinds         []string                              `json:"step_kinds,omitempty"`
	StateObserved     bool                                  `json:"state_observed"`
	SemanticsObserved bool                                  `json:"semantics_observed"`
	SemanticsElements int                                   `json:"semantics_elements,omitempty"`
	SteeringCount     int                                   `json:"steering_count,omitempty"`
	ContextError      string                                `json:"context_error,omitempty"`
	Role              string                                `json:"role,omitempty"`
	Plan              *internalflows.AgentPlan              `json:"plan,omitempty"`
	Evidence          *internalflows.AgentInferenceEvidence `json:"evidence,omitempty"`
	LatencyMS         int64                                 `json:"latency_ms"`
}

// AgentSessionPlannerProbeInput optionally overrides the goal used for a
// non-actuating planning check. An empty goal plans the session's own goal
// against its live observed world.
type AgentSessionPlannerProbeInput struct {
	Goal string `json:"goal,omitempty"`
}

// ProbeAgentSessionPlanner performs one live planner inference call using the
// session's runtime inference profile. AI Gateway still owns provider/model
// selection, privacy, consent and spend policy; the probe only returns gateway
// evidence and never dispatches a device action.
func (s *Service) ProbeAgentSessionPlanner(ctx context.Context, owner, id string) (AgentSessionPlannerProbe, error) {
	return s.ProbeAgentSessionPlannerInput(ctx, owner, id, AgentSessionPlannerProbeInput{})
}

// ProbeAgentSessionPlannerInput is ProbeAgentSessionPlanner with an optional
// caller-supplied planning goal for a bounded, read-only "what next" check.
func (s *Service) ProbeAgentSessionPlannerInput(ctx context.Context, owner, id string, input AgentSessionPlannerProbeInput) (AgentSessionPlannerProbe, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSessionPlannerProbe{}, err
	}
	record.mu.Lock()
	session := cloneAgentSession(record.session)
	record.mu.Unlock()

	s.mu.Lock()
	planner := s.agentPlanner
	s.mu.Unlock()
	if planner == nil {
		return AgentSessionPlannerProbe{}, fmt.Errorf("agent planner is unavailable")
	}

	runtime := routecapture.Runtime{
		PlanningMode:          routecapture.PlanningModeAutomatic,
		ObservationPreference: internalflows.ObservationSemanticFirst,
		NavigationMemory:      routecapture.NavigationMemoryAuto,
		InferenceProfile:      internalflows.InferenceProfileLocalOnly,
	}
	if session.Runtime != nil {
		if session.Runtime.PlanningMode != "" {
			runtime.PlanningMode = session.Runtime.PlanningMode
		}
		if session.Runtime.ObservationPreference != "" {
			runtime.ObservationPreference = session.Runtime.ObservationPreference
		}
		if session.Runtime.InferenceProfile != "" {
			runtime.InferenceProfile = session.Runtime.InferenceProfile
		}
	}
	profile, err := internalflows.NormalizeInferenceProfile(runtime.InferenceProfile)
	if err != nil {
		return AgentSessionPlannerProbe{}, err
	}
	runtime.InferenceProfile = profile

	probeCtx, err := internalflows.WithAgentRuntimeOptions(ctx, internalflows.AgentRuntimeOptions{
		InferenceProfile: profile,
	})
	if err != nil {
		return AgentSessionPlannerProbe{}, err
	}

	// Build a real, read-only view of the session so the planner plans against
	// the session's own goal, observed state/semantics, declared executable
	// steps and pending steering. Observation is bounded and never dispatched
	// as an action.
	probe := AgentSessionPlannerProbe{SessionID: session.ID, Runtime: runtime, Goal: session.Goal}
	// Keep the session's real goal while making the non-actuating check
	// explicit so a model does not confuse a probe with an execution run. A
	// caller-supplied goal is used as-is for deterministic planning checks.
	probeGoal := strings.TrimSpace(input.Goal)
	if probeGoal == "" {
		probeGoal = fmt.Sprintf(
			"The session goal is %q. Return the next safe coordinate-free action from the observed state without acting; if no action is clearly required, choose wait.",
			session.Goal,
		)
	}
	world := internalflows.AgentWorld{
		Goal:         probeGoal,
		Capabilities: map[string]strategy.Capability{},
		StepKinds:    []string{"wait"},
		App:          internalflows.AgentAppContext{ApplicationID: session.DeviceID},
		Policy:       internalflows.DefaultAgentPolicy(),
	}
	contextCtx, cancelContext := context.WithTimeout(ctx, 15*time.Second)
	defer cancelContext()
	if _, _, contextErr := s.ensureAgentSessionDevice(contextCtx, owner, session.DeviceID); contextErr != nil {
		probe.ContextError = contextErr.Error()
	} else if target, targetErr := s.agentTarget(contextCtx, session.DeviceID); targetErr != nil {
		probe.ContextError = targetErr.Error()
	} else {
		// The probe already declares executable step kinds from the device
		// declaration. Keep the planning-check world lean (no full capability
		// catalog) so small local models focus on the goal, live observation
		// and declared steps instead of verbose capability metadata.
		world.App = internalflows.AgentAppContext{
			ApplicationID: session.DeviceID, Revision: target.declaration.StrategyID,
		}
		world.DPadNavigation = isAgentTVTarget(target.record.Name, target.record.Model)
		if state, stateErr := s.ReadDeviceStateOnTransport(contextCtx, session.DeviceID, target.declaration.Transport); stateErr == nil {
			world.State = state
			probe.StateObserved = true
		} else if state, stateErr := s.ReadDeviceState(contextCtx, session.DeviceID); stateErr == nil {
			world.State = state
			probe.StateObserved = true
		}
		if target.declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable {
			if snapshot, semanticErr := s.ObserveSemantics(contextCtx, session.DeviceID, agentSessionActorPrefix+session.ID, "", target.declaration.Transport); semanticErr == nil {
				world.Semantics = &snapshot
				probe.SemanticsObserved = true
				probe.SemanticsElements = len(snapshot.Elements)
			}
		}
		offered := agentOfferedPlannerSteps(target.stepKinds, world, false)
		if len(offered) > 0 {
			world.StepKinds = offered
		}
	}
	for _, note := range session.Steering {
		if note.ConsumedAt == nil && strings.TrimSpace(note.Instruction) != "" {
			world.Steering = append(world.Steering, note.Instruction)
		}
	}
	probe.StepKinds = append([]string(nil), world.StepKinds...)
	probe.SteeringCount = len(world.Steering)

	started := time.Now()
	var plan internalflows.AgentPlan
	var evidence *internalflows.AgentInferenceEvidence
	var planErr error
	if measured, ok := planner.(internalflows.AgentPlannerWithEvidence); ok {
		plan, evidence, planErr = measured.PlanWithEvidence(probeCtx, world)
	} else {
		plan, planErr = planner.Plan(probeCtx, world)
	}
	probe.LatencyMS = time.Since(started).Milliseconds()
	probe.Evidence = evidence
	if evidence != nil {
		probe.Role = evidence.Role
	}
	if planErr != nil {
		return probe, planErr
	}
	probe.Plan = &plan
	return probe, nil
}
