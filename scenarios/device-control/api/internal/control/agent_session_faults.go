package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Provider faults are injected at the session observation provider boundary
// for architecture-resilience benchmarks. They never bypass the session owner,
// device resolution, leases or persistence; a capability fault makes the
// selected provider refuse the read, and an observation-lag fault serves a real
// earlier provider observation from the session cache.
const (
	AgentSessionFaultCapabilityLoss = "capability-loss"
	AgentSessionFaultObservationLag = "observation-lag"
)

// AgentSessionFault describes one bounded fault injected into a live session's
// observation provider path. A nil fault clears any active fault.
type AgentSessionFault struct {
	Kind            string `json:"kind"`
	Modality        string `json:"modality"`
	LagObservations int    `json:"lag_observations,omitempty"`
}

// AgentSessionRuntime is the switchable execution variant owned by a live
// session. It supplies defaults to delegated runs and can be changed mid-task
// without discarding the goal, context, steering, action history or revision.
type AgentSessionRuntime struct {
	Variant               string `json:"variant,omitempty"`
	ObservationPreference string `json:"observation_preference,omitempty"`
	PlanningMode          string `json:"planning_mode,omitempty"`
	InferenceProfile      string `json:"inference_profile,omitempty"`
}

// AgentSessionRuntimeInput selects the runtime variant to switch to. Omitted
// fields retain the session's current values.
type AgentSessionRuntimeInput struct {
	Variant               string `json:"variant"`
	ObservationPreference string `json:"observation_preference,omitempty"`
	PlanningMode          string `json:"planning_mode,omitempty"`
	InferenceProfile      string `json:"inference_profile,omitempty"`
	ExpectedRevision      int64  `json:"expected_revision"`
}

func defaultAgentSessionRuntime() *AgentSessionRuntime {
	return &AgentSessionRuntime{
		Variant:               "primary",
		ObservationPreference: internalflows.ObservationSemanticFirst,
		PlanningMode:          string(AgentPlanningAutomatic),
		InferenceProfile:      internalflows.InferenceProfileLocalOnly,
	}
}

func cloneAgentSessionRuntime(runtime *AgentSessionRuntime) *AgentSessionRuntime {
	if runtime == nil {
		return nil
	}
	copied := *runtime
	return &copied
}

// normalizeAgentSessionFault validates a fault declaration against the
// declared observation catalog; callers cannot target an unknown modality or
// inject an unbounded lag.
func normalizeAgentSessionFault(fault *AgentSessionFault) (*AgentSessionFault, error) {
	if fault == nil {
		return nil, nil
	}
	kind := strings.ToLower(strings.TrimSpace(fault.Kind))
	modality := strings.ToLower(strings.TrimSpace(fault.Modality))
	if modality == "" {
		return nil, fmt.Errorf("agent session fault modality is required")
	}
	if _, ok := strategy.Observation(modality); !ok {
		return nil, fmt.Errorf("unknown observation modality %q for agent session fault", modality)
	}
	switch kind {
	case AgentSessionFaultCapabilityLoss:
		return &AgentSessionFault{Kind: kind, Modality: modality}, nil
	case AgentSessionFaultObservationLag:
		lag := fault.LagObservations
		if lag < 1 || lag > 16 {
			return nil, fmt.Errorf("observation-lag fault requires lag_observations between 1 and 16")
		}
		return &AgentSessionFault{Kind: kind, Modality: modality, LagObservations: lag}, nil
	default:
		return nil, fmt.Errorf("agent session fault kind must be %s or %s", AgentSessionFaultCapabilityLoss, AgentSessionFaultObservationLag)
	}
}

// SetAgentSessionFault installs or clears a provider fault for one live
// session. The fault is session-scoped, auditable as an event and never
// persisted across an API restart.
func (s *Service) SetAgentSessionFault(owner, id string, fault *AgentSessionFault) (AgentSession, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	normalized, err := normalizeAgentSessionFault(fault)
	if err != nil {
		return AgentSession{}, err
	}
	record.mu.Lock()
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	record.fault = normalized
	record.observationLag = map[string][]AgentSessionObservationItem{}
	detail := map[string]any{"cleared": normalized == nil}
	if normalized != nil {
		detail["kind"] = normalized.Kind
		detail["modality"] = normalized.Modality
		if normalized.LagObservations > 0 {
			detail["lag_observations"] = normalized.LagObservations
		}
	}
	record.appendEventLocked("fault_injected", detail)
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return snapshot, nil
}

