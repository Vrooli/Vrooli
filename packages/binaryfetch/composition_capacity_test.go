package binaryfetch

import (
	"math"
	"strings"
	"testing"
)

func boundedComposeStep(role string, download, expanded, entries int64) ComposeStep {
	return ComposeStep{
		Role: role, Kind: "url", Dest: role, URL: "https://example.test/" + role + ".tar.gz",
		SHA256: strings.Repeat("a", 64), Archive: "tar.gz", DownloadBytes: download,
		MaxExpandedBytes: expanded, MaxEntries: entries,
	}
}

func TestPlanCompositionCapacitySumsPerStepBounds(t *testing.T) {
	steps := []ComposeStep{boundedComposeStep("runtime", 100, 1000, 10), boundedComposeStep("source", 200, 2000, 20)}
	plan, err := PlanCompositionCapacity(steps)
	wantPeak := int64(3*(300+3000) + 1<<20)
	if err != nil || plan.DownloadBytes != 300 || plan.ExpandedBytes != 3000 || plan.PeakBytes != wantPeak {
		t.Fatalf("composition plan = %+v, %v; want download=300 expanded=3000 peak=%d", plan, err, wantPeak)
	}
}

func TestPlanCompositionCapacityRejectsUnboundedAndUnsupportedSteps(t *testing.T) {
	bounded := boundedComposeStep("runtime", 10, 20, 2)
	for name, steps := range map[string][]ComposeStep{
		"missing entries":                              {func() ComposeStep { s := bounded; s.MaxEntries = 0; return s }()},
		"mixed bounded and unbounded":                  {bounded, {Role: "source", Kind: "url", Dest: "source", URL: "https://example.test/source.tar.gz", SHA256: strings.Repeat("b", 64), Archive: "tar.gz"}},
		"python wheels have no enforced write ceiling": {bounded, {Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock"}},
		"local source has no bounded copy contract":    {bounded, {Role: "local", Kind: "local", Dest: "local", Source: "local.txt"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := PlanCompositionCapacity(steps); err == nil {
				t.Fatal("accepted composition without an enforceable bound")
			}
		})
	}
}

func TestPlanCompositionCapacityRejectsDeclarativeOnlyWheelBounds(t *testing.T) {
	steps := []ComposeStep{
		boundedComposeStep("runtime", 10, 20, 2),
		{
			Role: "application", Kind: "python-wheels", Dest: "app",
			Lockfile: "requirements.lock", IndexURL: "https://pypi.org/simple",
			DownloadBytes: 112285146, MaxExpandedBytes: 363766344, MaxEntries: 7364,
		},
	}
	plan, err := PlanCompositionCapacity(steps)
	if err == nil || plan != (CompositionCapacity{}) {
		t.Fatalf("declared wheel bounds without an enforcing executor produced a plan: %+v, %v", plan, err)
	}
}

func TestPlanCompositionCapacityConsumesExactWheelCatalogBounds(t *testing.T) {
	step := ComposeStep{Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock", ModuleOnly: true, Wheels: []WheelArtifact{
		{URL: "https://files.pythonhosted.org/packages/a.whl", SHA256: strings.Repeat("a", 64), DownloadBytes: 100, MaxExpandedBytes: 1000, MaxEntries: 10},
		{URL: "https://files.pythonhosted.org/packages/b.whl", SHA256: strings.Repeat("b", 64), DownloadBytes: 200, MaxExpandedBytes: 2000, MaxEntries: 20},
	}}
	plan, err := PlanCompositionCapacity([]ComposeStep{step})
	wantPeak := int64(3*(300+3000) + 1<<20)
	if err != nil || plan.DownloadBytes != 300 || plan.ExpandedBytes != 3000 || plan.Entries != 30 || plan.PeakBytes != wantPeak {
		t.Fatalf("catalog plan = %+v, %v; want download=300 expanded=3000 entries=30 peak=%d", plan, err, wantPeak)
	}
}

func TestPlanCompositionCapacityRejectsCatalogWithoutModuleOnlyExecutor(t *testing.T) {
	step := ComposeStep{Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock", Wheels: []WheelArtifact{{
		URL: "https://files.pythonhosted.org/packages/a.whl", SHA256: strings.Repeat("a", 64),
		DownloadBytes: 100, MaxExpandedBytes: 1000, MaxEntries: 10,
	}}}
	if _, err := PlanCompositionCapacity([]ComposeStep{step}); err == nil || !strings.Contains(err.Error(), "module_only") {
		t.Fatalf("wheel plan without module-only enforcement = %v", err)
	}
}

func TestPlanCompositionCapacityIncludesBoundedLocalCopy(t *testing.T) {
	step := ComposeStep{Role: "adapter", Kind: "local", Source: "server.py", Dest: "source/server.py", MaxExpandedBytes: 4096, MaxEntries: 1}
	plan, err := PlanCompositionCapacity([]ComposeStep{step})
	if err != nil || plan.DownloadBytes != 0 || plan.ExpandedBytes != 4096 || plan.Entries != 1 {
		t.Fatalf("bounded local plan = %+v, %v", plan, err)
	}
}

func TestPlanCompositionCapacityRejectsOverflow(t *testing.T) {
	for name, steps := range map[string][]ComposeStep{
		"sum overflow":  {boundedComposeStep("runtime", math.MaxInt64, 1, 1)},
		"peak overflow": {boundedComposeStep("runtime", math.MaxInt64/4, math.MaxInt64/4, 1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := PlanCompositionCapacity(steps); err == nil || !strings.Contains(err.Error(), "overflow") {
				t.Fatalf("overflow result = %v", err)
			}
		})
	}
}
