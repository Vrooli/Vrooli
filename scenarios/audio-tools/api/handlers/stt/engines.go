package stt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	"audio-tools/internal/sttengine"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// ListEngines projects the engine-capability manifest into the wire shape the
// admin picker + CLI consume, resolving each engine's runtime availability and
// marking the active selection. The engine catalog is manifest-derived — this
// handler never hardcodes an engine list.
func (h *connectHandler) ListEngines(ctx context.Context, _ *connect.Request[sttv1.ListEnginesRequest]) (*connect.Response[sttv1.ListEnginesResponse], error) {
	resp := &sttv1.ListEnginesResponse{}
	if h.deps.Registry == nil {
		return connect.NewResponse(resp), nil
	}
	streamConfig, err := h.resolveStreamPipelineConfig(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	pin := streamConfig.EngineID
	// Picker inventory is a latency-sensitive read. Resolve from current,
	// read-only provider liveness instead of shelling out to the control plane
	// for lifecycle and accelerator facts; active stream requests retain the
	// richer resolver when they need host-policy evidence.
	availability := make(map[string]bool, len(h.deps.Registry.Engines()))
	resolution, _ := h.deps.Registry.Resolve(func(id string) bool {
		available := h.engineAvailable(ctx, mustEngine(h.deps.Registry, id))
		availability[id] = available
		return available
	})
	active := pin
	if pin == "" {
		active = resolution.Selected
	}
	byID := make(map[string]sttengine.Candidate, len(resolution.Candidates))
	for _, candidate := range resolution.Candidates {
		byID[candidate.Engine.ID] = candidate
	}
	for _, e := range h.deps.Registry.Engines() {
		candidate := byID[e.ID]
		verdict, reason := candidate.Verdict, candidate.Reason
		if pin != "" {
			switch {
			case e.ID == pin:
				reason = "operator_pin: StreamConfig.EngineID; " + reason
				if verdict != "rejected" {
					verdict = "selected"
				}
			case verdict == "selected":
				verdict, reason = "candidate", "serviceable alternative; operator pin selects "+pin
			}
		}
		resp.Engines = append(resp.Engines, &sttv1.EngineInfo{
			Id:              e.ID,
			DisplayName:     e.DisplayName,
			Kind:            e.Kind,
			Available:       availability[e.ID],
			NativeStreaming: e.Provides.NativeStreaming,
			IsActive:        e.ID == active,
			Verdict:         verdict,
			Reason:          reason,
		})
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) resolveEngine(ctx context.Context) (sttengine.Resolution, error) {
	if h.deps.EngineResolver != nil {
		resolution, err := h.deps.EngineResolver.ResolveForAdmission(ctx, h.deps.Registry)
		if err == nil {
			return resolution, nil
		}
		if errors.Is(err, sttengine.ErrNoServiceableEngine) {
			return resolution, err
		}
		// A missing or degraded control plane must not make a healthy speech
		// service unusable. Preserve the existing provider-health signal while
		// the cached host facts recover.
	}
	return h.deps.Registry.Resolve(func(id string) bool { return h.engineAvailable(ctx, mustEngine(h.deps.Registry, id)) })
}

func mustEngine(registry *sttengine.Registry, id string) sttengine.Engine {
	engine, _ := registry.Engine(id)
	return engine
}

// engineAvailable probes whether an engine can serve right now. Availability is
// inherently per-resource (each backing service has its own health surface),
// but the mapping from engine id to liveness probe lives in the chain (which
// owns the Local-tier providers) — so this stays manifest-driven with no
// per-resource branching here. Non-local engines (BYOK/Vrooli) are reported
// available; their per-request credential gating happens at stream time.
func (h *connectHandler) engineAvailable(ctx context.Context, e sttengine.Engine) bool {
	if e.Kind != sttengine.KindLocalResource {
		return true
	}
	return h.deps.Chain != nil && h.deps.Chain.LocalEngineServiceable(ctx, e.ID)
}

// GetEngineSwitchImpact reports the shared-resource impact of switching away
// from from_engine_id: which OTHER scenarios still declare that engine's
// backing resource, whether it is therefore safe to stop, and the exact
// operator command to stop it. audio-tools NEVER stops a shared resource
// itself — this is purely informational so the picker can prompt the operator.
func (h *connectHandler) GetEngineSwitchImpact(_ context.Context, req *connect.Request[sttv1.GetEngineSwitchImpactRequest]) (*connect.Response[sttv1.GetEngineSwitchImpactResponse], error) {
	resp := &sttv1.GetEngineSwitchImpactResponse{}
	if h.deps.Registry == nil {
		return connect.NewResponse(resp), nil
	}
	engine, ok := h.deps.Registry.Engine(req.Msg.GetFromEngineId())
	if !ok || engine.Kind != sttengine.KindLocalResource || engine.Resource == "" || engine.AttachOnly {
		// Non-local engines own no local resource; nothing to stop.
		resp.SafeToStop = true
		resp.ConsumersKnown = true
		return connect.NewResponse(resp), nil
	}
	resp.Resource = engine.Resource
	resp.StopCommand = "vrooli resource stop " + engine.Resource

	fsys, _, located := sttengine.ScenariosFS()
	if !located {
		// Can't enumerate consumers — conservatively NOT safe to stop.
		resp.ConsumersKnown = false
		resp.SafeToStop = false
		return connect.NewResponse(resp), nil
	}
	consumers, err := sttengine.ScanResourceConsumers(fsys, engine.Resource, currentScenarioID())
	if err != nil {
		resp.ConsumersKnown = false
		resp.SafeToStop = false
		return connect.NewResponse(resp), nil
	}
	resp.ConsumersKnown = true
	for _, c := range consumers {
		resp.Consumers = append(resp.Consumers, &sttv1.ScenarioResourceConsumer{
			Scenario:    c.Scenario,
			DisplayName: c.DisplayName,
			Required:    c.Required,
		})
	}
	resp.SafeToStop = len(consumers) == 0
	return connect.NewResponse(resp), nil
}

// currentScenarioID is the scenario directory name to exclude from the
// consumer scan (audio-tools should not count itself). Derived from
// VROOLI_SCENARIO_DIR's basename, defaulting to "audio-tools".
func currentScenarioID() string {
	if raw, configured := os.LookupEnv("VROOLI_SCENARIO_DIR"); configured {
		if dir := strings.TrimSpace(raw); dir != "" {
			if base := filepath.Base(filepath.Clean(dir)); base != "" && base != "." && base != string(filepath.Separator) {
				return base
			}
		}
	}
	return "audio-tools"
}
