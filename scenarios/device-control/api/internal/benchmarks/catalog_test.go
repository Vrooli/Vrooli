package benchmarks

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/framegraph"
)

func TestBuiltInCatalogDeclaresPlaygroundAndExternalSuitesHonestly(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	stats := catalog.Stats()
	require.Equal(t, 41, stats.Total)
	require.Equal(t, 33, stats.Available)
	require.Equal(t, 12, stats.Playground)
	require.Equal(t, 8, stats.External)
	require.Equal(t, 11, stats.Device)
	require.Equal(t, 10, stats.Architecture)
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
		if item.Family == FamilyArchitecture {
			require.Equal(t, StatusAvailable, item.Status, item.ID)
			require.NotNil(t, item.Architecture, item.ID)
			require.NoError(t, ValidateArchitectureBenchmark(item), item.ID)
		}
	}

	external, ok := catalog.Benchmark("androidworld")
	require.True(t, ok)
	require.Equal(t, FamilyExternal, external.Family)
	require.Equal(t, StatusRequiresSetup, external.Status)
	require.Equal(t, ControllerExternalCommand, external.Adapter)
	require.Contains(t, external.Upstream, "android_world")

	suiteIDs := map[string]bool{}
	for _, suite := range catalog.Suites {
		suiteIDs[suite.ID] = true
		require.NotEmpty(t, suite.Benchmarks)
	}
	for _, id := range []string{"smoke", "reactive-control", "planning-reasoning", "interaction-throughput", "all-playground", "device-smoke", "architecture-resilience", "live-session-throughput", "planner-quality", "rich-browser-planner-quality"} {
		require.True(t, suiteIDs[id], "built-in suite %s is declared", id)
	}
	all, ok := catalog.Suite("all-playground")
	require.True(t, ok)
	require.Len(t, all.Benchmarks, 12)
}

func TestCatalogValidatesAndOverlaysBenchmarkSuites(t *testing.T) {
	valid := Catalog{Version: 1, Benchmarks: []Benchmark{{
		ID: "sample", Name: "Sample", Family: FamilyPlayground, Surface: "browser", Level: 2,
		Status: StatusAvailable, Description: "desc", Fixture: "sample", Controller: ControllerScriptedBrowser,
		Metric:   Metric{Name: "score", Unit: "points", Direction: DirectionHigher},
		Protocol: Protocol{Trials: 1, TimeoutMS: 1000, Reset: "page-reload"},
	}}}
	valid.Suites = []BenchmarkSuite{{ID: "quick", Name: "Quick", Description: "Quick suite.", Benchmarks: []string{"sample"}}}
	require.NoError(t, ValidateCatalog(valid))

	duplicate := valid
	duplicate.Suites = append(append([]BenchmarkSuite(nil), valid.Suites...), valid.Suites[0])
	require.ErrorContains(t, ValidateCatalog(duplicate), "duplicated")

	unknown := valid
	unknown.Suites = []BenchmarkSuite{{ID: "quick", Name: "Quick", Description: "Quick suite.", Benchmarks: []string{"missing"}}}
	require.ErrorContains(t, ValidateCatalog(unknown), "unknown benchmark")

	empty := valid
	empty.Suites = []BenchmarkSuite{{ID: "quick", Name: "Quick", Description: "Quick suite."}}
	require.ErrorContains(t, ValidateCatalog(empty), "at least one benchmark")

	dir := t.TempDir()
	overlay := filepath.Join(dir, "suite-overlay.yaml")
	require.NoError(t, os.WriteFile(overlay, []byte(`
version: 1
suites:
  - id: quick
    name: Overlaid quick
    description: Overlaid suite description.
    benchmarks: [reaction-time, aim-trainer]
`), 0o600))
	merged, err := LoadCatalog(overlay)
	require.NoError(t, err)
	suite, ok := merged.Suite("quick")
	require.True(t, ok)
	require.Equal(t, "Overlaid quick", suite.Name)
	require.Equal(t, []string{"reaction-time", "aim-trainer"}, suite.Benchmarks)
	_, ok = merged.Suite("smoke")
	require.True(t, ok, "overlay suites merge with built-ins")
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
	require.Equal(t, 42, catalog.Stats().Total)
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

func TestControllerOptionsDeclareValidSchemaMetadata(t *testing.T) {
	allowed := map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "enum": true, "json": true}
	for _, controller := range Controllers() {
		require.NotEmpty(t, controller.Options, controller.Kind)
		seen := map[string]bool{}
		for _, option := range controller.Options {
			require.NotEmpty(t, option.Name, controller.Kind)
			require.False(t, seen[option.Name], "%s repeats option %s", controller.Kind, option.Name)
			seen[option.Name] = true
			require.NotEmpty(t, option.Description, "%s.%s", controller.Kind, option.Name)
			require.True(t, allowed[option.Type], "%s.%s declares type %q", controller.Kind, option.Name, option.Type)
			switch option.Type {
			case "enum":
				require.NotEmpty(t, option.Values, "%s.%s", controller.Kind, option.Name)
				if option.Default != "" {
					require.Contains(t, option.Values, option.Default, "%s.%s", controller.Kind, option.Name)
				}
			case "boolean":
				require.Contains(t, []string{"", "true", "false"}, option.Default, "%s.%s", controller.Kind, option.Name)
			case "integer":
				if option.Default != "" {
					_, err := strconv.Atoi(option.Default)
					require.NoError(t, err, "%s.%s", controller.Kind, option.Name)
				}
			case "number":
				if option.Default != "" {
					_, err := strconv.ParseFloat(option.Default, 64)
					require.NoError(t, err, "%s.%s", controller.Kind, option.Name)
				}
			case "json":
				require.True(t, option.Multiline, "%s.%s json option should be multiline", controller.Kind, option.Name)
			}
		}
	}
}

