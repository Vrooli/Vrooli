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
		{RouteID: "whisper-small", Platform: platform, Condition: "cpu", Phase: "cold"},
		{RouteID: "whisper-small", Platform: platform, Condition: "cpu", Phase: "warm"},
		{RouteID: "whisper-small", Platform: platform, Condition: "cpu", Phase: "peak"},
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
