package routes

import (
	"testing"

	"audio-tools/internal/catalog"
	"audio-tools/internal/evidence"
)

type fixedProbe struct {
	serviceable bool
	artifact    bool
}

func (p fixedProbe) Serviceable(Route) (bool, string)     { return p.serviceable, "provider down" }
func (p fixedProbe) ArtifactPresent(Route) (bool, string) { return p.artifact, "artifact absent" }

func TestEveryCatalogRouteHasDeterministicDemandAndCost(t *testing.T) {
	mc := catalog.DefaultModels()
	all := All(mc)
	if len(all) != len(mc.All()) {
		t.Fatalf("routes = %d, models = %d", len(all), len(mc.All()))
	}
	for _, r := range all {
		if catalog.UsesLocalWeights(r.Model.Runtime) {
			if r.Capacity.RAMBytes <= 0 || r.Capacity.CPUMilli <= 0 {
				t.Errorf("local route %s has empty demand: %+v", r.ID(), r.Capacity)
			}
		} else if r.Capacity != (Demand{}) {
			t.Errorf("remote route %s has local demand: %+v", r.ID(), r.Capacity)
		}
		if r.CostMicrosPerMinute < 0 {
			t.Errorf("route %s has negative cost", r.ID())
		}
	}
}

func TestEvaluateEnablesOnlyRoutesWithAllThreeMeasuredPhases(t *testing.T) {
	mc := catalog.DefaultModels()
	probe := fixedProbe{serviceable: true, artifact: true}
	platform := "linux/amd64"
	profiles := []evidence.RouteProfile{
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cpu", Phase: "cold"},
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cpu", Phase: "warm"},
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cpu", Phase: "peak"},
	}
	ev := Evaluate(mc, profiles, platform, "cpu", probe)
	if len(ev.Enabled) != 1 || ev.Enabled[0] != "whisper-small" {
		t.Fatalf("enabled = %v, want [whisper-small]", ev.Enabled)
	}
	if len(ev.Violations) != 0 {
		t.Fatalf("violations = %v", ev.Violations)
	}
	// Removing one phase disables the route fail-closed.
	ev2 := Evaluate(mc, profiles[:2], platform, "cpu", probe)
	if len(ev2.Enabled) != 0 {
		t.Fatalf("incomplete profile still enabled: %v", ev2.Enabled)
	}
	found := false
	for _, d := range ev2.Disabled {
		if d.RouteID == "whisper-small" && d.Reason == "profile_incomplete" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing profile_incomplete reason: %+v", ev2.Disabled)
	}
	// A route that is not platform-supported or not serviceable is disabled.
	ev3 := Evaluate(mc, profiles, platform, "cpu", fixedProbe{})
	if len(ev3.Enabled) != 0 {
		t.Fatalf("unserviceable route enabled: %v", ev3.Enabled)
	}
}

func TestEvaluateCannotCombineProfilesAcrossConditions(t *testing.T) {
	const platform = "linux/amd64"
	profiles := []evidence.RouteProfile{
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cpu", Phase: "cold"},
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cpu", Phase: "warm"},
		{RouteID: "whisper-small", Platform: platform, Source: "fixture", MeasuredAt: "2026-12-20T12:00:00Z", LatencyMs: 1, Condition: "cuda", Phase: "peak"},
	}
	for _, condition := range []string{"", "cpu", "cuda"} {
		ev := Evaluate(catalog.DefaultModels(), profiles, platform, condition, fixedProbe{true, true})
		if len(ev.Enabled) > 0 {
			t.Fatalf("condition %q pooled measurements for %v", condition, ev.Enabled)
		}
	}
}

func TestEvaluateRejectsUnrelatedOrUnmeasuredPhases(t *testing.T) {
	const platform = "linux/amd64"
	for name, change := range map[string]func(*evidence.RouteProfile){
		"mixed source": func(p *evidence.RouteProfile) { p.Source = "run-two" },
		"no latency":   func(p *evidence.RouteProfile) { p.LatencyMs = 0 },
		"invalid time": func(p *evidence.RouteProfile) { p.MeasuredAt = "unavailable" },
		"future time":  func(p *evidence.RouteProfile) { p.MeasuredAt = "9999-12-31T00:00:00Z" },
	} {
		t.Run(name, func(t *testing.T) {
			var profiles []evidence.RouteProfile
			for _, phase := range []string{"cold", "warm", "peak"} {
				profiles = append(profiles, evidence.RouteProfile{RouteID: "whisper-small", Platform: platform, Condition: "cpu", Phase: phase, Source: "run-one", LatencyMs: 1, MeasuredAt: "2026-12-20T12:00:00Z"})
			}
			change(&profiles[1])
			ev := Evaluate(catalog.DefaultModels(), profiles, platform, "cpu", fixedProbe{true, true})
			if len(ev.Enabled) > 0 {
				t.Fatalf("enabled %v with %s", ev.Enabled, name)
			}
			for _, d := range ev.Disabled {
				if d.RouteID == "whisper-small" && d.Reason == "profile_invalid" {
					return
				}
			}
			t.Fatal("missing invalid profile diagnosis")
		})
	}
}

func TestWhisperGPUProfileDemand(t *testing.T) {
	mc := catalog.DefaultModels()
	m, ok := mc.ByID("whisper-medium")
	if !ok {
		t.Fatal("missing model")
	}
	cpu := New(m)
	gpu := Evaluate(mc, nil, "linux/amd64", "gpu", nil).ByID[m.ID]
	if cpu.Capacity.VRAMBytes != 0 || gpu.Capacity.VRAMBytes <= int64(m.SizeMBApprox)*MiB || gpu.Capacity != cpu.ForCondition("gpu").Capacity || gpu.Capacity.RAMBytes != cpu.Capacity.RAMBytes {
		t.Fatalf("CPU %+v GPU %+v", cpu.Capacity, gpu.Capacity)
	}
}