func TestBuiltInCatalogDeclaresRunnableOptimizationSpaces(t *testing.T) {
	catalog, err := LoadCatalog("")
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(catalog.OptimizationSpaces), 6)
	seen := map[string]bool{}
	for _, preset := range catalog.OptimizationSpaces {
		require.False(t, seen[preset.ID], preset.ID)
		seen[preset.ID] = true
		require.NotEmpty(t, preset.Name)
		require.NotEmpty(t, preset.Description)
		require.NotEmpty(t, preset.Benchmarks)
		require.Equal(t, preset.ID, preset.Space.ID, "normalized space should inherit its preset id")
		require.NotEmpty(t, preset.Space.Description)
		candidates, summary, err := GenerateCandidates(preset.Space)
		require.NoError(t, err, preset.ID)
		require.Len(t, candidates, summary.CandidateCount, preset.ID)
		require.Greater(t, summary.CandidateCount, 0, preset.ID)
		if preset.Space.Base.Kind == ControllerGraphBrowser {
			for _, candidate := range candidates {
				_, err := resolveGraphConfig(candidate)
				require.NoError(t, err, "%s candidate %s", preset.ID, candidate.ID)
			}
		}
	}
	for _, id := range []string{
		"reaction-observation-grid", "reaction-graph-topology", "flappy-control-topology",
		"typing-input-modes", "2048-simulated-depth", "minesweeper-simulated-depth",
		"delegation-efficiency-levels",
	} {
		require.True(t, seen[id], "built-in optimization space %s is declared", id)
	}
	graph, ok := catalog.OptimizationSpace("reaction-graph-topology")
	require.True(t, ok)
	require.Len(t, graph.Space.Variants, 2)
	require.Len(t, graph.Space.Dimensions, 1)
	require.Equal(t, "graph", graph.Space.Dimensions[0].Path[:5])

	flappy, ok := catalog.OptimizationSpace("flappy-control-topology")
	require.True(t, ok)
	require.Equal(t, []string{"flappy-bird"}, flappy.Benchmarks)
	require.Len(t, flappy.Space.Dimensions, 3)
	for _, dimension := range flappy.Space.Dimensions {
		require.Equal(t, "graph", dimension.Path[:5])
	}
	candidates, summary, err := GenerateCandidates(flappy.Space)
	require.NoError(t, err)
	require.Len(t, candidates, 8)
	require.Equal(t, 8, summary.CandidateCount)
}

