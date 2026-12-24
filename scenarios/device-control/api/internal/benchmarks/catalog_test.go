package benchmarks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuiltInCatalogDeclaresPlaygroundAndExternalSuitesHonestly(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	stats := catalog.Stats()
	require.Equal(t, 31, stats.Total)
	require.Equal(t, 23, stats.Available)
	require.Equal(t, 12, stats.Playground)
	require.Equal(t, 8, stats.External)
	require.Equal(t, 11, stats.Device)
	require.Equal(t, 0, stats.Planned)
	require.Equal(t, 8, stats.RequiresSetup)

	reaction, ok := catalog.Benchmark("reaction-time")
	require.True(t, ok)
	require.Equal(t, StatusAvailable, reaction.Status)
	require.Equal(t, DirectionLower, reaction.Metric.Direction)
	require.NotNil(t, reaction.Metric.Target)
	require.Equal(t, 2, reaction.Level)

	tetris, ok := catalog.Benchmark("tetris")
	require.True(t, ok)
	require.Equal(t, StatusAvailable, tetris.Status)
	require.NotNil(t, tetris.Metric.Target)
	for _, item := range catalog.Benchmarks {
		if item.Family == FamilyPlayground {
			require.NoError(t, ValidatePlaygroundBenchmark(item), item.ID)
		}
	}

	external, ok := catalog.Benchmark("androidworld")
	require.True(t, ok)
	require.Equal(t, FamilyExternal, external.Family)
	require.Equal(t, StatusRequiresSetup, external.Status)
	require.Equal(t, ControllerExternalCommand, external.Adapter)
	require.Contains(t, external.Upstream, "android_world")
}

func TestCatalogOverlayReplacesAndAddsEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "overlay.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
version: 1
benchmarks:
  - id: custom-bench
    name: Custom bench
    family: playground
    surface: browser
    level: 3
    status: available
    description: A local custom fixture.
    task: Do the thing.
    fixture: custom
    controller: scripted-browser
    metric: {name: score, unit: points, direction: higher}
    protocol: {trials: 2, timeout_ms: 5000, reset: page-reload}
  - id: reaction-time
    name: Reaction time override
    family: playground
    surface: browser
    level: 2
    status: available
    description: Overridden reaction benchmark.
    task: Click.
    fixture: reaction-time
    controller: scripted-browser
    metric: {name: reaction_ms, unit: ms, direction: lower}
    protocol: {trials: 2, timeout_ms: 5000, reset: page-reload}
`), 0o600))
	catalog, err := LoadCatalog(path)
	require.NoError(t, err)
	item, ok := catalog.Benchmark("reaction-time")
	require.True(t, ok)
	require.Equal(t, "Reaction time override", item.Name)
	custom, ok := catalog.Benchmark("custom-bench")
	require.True(t, ok)
	require.Equal(t, 3, custom.Level)
	require.Equal(t, 32, catalog.Stats().Total)
}

func TestCatalogValidationRejectsAmbiguousOrDishonestEntries(t *testing.T) {
	valid := func() Catalog {
		return Catalog{Version: 1, Benchmarks: []Benchmark{{
			ID: "sample", Name: "Sample", Family: FamilyPlayground, Surface: "browser", Level: 2,
			Status: StatusAvailable, Description: "desc", Fixture: "sample", Controller: ControllerScriptedBrowser,
			Metric:   Metric{Name: "score", Unit: "points", Direction: DirectionHigher},
			Protocol: Protocol{Trials: 1, TimeoutMS: 1000, Reset: "page-reload"},
		}}}
	}
	require.NoError(t, ValidateCatalog(valid()))

	duplicate := valid()
	duplicate.Benchmarks = append(duplicate.Benchmarks, duplicate.Benchmarks[0])
	require.ErrorContains(t, ValidateCatalog(duplicate), "duplicated")

	missingFixture := valid()
	missingFixture.Benchmarks[0].Fixture = ""
	require.ErrorContains(t, ValidateCatalog(missingFixture), "requires a fixture")

	plannedWithoutReason := valid()
	plannedWithoutReason.Benchmarks[0].Status = StatusPlanned
	plannedWithoutReason.Benchmarks[0].RequiresSetup = ""
	require.ErrorContains(t, ValidateCatalog(plannedWithoutReason), "must state what setup is required")

	badDirection := valid()
	badDirection.Benchmarks[0].Metric.Direction = "sideways"
	require.ErrorContains(t, ValidateCatalog(badDirection), "direction")

	external := valid()
	external.Benchmarks[0].Family = FamilyExternal
	external.Benchmarks[0].Fixture = ""
	external.Benchmarks[0].Adapter = ControllerExternalCommand
	require.ErrorContains(t, ValidateCatalog(external), "adapter_command")
	external.Benchmarks[0].AdapterCommand = []string{"/bin/true"}
	require.NoError(t, ValidateCatalog(external))
}

func TestControllersAreDeclared(t *testing.T) {
	scripted, ok := Controller(ControllerScriptedBrowser)
	require.True(t, ok)
	require.Equal(t, StatusAvailable, scripted.Status)
	require.NotEmpty(t, scripted.Options)
	_, ok = Controller("does-not-exist")
	require.False(t, ok)
}

func TestCatalogDeclaresAndValidatesHeldOutTaskSets(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	taskSet, ok := catalog.TaskSet("simulated-context-holdout-v1")
	require.True(t, ok)
	require.Equal(t, "holdout", taskSet.Holdout["split"])
	require.Equal(t, "train", taskSet.Train["split"])
	require.Equal(t, []string{"split"}, taskSet.StripContextKeys)

	dir := t.TempDir()
	overlay := filepath.Join(dir, "task-set-overlay.yaml")
	require.NoError(t, os.WriteFile(overlay, []byte(`