// SwitchAgentSessionRuntime changes the live runtime variant of a session. The
// switch is persisted, audited and revision-guarded while retaining every other
// session fact.
func (s *Service) SwitchAgentSessionRuntime(owner, id string, input AgentSessionRuntimeInput) (AgentSession, error) {
	if input.ExpectedRevision <= 0 {
		return AgentSession{}, fmt.Errorf("expected_revision is required; read the session and pass its current revision")
	}
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSession{}, err
	}
	variant := strings.TrimSpace(input.Variant)
	if variant == "" {
		return AgentSession{}, fmt.Errorf("runtime variant is required")
	}
	record.mu.Lock()
	if record.session.Revision != input.ExpectedRevision {
		current := record.session.Revision
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: expected revision %d, current revision %d; read the session again before switching runtime", ErrAgentSessionStale, input.ExpectedRevision, current)
	}
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	previous := cloneAgentSessionRuntime(record.session.Runtime)
	if previous == nil {
		previous = defaultAgentSessionRuntime()
	}
	preference := strings.TrimSpace(input.ObservationPreference)
	if preference == "" {
		preference = previous.ObservationPreference
	}
	normalizedPreference, err := internalflows.NormalizeObservationPreference(preference)
	if err != nil {
		record.mu.Unlock()
		return AgentSession{}, err
	}
	mode := strings.TrimSpace(input.PlanningMode)
	if mode == "" {
		mode = previous.PlanningMode
	}
	switch AgentPlanningMode(mode) {
	case AgentPlanningAutomatic, AgentPlanningDirect, AgentPlanningDecision:
	default:
		record.mu.Unlock()
		return AgentSession{}, fmt.Errorf("runtime planning_mode must be automatic, direct or decide_accurate_controller")
	}
	profile := strings.TrimSpace(input.InferenceProfile)
	if profile == "" {
		profile = previous.InferenceProfile
	}
	normalizedProfile, err := internalflows.NormalizeInferenceProfile(profile)
	if err != nil {
		record.mu.Unlock()
		return AgentSession{}, err
	}
	next := &AgentSessionRuntime{
		Variant: variant, ObservationPreference: normalizedPreference,
		PlanningMode: mode, InferenceProfile: normalizedProfile,
	}
	record.session.Runtime = next
	record.appendEventLocked("runtime_switched", map[string]any{
		"from": previous, "to": next,
	})
	record.signalLocked()
	snapshot := cloneAgentSession(record.session)
	record.mu.Unlock()
	if err := s.persistAgentSession(record); err != nil {
		return AgentSession{}, fmt.Errorf("persist agent session: %w", err)
	}
	return snapshot, nil
}

// compactAgentSessionObservationWithFault wraps the real observation projector
// with session-scoped provider faults. Capability loss refuses the selected
// modality before any provider read; observation lag still performs the real
// read, then returns the cached observation from the configured lag window so
// the caller receives an authentic stale provider result with its original
// observation timestamp.
func (s *Service) compactAgentSessionObservationWithFault(ctx context.Context, record *agentSessionRecord, deviceID, actor, modality string, input AgentSessionObserveInput) AgentSessionObservationItem {
	record.mu.Lock()
	fault := record.fault
	if fault == nil || fault.Modality != modality {
		record.mu.Unlock()
		return s.compactAgentSessionObservation(ctx, deviceID, actor, modality, input)
	}
	switch fault.Kind {
	case AgentSessionFaultCapabilityLoss:
		record.mu.Unlock()
		view, _ := strategy.Observation(modality)
		next := view.Verb
		if strings.TrimSpace(next) == "" {
			next = view.Endpoint
		}
		return AgentSessionObservationItem{
			Modality: modality, Status: "unavailable",
			Reason:     "injected capability loss: observation provider is unavailable during the declared fault window",
			NextAction: next,
			Data: map[string]any{
				"fault": AgentSessionFaultCapabilityLoss, "observed_at": time.Now().UTC(),
			},
		}
	case AgentSessionFaultObservationLag:
		lag := fault.LagObservations
		record.mu.Unlock()
		fresh := s.compactAgentSessionObservation(ctx, deviceID, actor, modality, input)
		record.mu.Lock()
		defer record.mu.Unlock()
		if record.fault == nil || record.fault.Kind != AgentSessionFaultObservationLag || record.fault.Modality != modality || record.fault.LagObservations != lag {
			return fresh
		}
		if record.observationLag == nil {
			record.observationLag = map[string][]AgentSessionObservationItem{}
		}
		window := append(record.observationLag[modality], fresh)
		result := fresh
		if len(window) > lag {
			result = window[len(window)-1-lag]
			window = window[len(window)-lag:]
		}
		record.observationLag[modality] = window
		return result
	default:
		record.mu.Unlock()
		return s.compactAgentSessionObservation(ctx, deviceID, actor, modality, input)
	}
}
