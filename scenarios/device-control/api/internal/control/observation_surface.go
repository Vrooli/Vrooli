package control

import (
	"context"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// TransportObservation is one transport's projected observation surface. It is
// the per-device answer to "what can I observe here, in which shape, and how",
// with the exact requirement when a modality is unavailable.
type TransportObservation struct {
	Transport    string                       `json:"transport"`
	StrategyID   string                       `json:"strategy_id,omitempty"`
	Status       string                       `json:"status"`
	Observations []strategy.ObservationStatus `json:"observations"`
	// Guidance is the adapter's declared documentation for this transport, so a
	// caller reads the exact guide after choosing how to observe.
	Guidance []strategy.GuidanceRef `json:"guidance,omitempty"`
}

// ObservationSurface projects the declared observation catalog against a known
// device's per-transport capability profiles. It is read-only: it reads the
// retained declaration, never probes the target and never takes a lease. A
// device with no per-transport profiles is projected from its aggregate
// capabilities so a single-transport target still answers the question.
func (s *Service) ObservationSurface(ctx context.Context, id string) ([]TransportObservation, error) {
	device, err := s.DescribeDevice(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(device.Transports) == 0 {
		declaration := observationDeclaration(device.StrategyID, device.Status, device.Health, device.HealthReason, capabilityMap(device.Capabilities))
		return []TransportObservation{{
			Transport: device.Transport, StrategyID: device.StrategyID, Status: declaration.Status,
			Observations: strategy.ObservationStatusesFor(declaration),
			Guidance:     s.strategyGuidance(device.StrategyID),
		}}, nil
	}
	out := make([]TransportObservation, 0, len(device.Transports))
	for _, transport := range device.Transports {
		declaration := transportDeclaration(transport)
		out = append(out, TransportObservation{
			Transport: transport.Name, StrategyID: transport.StrategyID, Status: declaration.Status,
			Observations: strategy.ObservationStatusesFor(declaration),
			Guidance:     s.strategyGuidance(transport.StrategyID),
		})
	}
	return out, nil
}

// strategyGuidance returns the declared guidance for one adapter id from the
// registry profile index, falling back to the loaded adapter's profile. It is a
// read of static declaration only, so it never probes the target.
func (s *Service) strategyGuidance(strategyID string) []strategy.GuidanceRef {
	if s.registry == nil || strings.TrimSpace(strategyID) == "" {
		return nil
	}
	if profile, ok := s.registry.Profile(strategyID); ok && len(profile.Guidance) > 0 {
		return append([]strategy.GuidanceRef(nil), profile.Guidance...)
	}
	if adapter, ok := s.registry.Get(strategyID); ok {
		if guidance := strategy.ProfileOf(adapter).Guidance; len(guidance) > 0 {
			return append([]strategy.GuidanceRef(nil), guidance...)
		}
	}
	return nil
}

func capabilityMap(capabilities []strategy.Capability) map[string]strategy.Capability {
	out := make(map[string]strategy.Capability, len(capabilities))
	for _, capability := range capabilities {
		out[capability.Name] = capability
	}
	return out
}

// transportDeclaration builds the declaration a step or observation projection
// reads from one transport profile. It carries the declared operations and
// properties too, because media and property step gaps read them; a projection
// that used only the capability map would report those steps as unavailable.
func transportDeclaration(transport strategy.DeviceTransport) strategy.Declaration {
	declaration := observationDeclaration(transport.StrategyID, "", transport.Health, transport.HealthReason, transport.Capabilities)
	declaration.Operations = append([]string(nil), transport.Operations...)
	declaration.Properties = append([]strategy.PropertyDescriptor(nil), transport.Properties...)
	return declaration
}

// observationDeclaration maps a retained profile or aggregate health value to
// the declaration status the projection reads. An absent health is a live
// observation ("available"); an explicit failure keeps its reason so the
// projection can name it rather than report a bare unavailable.
func observationDeclaration(strategyID, status, health, reason string, capabilities map[string]strategy.Capability) strategy.Declaration {
	declaration := strategy.Declaration{StrategyID: strategyID, Capabilities: capabilities}
	switch strings.TrimSpace(health) {
	case "", strategy.StatusAvailable, "reachable", "healthy":
		if unavailableStatus(status) {
			declaration.Status = strategy.StatusUnavailable
			declaration.Reason = reason
			return declaration
		}
		declaration.Status = strategy.StatusAvailable
	default:
		if unavailableStatus(health) {
			declaration.Status = strategy.StatusUnavailable
			declaration.Reason = observationFirstNonEmpty(reason, "transport is unavailable")
			return declaration
		}
		declaration.Status = strategy.StatusAvailable
	}
	if unavailableStatus(status) {
		declaration.Status = strategy.StatusUnavailable
		declaration.Reason = reason
	}
	return declaration
}

func unavailableStatus(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == strategy.StatusUnavailable || value == strategy.HealthUnreachable || value == "unreachable" || value == "stale"
}

func observationFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
