package health_status

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"

	"audio-tools/internal/capabilities"
	"audio-tools/internal/protoint"

	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
	diagv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/diagnostics"
	hsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/shared"
)

// minStreamTick clamps StreamProviderHealth's tick interval so a
// pathologically low cache TTL cannot pin a CPU.
const minStreamTick = 5 * time.Second

type connectHandler struct {
	deps Deps
}

// NewConnectHandler builds the Connect handler. Deps.Registry,
// Deps.Logger, and Deps.Clock are all required; no fallbacks.
func NewConnectHandler(d Deps) *connectHandler {
	return &connectHandler{deps: d}
}

func (h *connectHandler) GetProviderHealth(ctx context.Context, _ *connect.Request[hsv1.GetProviderHealthRequest]) (*connect.Response[hsv1.GetProviderHealthResponse], error) {
	snapshot, err := h.snapshot(ctx, false)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&hsv1.GetProviderHealthResponse{
		Capabilities:    snapshot.capabilities,
		GeneratedAt:     snapshot.generatedAt,
		CacheTtlSeconds: snapshot.cacheTTLSeconds,
	}), nil
}

func (h *connectHandler) RefreshProviderHealth(ctx context.Context, _ *connect.Request[hsv1.RefreshProviderHealthRequest]) (*connect.Response[hsv1.RefreshProviderHealthResponse], error) {
	snapshot, err := h.snapshot(ctx, true)
	if err != nil {
		return nil, err
	}
	response := connect.NewResponse(&hsv1.RefreshProviderHealthResponse{
		Capabilities:    snapshot.capabilities,
		GeneratedAt:     snapshot.generatedAt,
		CacheTtlSeconds: snapshot.cacheTTLSeconds,
	})
	if snapshot.whisperReadiness != "" {
		response.Header().Set("X-Audio-Whisper-Readiness", snapshot.whisperReadiness)
	}
	return response, nil
}

// healthSnapshot is the shared Get/Refresh body so a cache-TTL or latency
// change cannot land in one RPC and miss the other. force bypasses the
// registry's liveness cache.
type healthSnapshot struct {
	capabilities     []*hsv1.CapabilityHealth
	generatedAt      string
	cacheTTLSeconds  int32
	whisperReadiness string
}

func (h *connectHandler) snapshot(ctx context.Context, force bool) (healthSnapshot, error) {
	if h.deps.Registry == nil {
		return healthSnapshot{}, connect.NewError(connect.CodeUnavailable, errors.New("capabilities registry not configured"))
	}
	var states []capabilities.State
	var whisperReadiness string
	if force {
		states = h.deps.Registry.ResolveForce(ctx)
		for _, state := range states {
			if state.Def.ID == "whisper-stt" && state.Status == capabilities.StatusAvailable {
				whisperReadiness = state.Message
				break
			}
		}
	} else {
		states = h.deps.Registry.ResolveLiveness(ctx)
	}
	return healthSnapshot{
		capabilities:     h.buildCapabilities(ctx, states),
		generatedAt:      h.deps.Clock.Now().UTC().Format(time.RFC3339),
		cacheTTLSeconds:  ttlSeconds(h.deps.Registry.CacheTTL()),
		whisperReadiness: whisperReadiness,
	}, nil
}

func (h *connectHandler) StreamProviderHealth(ctx context.Context, _ *connect.Request[hsv1.StreamProviderHealthRequest], stream *connect.ServerStream[hsv1.ProviderHealthEvent]) error {
	if h.deps.Registry == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("capabilities registry not configured"))
	}
	tick := h.deps.Registry.CacheTTL() / 2
	if tick < minStreamTick {
		tick = minStreamTick
	}
	t := time.NewTicker(tick)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			states := h.deps.Registry.ResolveLiveness(ctx)
			event := &hsv1.ProviderHealthEvent{
				GeneratedAt:  h.deps.Clock.Now().UTC().Format(time.RFC3339),
				Capabilities: h.buildCapabilities(ctx, states),
			}
			if err := stream.Send(event); err != nil {
				return err
			}
		}
	}
}