version: 1
task_sets:
  - id: custom-holdout
    description: Overlay-only task set referencing built-in benchmarks.
    benchmarks: [2048, minesweeper]
    holdout: {platform: android}
    train: {platform: linux}
`), 0o600))
	merged, err := LoadCatalog(overlay)
	require.NoError(t, err)
	custom, ok := merged.TaskSet("custom-holdout")
	require.True(t, ok)
	require.Equal(t, []string{"2048", "minesweeper"}, custom.Benchmarks)
	_, ok = merged.TaskSet("simulated-context-holdout-v1")
	require.True(t, ok, "overlay task sets merge with built-ins")

	base := Catalog{Version: 1, Benchmarks: catalog.Benchmarks}
	invalid := func(mutate func(*Catalog)) error {
		copy := base
		copy.TaskSets = []TaskSet{{
			ID: "bad", Description: "bad", Holdout: map[string]string{"split": "holdout"},
		}}
		mutate(&copy)
		return ValidateCatalog(copy)
	}
	require.ErrorContains(t, invalid(func(c *Catalog) { c.TaskSets[0].Description = "" }), "requires a description")
	require.ErrorContains(t, invalid(func(c *Catalog) { c.TaskSets[0].Holdout = map[string]string{} }), "non-empty holdout")
	require.ErrorContains(t, invalid(func(c *Catalog) { c.TaskSets[0].Train = map[string]string{"split": "holdout"} }), "overlap")
	require.ErrorContains(t, invalid(func(c *Catalog) { c.TaskSets[0].Benchmarks = []string{"missing"} }), "unknown benchmark")
	require.ErrorContains(t, invalid(func(c *Catalog) { c.TaskSets[0].StripContextKeys = []string{""} }), "strip_context_keys")
	require.ErrorContains(t, invalid(func(c *Catalog) {
		c.TaskSets = append(c.TaskSets, c.TaskSets[0])
	}), "duplicated")
}

func TestCatalogValidationRequiresHonestLiveDeviceTask(t *testing.T) {
	base := func() Benchmark {
		return Benchmark{
			ID: "device-sample", Name: "Device sample", Family: FamilyDevice, Surface: "android", Level: 4,
			Status: StatusAvailable, Description: "Open Settings", Task: "Open Settings",
			Controller: ControllerAgentSession,
			Live:       &LiveTask{Goal: "open package:com.android.settings", ExpectForegroundPackage: "com.android.settings"},
			Metric:     Metric{Name: "wall_ms", Unit: "ms", Direction: DirectionLower, Source: MetricSourceWallMS},
			Protocol:   Protocol{Trials: 1, TimeoutMS: 30000, Reset: "home"},
		}
	}
	valid := Catalog{Version: 1, Benchmarks: []Benchmark{base()}}
	require.NoError(t, ValidateCatalog(valid))

	cases := map[string]func(*Benchmark){
		"missing live":          func(b *Benchmark) { b.Live = nil },
		"empty goal":            func(b *Benchmark) { b.Live.Goal = " " },
		"no assertion":          func(b *Benchmark) { b.Live.ExpectForegroundPackage = "" },
		"two assertions":        func(b *Benchmark) { b.Live.ExpectScreenState = "on" },
		"bad screen state":      func(b *Benchmark) { b.Live = &LiveTask{Goal: "x", ExpectScreenState: "dim"} },
		"non-telemetry metric":  func(b *Benchmark) { b.Metric.Source = MetricSourceRouteMetric },
		"unknown metric source": func(b *Benchmark) { b.Metric.Source = "magic" },
		"bad reset":             func(b *Benchmark) { b.Protocol.Reset = "page-reload" },
		"live on playground": func(b *Benchmark) {
			b.Family = FamilyPlayground
			b.Fixture = "reaction-time"
			b.Metric = Metric{Name: "score", Unit: "points", Direction: DirectionHigher}
		},
	}
	for name, mutate := range cases {
		item := base()
		mutate(&item)
		err := ValidateCatalog(Catalog{Version: 1, Benchmarks: []Benchmark{item}})
		require.Error(t, err, name)
	}
}