func TestCatalogRejectsInvalidOptimizationSpaces(t *testing.T) {
	base := Catalog{Version: 1, Benchmarks: []Benchmark{{
		ID: "sample", Name: "Sample", Family: FamilyPlayground, Surface: "browser", Level: 2,
		Status: StatusAvailable, Description: "desc", Fixture: "sample", Controller: ControllerScriptedBrowser,
		Metric:   Metric{Name: "score", Unit: "points", Direction: DirectionHigher},
		Protocol: Protocol{Trials: 1, TimeoutMS: 1000, Reset: "page-reload"},
	}}, OptimizationSpaces: []OptimizationSpace{{
		ID: "grid", Name: "Grid", Description: "Grid search.", Benchmarks: []string{"sample"},
		Space: SearchSpace{Base: ControllerSpec{Kind: ControllerScriptedBrowser}, Dimensions: []SearchDimension{{Option: "observation", Values: []any{"frame", "oracle"}}}},
	}}}
	require.NoError(t, ValidateCatalog(base))

	unknown := base
	unknown.OptimizationSpaces = []OptimizationSpace{{ID: "grid", Name: "Grid", Description: "Grid.", Benchmarks: []string{"missing"}, Space: base.OptimizationSpaces[0].Space}}
	require.ErrorContains(t, ValidateCatalog(unknown), "unknown benchmark")

	duplicate := base
	duplicate.OptimizationSpaces = append(append([]OptimizationSpace(nil), base.OptimizationSpaces...), base.OptimizationSpaces[0])
	require.ErrorContains(t, ValidateCatalog(duplicate), "duplicated")

	empty := base
	empty.OptimizationSpaces = []OptimizationSpace{{ID: "grid", Name: "Grid", Description: "Grid.", Benchmarks: []string{"sample"}}}
	require.ErrorContains(t, ValidateCatalog(empty), "base.kind")

	invalid := base
	invalid.OptimizationSpaces = []OptimizationSpace{{ID: "grid", Name: "Grid", Description: "Grid.", Benchmarks: []string{"sample"}, Space: SearchSpace{Base: ControllerSpec{Kind: "missing"}}}}
	require.ErrorContains(t, ValidateCatalog(invalid), "not a declared controller")
}

func TestGraphComponentsDeclareConfigFieldsAndStructuredOptionFormat(t *testing.T) {
	components := GraphComponents()
	require.NotEmpty(t, components)
	byType := map[string]GraphComponentInfo{}
	for _, component := range components {
		require.NotEmpty(t, component.Type)
		require.NotEmpty(t, component.Family)
		require.NotEmpty(t, component.Description)
		require.False(t, byType[component.Type].Type == component.Type, "duplicate component %s", component.Type)
		byType[component.Type] = component
		seen := map[string]bool{}
		for _, field := range component.Fields {
			require.False(t, seen[field.Name], "%s repeats field %s", component.Type, field.Name)
			seen[field.Name] = true
			require.NoError(t, framegraph.ValidateFieldInfo(field, true), component.Type)
		}
	}
	require.NotEmpty(t, byType[GraphDetectorVLM].Fields)
	require.NotEmpty(t, byType[GraphRouterRule].Fields)
	require.NotEmpty(t, byType[GraphPolicyControl].Fields)
	graphController, ok := Controller(ControllerGraphBrowser)
	require.True(t, ok)
	var graphOption Option
	for _, option := range graphController.Options {
		if option.Name == "graph" {
			graphOption = option
		}
	}
	require.Equal(t, "graph", graphOption.Format)
	require.Equal(t, "json", graphOption.Type)
	agentController, ok := Controller(ControllerAgentSession)
	require.True(t, ok)
	for _, option := range agentController.Options {
		if option.Name == "graph" {
			require.Equal(t, "live-graph", option.Format)
		}
	}
	for _, controller := range Controllers() {
		for _, option := range controller.Options {
			require.Contains(t, []string{"", "graph", "live-graph"}, option.Format, "%s.%s", controller.Kind, option.Name)
		}
	}
}