func (h *connectHandler) buildCapabilities(ctx context.Context, states []capabilities.State) []*hsv1.CapabilityHealth {
	groups := buildCapabilities(states, h.deps.Latency)
	if h.deps.DictationStream == nil {
		return groups
	}
	for _, group := range groups {
		if group.GetCapability() == diagv1.Capability_CAPABILITY_STT {
			readiness := h.deps.DictationStream(ctx, states)
			group.DictationStream = &hsv1.DictationStreamReadiness{
				State:           stateToProto(readiness.Status),
				ProviderId:      readiness.ProviderID,
				Reason:          readiness.Reason,
				OperatorCommand: readiness.OperatorCommand,
			}
			break
		}
	}
	return groups
}

func ttlSeconds(d time.Duration) int32 {
	if d <= 0 {
		return 0
	}
	return protoint.FromInt64(int64(d / time.Second))
}

// buildCapabilities expands the registry State slice into per-capability
// rollups. Each State may map to zero (rollup entry / no feature
// mapping) or more capabilities — one ProviderHealth row per
// (provider, mapped capability) pair.
//
// A remaining Phase-1 field: serving requires routing visibility (which
// provider the chain would actually select), which the registry does not own.
// latency_ms is measured at the checker seam; a cache hit reports the last real
// check's duration rather than a synthetic zero.
func buildCapabilities(states []capabilities.State, latency *capabilities.LatencyRecorder) []*hsv1.CapabilityHealth {
	groups := capabilities.Serviceability(states)
	out := make([]*hsv1.CapabilityHealth, 0, len(groups))
	for _, group := range groups {
		providers := make([]*sharedv1.ProviderHealth, 0, len(group.Providers))
		features := make(map[string]*hsv1.ProviderFeatures, len(group.Providers))
		for _, st := range group.Providers {
			features[st.ID] = &hsv1.ProviderFeatures{
				Features:        st.Features,
				OperatorCommand: st.OperatorCommand,
			}
			row := &sharedv1.ProviderHealth{
				Capability:    group.Capability,
				Tier:          capabilities.TierForProviderID(st.Def.ID),
				ProviderId:    st.Def.ID,
				State:         stateToProto(st.Status),
				LastCheckedAt: st.CheckedAt,
				Serving:       false,
			}
			if latency != nil {
				if duration, ok := latency.Last(st.Def.ID); ok {
					// Keep sub-millisecond precision. Integer milliseconds turned
					// every localhost check (often 100-800 µs) into a literal 0,
					// which the UI and CLI then rendered as "unmeasured".
					row.LatencyMs = duration.Seconds() * 1000
				}
			}
			if st.Status == capabilities.StatusUnavailable {
				row.ErrorCode = "provider_unavailable"
				row.ErrorMessage = st.Message
			}
			providers = append(providers, row)
		}
		out = append(out, &hsv1.CapabilityHealth{
			Capability:       group.Capability,
			Providers:        providers,
			EffectiveState:   effectiveState(group.ServerProviders),
			ProviderFeatures: features,
		})
	}
	return out
}

func effectiveState(states []capabilities.State) sharedv1.ProviderState {
	if capabilityregistry.Serviceable(states) {
		return sharedv1.ProviderState_PROVIDER_STATE_AVAILABLE
	}
	hasUnknown := false
	hasUnavailable := false
	for _, state := range states {
		switch state.Status {
		case capabilities.StatusUnavailable:
			hasUnavailable = true
		case capabilities.StatusUnknown:
			hasUnknown = true
		}
	}
	if hasUnavailable {
		return sharedv1.ProviderState_PROVIDER_STATE_UNAVAILABLE
	}
	if hasUnknown {
		return sharedv1.ProviderState_PROVIDER_STATE_UNKNOWN
	}
	return sharedv1.ProviderState_PROVIDER_STATE_UNKNOWN
}

func stateToProto(s capabilities.Status) sharedv1.ProviderState {
	switch s {
	case capabilities.StatusAvailable:
		return sharedv1.ProviderState_PROVIDER_STATE_AVAILABLE
	case capabilities.StatusUnavailable:
		return sharedv1.ProviderState_PROVIDER_STATE_UNAVAILABLE
	case capabilities.StatusUnknown:
		return sharedv1.ProviderState_PROVIDER_STATE_UNKNOWN
	}
	return sharedv1.ProviderState_PROVIDER_STATE_UNSPECIFIED
}
