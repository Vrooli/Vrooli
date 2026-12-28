// Package benchmarks owns the declarative benchmark catalog, the local
// playground fixture and the experiment runner that screens configurations
// with early stopping. Device and browser execution stays with their owners.
package benchmarks

import (
	_ "embed"
	"fmt"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

//go:embed catalog.yaml
var embeddedCatalog []byte

const (
	FamilyPlayground   = "playground"
	FamilyExternal     = "external"
	FamilyDevice       = "device"
	FamilyArchitecture = "architecture"

	StatusAvailable     = "available"
	StatusPlanned       = "planned"
	StatusRequiresSetup = "requires_setup"

	DirectionHigher = "higher"
	DirectionLower  = "lower"

	ControllerScriptedBrowser     = "scripted-browser"
	ControllerExternalCommand     = "external-command"
	ControllerOllamaBrowser       = "ollama-browser"
	ControllerGraphBrowser        = "graph-browser"
	ControllerSimulated           = "simulated-policy"
	ControllerAgentSession        = "agent-session"
	ControllerArchitectureHarness = "architecture-harness"

	MetricSourceRouteMetric      = "route_metric"
	MetricSourceWallMS           = "wall_ms"
	MetricSourceActionsPerSecond = "actions_per_second"
	MetricSourceInferenceCalls   = "inference_calls"
)

// Metric declares the primary measurement for a benchmark. Target is the
// default "good enough" threshold an experiment may stop on; an explicit
// experiment target overrides it.
type Metric struct {
	Name      string   `json:"name" yaml:"name"`
	Unit      string   `json:"unit" yaml:"unit"`
	Direction string   `json:"direction" yaml:"direction"`
	Target    *float64 `json:"target,omitempty" yaml:"target"`
	// Source declares how a live route-capture outcome can derive this metric
	// from execution telemetry. Empty or route_metric means the task harness
	// must supply the score explicitly.
	Source string `json:"source,omitempty" yaml:"source,omitempty"`
}

// LiveTask declares a bounded goal executed by a live agent runtime against a
// connected device. Exactly one terminal assertion is required so benchmark
// success is independently verified by the runtime, not self-reported by a
// model.
type LiveTask struct {
	Goal                    string `json:"goal" yaml:"goal"`
	ExpectForegroundPackage string `json:"expect_foreground_package,omitempty" yaml:"expect_foreground_package,omitempty"`
	ExpectSelectedControl   string `json:"expect_selected_control,omitempty" yaml:"expect_selected_control,omitempty"`
	ExpectScreenState       string `json:"expect_screen_state,omitempty" yaml:"expect_screen_state,omitempty"`
}

// Protocol declares the default trial budget and reset semantics.
type Protocol struct {
	Trials    int    `json:"trials" yaml:"trials"`
	TimeoutMS int    `json:"timeout_ms" yaml:"timeout_ms"`
	Reset     string `json:"reset" yaml:"reset"`
}

// Benchmark is one entry in the catalog. Planned and requires_setup entries
// are visible so gaps are queryable; only available entries are runnable.
type Benchmark struct {
	ID             string            `json:"id" yaml:"id"`
	Name           string            `json:"name" yaml:"name"`
	Family         string            `json:"family" yaml:"family"`
	Surface        string            `json:"surface" yaml:"surface"`
	Level          int               `json:"level" yaml:"level"`
	Status         string            `json:"status" yaml:"status"`
	Adapter        string            `json:"adapter,omitempty" yaml:"adapter"`
	AdapterCommand []string          `json:"adapter_command,omitempty" yaml:"adapter_command"`
	Upstream       string            `json:"upstream,omitempty" yaml:"upstream"`
	Description    string            `json:"description" yaml:"description"`
	Task           string            `json:"task,omitempty" yaml:"task"`
	Tags           []string          `json:"tags,omitempty" yaml:"tags"`
	Fixture        string            `json:"fixture,omitempty" yaml:"fixture"`
	Controller     string            `json:"controller,omitempty" yaml:"controller"`
	RequiresSetup  string            `json:"requires_setup,omitempty" yaml:"requires_setup"`
	Live           *LiveTask         `json:"live,omitempty" yaml:"live,omitempty"`
	Architecture   *ArchitectureSpec `json:"architecture,omitempty" yaml:"architecture,omitempty"`
	Metric         Metric            `json:"metric" yaml:"metric"`
	Protocol       Protocol          `json:"protocol" yaml:"protocol"`
}

// TaskSet partitions stored experiment evidence into router training and
// held-out evaluation tasks by context selector. Held-out membership always
// wins, so an experiment matching both selectors never leaks into training.
type TaskSet struct {
	ID          string            `json:"id" yaml:"id"`
	Description string            `json:"description,omitempty" yaml:"description,omitempty"`
	Benchmarks  []string          `json:"benchmarks,omitempty" yaml:"benchmarks,omitempty"`
	Holdout     map[string]string `json:"holdout" yaml:"holdout"`
	Train       map[string]string `json:"train,omitempty" yaml:"train,omitempty"`
	// StripContextKeys names scope-only keys (for example `split`) removed from
	// task context before exact/nearest routing features and task ids are
	// derived. Evidence matching still uses the full stored context.
	StripContextKeys []string `json:"strip_context_keys,omitempty" yaml:"strip_context_keys,omitempty"`
}

// BenchmarkSuite is a declared grouping of benchmarks for a screening pass.
// Suites are data: the sandbox selects their benchmark ids without hardcoding
// another benchmark-selection branch in the UI or runner.
type BenchmarkSuite struct {
	ID          string   `json:"id" yaml:"id"`
	Name        string   `json:"name" yaml:"name"`
	Description string   `json:"description" yaml:"description"`
	Benchmarks  []string `json:"benchmarks" yaml:"benchmarks"`
}

// OptimizationSpace pairs one declared SearchSpace with the benchmarks it is
// intended to screen. The optimizer still validates the space through the
// normal experiment engine; the declaration makes discovery and Studio
// execution data-driven without duplicating controller options in the UI.
type OptimizationSpace struct {
	ID          string      `json:"id" yaml:"id"`
	Name        string      `json:"name" yaml:"name"`
	Description string      `json:"description" yaml:"description"`
	Benchmarks  []string    `json:"benchmarks" yaml:"benchmarks"`
	Space       SearchSpace `json:"space" yaml:"space"`
}

// Catalog is the versioned benchmark declaration file.
type Catalog struct {
	Version            int                 `json:"version" yaml:"version"`
	Benchmarks         []Benchmark         `json:"benchmarks" yaml:"benchmarks"`
	TaskSets           []TaskSet           `json:"task_sets,omitempty" yaml:"task_sets,omitempty"`
	Suites             []BenchmarkSuite    `json:"suites,omitempty" yaml:"suites,omitempty"`
	OptimizationSpaces []OptimizationSpace `json:"optimization_spaces,omitempty" yaml:"optimization_spaces,omitempty"`
}

// CatalogStats is a compact summary returned with the catalog.
type CatalogStats struct {
	Total         int `json:"total"`
	Available     int `json:"available"`
	Playground    int `json:"playground"`
	External      int `json:"external"`
	Device        int `json:"device"`
	Architecture  int `json:"architecture"`
	Planned       int `json:"planned"`
	RequiresSetup int `json:"requires_setup"`
}

// LoadCatalog parses and validates the embedded catalog. An optional overlay
// file may add benchmarks or replace entries with the same id, which keeps
// operator-specific external suites out of the built-in declarations.
func LoadCatalog(overlayPath string) (Catalog, error) {
	catalog, err := parseCatalog(embeddedCatalog)
	if err != nil {
		return Catalog{}, fmt.Errorf("load built-in benchmark catalog: %w", err)
	}
	overlayPath = strings.TrimSpace(overlayPath)
	if overlayPath == "" {
		return catalog, nil
	}
	raw, err := os.ReadFile(overlayPath)
	if err != nil {
		return Catalog{}, fmt.Errorf("read benchmark catalog overlay: %w", err)
	}
	// Validate the overlay only after merging: an operator overlay may add a
	// task set or replace one benchmark without restating every built-in entry.
	var overlay Catalog
	if err := yaml.Unmarshal(raw, &overlay); err != nil {
		return Catalog{}, fmt.Errorf("parse benchmark catalog overlay: %w", err)
	}
	if overlay.Version != 0 && overlay.Version != catalog.Version {
		return Catalog{}, fmt.Errorf("benchmark catalog overlay version %d does not match %d", overlay.Version, catalog.Version)
	}
	for _, item := range overlay.Benchmarks {
		if index := slices.IndexFunc(catalog.Benchmarks, func(existing Benchmark) bool { return existing.ID == item.ID }); index >= 0 {
			catalog.Benchmarks[index] = item
		} else {
			catalog.Benchmarks = append(catalog.Benchmarks, item)
		}
	}
	for _, item := range overlay.TaskSets {
		if index := slices.IndexFunc(catalog.TaskSets, func(existing TaskSet) bool { return existing.ID == item.ID }); index >= 0 {
			catalog.TaskSets[index] = item
		} else {
			catalog.TaskSets = append(catalog.TaskSets, item)
		}
	}
	for _, item := range overlay.Suites {
		if index := slices.IndexFunc(catalog.Suites, func(existing BenchmarkSuite) bool { return existing.ID == item.ID }); index >= 0 {
			catalog.Suites[index] = item
		} else {
			catalog.Suites = append(catalog.Suites, item)
		}
	}
	for _, item := range overlay.OptimizationSpaces {
		if index := slices.IndexFunc(catalog.OptimizationSpaces, func(existing OptimizationSpace) bool { return existing.ID == item.ID }); index >= 0 {
			catalog.OptimizationSpaces[index] = item
		} else {
			catalog.OptimizationSpaces = append(catalog.OptimizationSpaces, item)
		}
	}
	if err := ValidateCatalog(catalog); err != nil {
		return Catalog{}, fmt.Errorf("validate merged benchmark catalog: %w", err)
	}
	if err := normalizeCatalogOptimizationSpaces(&catalog); err != nil {
		return Catalog{}, fmt.Errorf("normalize merged benchmark catalog: %w", err)
	}
	return catalog, nil
}

func normalizeCatalogOptimizationSpaces(catalog *Catalog) error {
	for index := range catalog.OptimizationSpaces {
		preset := &catalog.OptimizationSpaces[index]
		if strings.TrimSpace(preset.Space.ID) == "" {
			preset.Space.ID = strings.TrimSpace(preset.ID)
		}
		if strings.TrimSpace(preset.Space.Description) == "" {
			preset.Space.Description = strings.TrimSpace(preset.Description)
		}
		space, err := normalizedSearchSpace(preset.Space)
		if err != nil {
			return fmt.Errorf("optimization space %q: %w", preset.ID, err)
		}
		preset.Space = space
	}
	return nil
}

func parseCatalog(raw []byte) (Catalog, error) {
	var catalog Catalog
	if err := yaml.Unmarshal(raw, &catalog); err != nil {
		return Catalog{}, err
	}
	if err := ValidateCatalog(catalog); err != nil {
		return Catalog{}, err
	}
	if err := normalizeCatalogOptimizationSpaces(&catalog); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}

// ValidateCatalog rejects ambiguous or incomplete declarations before they
// can reach a runner. Planned entries may omit a fixture; available entries
// may not.
func ValidateCatalog(catalog Catalog) error {
	if catalog.Version != 1 {
		return fmt.Errorf("unsupported benchmark catalog version %d", catalog.Version)
	}
	if len(catalog.Benchmarks) == 0 {
		return fmt.Errorf("benchmark catalog has no entries")
	}
	seen := make(map[string]bool, len(catalog.Benchmarks))
	for _, item := range catalog.Benchmarks {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			return fmt.Errorf("benchmark id %q is empty or duplicated", item.ID)
		}
		seen[id] = true
		if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Description) == "" {
			return fmt.Errorf("benchmark %q requires a name and description", id)
		}
		switch item.Family {
		case FamilyPlayground, FamilyExternal, FamilyDevice, FamilyArchitecture:
		default:
			return fmt.Errorf("benchmark %q has unknown family %q", id, item.Family)
		}
		if _, err := NormalizeMetricSource(item.Metric.Source); err != nil {
			return fmt.Errorf("benchmark %q metric source: %w", id, err)
		}
		source, _ := NormalizeMetricSource(item.Metric.Source)
		if item.Family == FamilyDevice {
			if item.Live == nil {
				return fmt.Errorf("device benchmark %q requires a live task declaration", id)
			}
			if err := ValidateLiveTask(*item.Live); err != nil {
				return fmt.Errorf("device benchmark %q live task: %w", id, err)
			}
			if item.Status == StatusAvailable && !TelemetryMetricSource(source) {
				return fmt.Errorf("available device benchmark %q requires a telemetry metric source (%s, %s, or %s)", id, MetricSourceWallMS, MetricSourceActionsPerSecond, MetricSourceInferenceCalls)
			}
			if item.Status == StatusAvailable {
				reset := strings.ToLower(strings.TrimSpace(item.Protocol.Reset))
				if reset != "home" && reset != "none" {
					return fmt.Errorf("available device benchmark %q reset must be home or none", id)
				}
			}
		} else if item.Live != nil {
			return fmt.Errorf("benchmark %q declares a live task but family is %q", id, item.Family)
		}
		if item.Family == FamilyArchitecture {
			if item.Architecture == nil {
				return fmt.Errorf("architecture benchmark %q requires an architecture harness declaration", id)
			}
			if err := ValidateArchitectureBenchmark(item); err != nil {
				return err
			}
		} else if item.Architecture != nil {
			return fmt.Errorf("benchmark %q declares an architecture harness but family is %q", id, item.Family)
		}
		switch item.Status {
		case StatusAvailable, StatusPlanned, StatusRequiresSetup:
		default:
			return fmt.Errorf("benchmark %q has unknown status %q", id, item.Status)
		}
		if item.Metric.Name == "" || item.Metric.Unit == "" {
			return fmt.Errorf("benchmark %q requires metric name and unit", id)
		}
		if item.Metric.Direction != DirectionHigher && item.Metric.Direction != DirectionLower {
			return fmt.Errorf("benchmark %q metric direction must be higher or lower", id)
		}
		if item.Status == StatusAvailable {
			if item.Family == FamilyPlayground && strings.TrimSpace(item.Fixture) == "" {
				return fmt.Errorf("available playground benchmark %q requires a fixture", id)
			}
			if item.Family == FamilyExternal {
				if strings.TrimSpace(item.Adapter) == "" {
					return fmt.Errorf("available external benchmark %q requires an adapter", id)
				}
				if len(item.AdapterCommand) == 0 || strings.TrimSpace(item.AdapterCommand[0]) == "" {
					return fmt.Errorf("available external benchmark %q requires adapter_command", id)
				}
			}
			if item.Protocol.Trials < 1 || item.Protocol.TimeoutMS < 1 {
				return fmt.Errorf("available benchmark %q requires positive trials and timeout_ms", id)
			}
		}
		if item.Status != StatusAvailable && strings.TrimSpace(item.RequiresSetup) == "" {
			return fmt.Errorf("unavailable benchmark %q must state what setup is required", id)
		}
	}
	seenTaskSet := make(map[string]bool, len(catalog.TaskSets))
	for _, item := range catalog.TaskSets {
		id := strings.TrimSpace(item.ID)
		if id == "" || seenTaskSet[id] {
			return fmt.Errorf("task set id %q is empty or duplicated", item.ID)
		}
		seenTaskSet[id] = true
		if strings.TrimSpace(item.Description) == "" {
			return fmt.Errorf("task set %q requires a description", id)
		}
		holdout, err := normalizeContextMap(item.Holdout)
		if err != nil {
			return fmt.Errorf("task set %q holdout selector: %w", id, err)
		}
		if len(holdout) == 0 {
			return fmt.Errorf("task set %q requires a non-empty holdout selector", id)
		}
		train, err := normalizeContextMap(item.Train)
		if err != nil {
			return fmt.Errorf("task set %q train selector: %w", id, err)
		}
		for key, value := range train {
			if holdout[key] == value {
				return fmt.Errorf("task set %q train and holdout selectors overlap at %s=%s", id, key, value)
			}
		}
		if _, err := normalizeStripContextKeys(item.StripContextKeys); err != nil {
			return fmt.Errorf("task set %q strip_context_keys: %w", id, err)
		}
		seenBenchmark := map[string]bool{}
		for _, benchmarkID := range item.Benchmarks {
			benchmarkID = strings.TrimSpace(benchmarkID)
			if benchmarkID == "" || seenBenchmark[benchmarkID] {
				return fmt.Errorf("task set %q has an empty or duplicated benchmark id %q", id, benchmarkID)
			}
			seenBenchmark[benchmarkID] = true
			if _, ok := catalog.Benchmark(benchmarkID); !ok {
				return fmt.Errorf("task set %q references unknown benchmark %q", id, benchmarkID)
			}
		}
	}
	seenSuite := make(map[string]bool, len(catalog.Suites))
	for _, item := range catalog.Suites {
		id := strings.TrimSpace(item.ID)
		if id == "" || seenSuite[id] {
			return fmt.Errorf("benchmark suite id %q is empty or duplicated", item.ID)
		}
		seenSuite[id] = true
		if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Description) == "" {
			return fmt.Errorf("benchmark suite %q requires a name and description", id)
		}
		if len(item.Benchmarks) == 0 {
			return fmt.Errorf("benchmark suite %q requires at least one benchmark", id)
		}
		seenBenchmark := map[string]bool{}
		for _, benchmarkID := range item.Benchmarks {
			benchmarkID = strings.TrimSpace(benchmarkID)
			if benchmarkID == "" || seenBenchmark[benchmarkID] {
				return fmt.Errorf("benchmark suite %q has an empty or duplicated benchmark id %q", id, benchmarkID)
			}
			seenBenchmark[benchmarkID] = true
			if _, ok := catalog.Benchmark(benchmarkID); !ok {
				return fmt.Errorf("benchmark suite %q references unknown benchmark %q", id, benchmarkID)
			}
		}
	}
	seenOptimization := make(map[string]bool, len(catalog.OptimizationSpaces))
	for _, item := range catalog.OptimizationSpaces {
		id := strings.TrimSpace(item.ID)
		if id == "" || seenOptimization[id] {
			return fmt.Errorf("optimization space id %q is empty or duplicated", item.ID)
		}
		seenOptimization[id] = true
		if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.Description) == "" {
			return fmt.Errorf("optimization space %q requires a name and description", id)
		}
		if len(item.Benchmarks) == 0 {
			return fmt.Errorf("optimization space %q requires at least one benchmark", id)
		}
		seenBenchmark := map[string]bool{}
		for _, benchmarkID := range item.Benchmarks {
			benchmarkID = strings.TrimSpace(benchmarkID)
			if benchmarkID == "" || seenBenchmark[benchmarkID] {
				return fmt.Errorf("optimization space %q has an empty or duplicated benchmark id %q", id, benchmarkID)
			}
			seenBenchmark[benchmarkID] = true
			benchmark, ok := catalog.Benchmark(benchmarkID)
			if !ok {
				return fmt.Errorf("optimization space %q references unknown benchmark %q", id, benchmarkID)
			}
			if benchmark.Status != StatusAvailable {
				return fmt.Errorf("optimization space %q references unavailable benchmark %q", id, benchmarkID)
			}
		}
		if _, err := normalizedSearchSpace(item.Space); err != nil {
			return fmt.Errorf("optimization space %q: %w", id, err)
		}
	}
	return nil
}

func (c Catalog) Benchmark(id string) (Benchmark, bool) {
	for _, item := range c.Benchmarks {
		if item.ID == id {
			return item, true
		}
	}
	return Benchmark{}, false
}

func (c Catalog) TaskSet(id string) (TaskSet, bool) {
	for _, item := range c.TaskSets {
		if item.ID == id {
			return item, true
		}
	}
	return TaskSet{}, false
}

func (c Catalog) Suite(id string) (BenchmarkSuite, bool) {
	for _, item := range c.Suites {
		if item.ID == id {
			return item, true
		}
	}
	return BenchmarkSuite{}, false
}

func (c Catalog) OptimizationSpace(id string) (OptimizationSpace, bool) {
	for _, item := range c.OptimizationSpaces {
		if item.ID == id {
			return item, true
		}
	}
	return OptimizationSpace{}, false
}

func (c Catalog) Stats() CatalogStats {
	stats := CatalogStats{Total: len(c.Benchmarks)}
	for _, item := range c.Benchmarks {
		switch item.Family {
		case FamilyPlayground:
			stats.Playground++
		case FamilyExternal:
			stats.External++
		case FamilyDevice:
			stats.Device++
		case FamilyArchitecture:
			stats.Architecture++
		}
		switch item.Status {
		case StatusAvailable:
			stats.Available++
		case StatusPlanned:
			stats.Planned++
		case StatusRequiresSetup:
			stats.RequiresSetup++
		}
	}
	return stats
}

// ControllerInfo describes a controller kind the runner can dispatch to.
type ControllerInfo struct {
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	Description string   `json:"description"`
	Options     []Option `json:"options,omitempty"`
}

// Option describes one controller option for schema-generated sandbox forms
// as well as API clients. Type is one of string, integer, number, boolean,
// enum or json; empty means inferred from Values/Default for compatibility.
type Option struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        string   `json:"type,omitempty"`
	Values      []string `json:"values,omitempty"`
	Default     string   `json:"default,omitempty"`
	Multiline   bool     `json:"multiline,omitempty"`
	// Format names an optional structured editor for a json option. Values are
	// graph (benchmark graph_components) and live-graph (live_graph_components).
	Format string `json:"format,omitempty"`
}

// Controllers is the declared controller vocabulary, returned with the
// catalog so a caller can build an experiment without reading source.
func Controllers() []ControllerInfo {
	return []ControllerInfo{
		{
			Kind:        ControllerScriptedBrowser,
			Status:      StatusAvailable,
			Description: "Drive the managed browser through Device Control's browser target service. Playground benchmarks use the fixture's declared oracle state; reaction-time can instead measure a screenshot loop.",
			Options: []Option{
				{Name: "observation", Description: "Reaction-time observation source.", Type: "enum", Values: []string{"frame", "oracle"}, Default: "frame"},
				{Name: "input_mode", Description: "Typing-text delivery mode.", Type: "enum", Values: []string{"text", "keys"}, Default: "text"},
				{Name: "poll_ms", Description: "Polling interval for oracle observations (10-500 ms).", Type: "integer", Default: "25"},
				{Name: "record_trace", Description: "Record a bounded frame observation trace with oracle labels for offline replay (supported on reaction-time and whack-a-mole frame loops).", Type: "boolean", Default: "false"},
			},
		},
		{
			Kind:        ControllerOllamaBrowser,
			Status:      StatusAvailable,
			Description: "Ask a local chat model for one JSON action per turn on a turn-based playground fixture (2048, minesweeper), then perform that action through the managed browser. Supports Ollama API or an OpenAI-compatible local server such as GPU-backed llama-server. Records inference calls and prompt/eval tokens; Gate fails before trials when the model or endpoint is unavailable.",
			Options: []Option{
				{Name: "backend", Description: "Model API backend: ollama (default) or openai (OpenAI-compatible /v1/chat/completions, including llama-server aliases).", Type: "enum", Values: []string{"ollama", "openai", "llama-server"}, Default: "ollama"},
				{Name: "endpoint", Description: "Model HTTP endpoint (default depends on backend: Ollama 11434 or OpenAI-compatible 8080).", Type: "string", Default: "http://127.0.0.1:11434"},
				{Name: "model", Description: "Model name; defaults to DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL.", Type: "string"},
				{Name: "max_tokens", Description: "Per-decision completion token bound (8-4096, default 96).", Type: "integer", Default: "96"},
				{Name: "timeout_ms", Description: "Per-decision timeout in milliseconds (default 60000 to allow a cold local model load).", Type: "integer", Default: "60000"},
				{Name: "temperature", Description: "Model temperature (default 0).", Type: "number", Default: "0"},
				{Name: "prompt_style", Description: "Prompt variant: direct (default) or guided (asks the model to weigh the declared heuristics silently before answering).", Type: "enum", Values: []string{"direct", "guided"}, Default: "direct"},
				{Name: "history", Description: "Number of recent actions included in the next prompt (0-8, default 0).", Type: "integer", Default: "0"},
				{Name: "seed", Description: "Optional deterministic model seed.", Type: "integer"},
				{Name: "thinking", Description: "Thinking-model mode: auto, true or false (default auto).", Type: "enum", Values: []string{"auto", "true", "false"}, Default: "auto"},
				{Name: "max_moves", Description: "Optional page-enforced turn budget for screening long games.", Type: "integer"},
				{Name: "poll_ms", Description: "Polling interval for graph frame capture or oracle state (1-500 ms, default 5).", Type: "integer", Default: "5"},
			},
		},
		{
			Kind:        ControllerGraphBrowser,
			Status:      StatusAvailable,
			Description: "Compose an agent architecture from declared graph nodes and run it against frame playground fixtures (reaction-time, aim-trainer, whack-a-mole: observer.frame, detector.color|detector.blob|detector.vlm, tracker.linear, policy.reactive|policy.tracker, executor.browser; typing-test: observer.frame, observer.ocr, policy.text, executor.browser; chrome-dino, flappy-bird, pong: observer.frame, detector.color|detector.blob|detector.gap, dual tracker.linear, policy.control with actuator prediction/range/directional trigger, executor.browser) or turn-based fixtures (2048, minesweeper: observer.oracle, transformer.project, memory.recent, policy.heuristic, policy.ollama, router.rule, select.first, verifier.action, executor.browser). Node topology, color/blob/gap/VLM perception with optional point refinement, tracking/prediction, OCR/text actions, key control, prompt style, memory and routing are data; per-node executions, calls, tokens and duration are recorded in trial evidence.",
			Options: []Option{
				{Name: "graph", Description: "Graph document with nodes (id, type, inputs, when, config) and output node id. See graph_components in the catalog for the component vocabulary.", Type: "json", Default: "", Multiline: true, Format: "graph"},
				{Name: "backend", Description: "Model API backend when the graph contains model nodes: ollama (default) or openai (OpenAI-compatible /v1/chat/completions, including llama-server aliases).", Type: "enum", Values: []string{"ollama", "openai", "llama-server"}, Default: "ollama"},
				{Name: "endpoint", Description: "Model HTTP endpoint when the graph contains policy.ollama or detector.vlm (default depends on backend: Ollama 11434 or OpenAI-compatible 8080).", Type: "string", Default: "http://127.0.0.1:11434"},
				{Name: "model", Description: "Model name when the graph contains policy.ollama or detector.vlm; defaults to DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL.", Type: "string"},
				{Name: "max_tokens", Description: "Per-decision completion token bound (8-4096, default 96).", Type: "integer", Default: "96"},
				{Name: "timeout_ms", Description: "Per-decision timeout in milliseconds (default 60000).", Type: "integer", Default: "60000"},
				{Name: "temperature", Description: "Model temperature (default 0).", Type: "number", Default: "0"},
				{Name: "seed", Description: "Optional deterministic model seed.", Type: "integer"},
				{Name: "thinking", Description: "Thinking-model mode: auto, true or false (default auto).", Type: "enum", Values: []string{"auto", "true", "false"}, Default: "auto"},
				{Name: "max_moves", Description: "Optional page-enforced turn budget for screening long games.", Type: "integer"},
				{Name: "poll_ms", Description: "Polling interval for oracle state (1-500 ms, default 5).", Type: "integer", Default: "5"},
				{Name: "trial_timeout_ms", Description: "Optional per-trial timeout override in milliseconds (100-600000) for slow models or scripts.", Type: "integer"},
			},
		},
		{
			Kind:        ControllerSimulated,
			Status:      StatusAvailable,
			Description: "Run a declared replay policy closed-loop against a deterministic Go fixture model with no browser or device. The experiment engine still owns seeds, early stopping, budgets, Pareto frontiers and routing, so policies can be screened and optimized offline.",
			Options: []Option{
				{Name: "policy", Description: "Declared replay policy id (defaults to the single policy for the fixture when unambiguous).", Type: "string"},
				{Name: "max_steps", Description: "Decision/step budget per trial (default simulator limit).", Type: "integer"},
				{Name: "max_moves", Description: "Fixture turn budget for 2048 or minesweeper.", Type: "integer"},
			},
		},
		{
			Kind:        ControllerAgentSession,
			Status:      StatusAvailable,
			Description: "Run a declared live device benchmark task through Device Control's bounded agent runtime with the selected planning mode, observation preference, run limits, planner limits, navigation-memory policy or declarative live agent graph. Device tasks require one independently verified terminal assertion and a telemetry metric source; route-bound agent-session runs apply the same typed options and fail closed for unsupported kinds or options.",
			Options: []Option{
				{Name: "planning_mode", Description: "Validated planning route.", Type: "enum", Values: []string{routecapture.PlanningModeAutomatic, routecapture.PlanningModeDirect, routecapture.PlanningModeDecision}, Default: routecapture.PlanningModeAutomatic},
				{Name: "observation_preference", Description: "Preferred observation route inside the configured observation policy.", Type: "enum", Values: []string{routecapture.ObservationSemanticFirst, routecapture.ObservationImageFirst, routecapture.ObservationSemanticOnly, routecapture.ObservationImageOnly}, Default: routecapture.ObservationSemanticFirst},
				{Name: "inference_profile", Description: "Gateway policy profile for planner inference: local-only (default), local-first, cheap-first or quality-first. AI Gateway still owns provider/model selection and enforces privacy, consent and spend policy.", Type: "enum", Values: []string{routecapture.InferenceProfileLocalOnly, routecapture.InferenceProfileLocalFirst, routecapture.InferenceProfileCheapFirst, routecapture.InferenceProfileQualityFirst}, Default: routecapture.InferenceProfileLocalOnly},
				{Name: "max_iterations", Description: "Run iteration ceiling (1-8).", Type: "integer", Default: "8"},
				{Name: "max_duration_ms", Description: "Run time ceiling in milliseconds.", Type: "integer", Default: "90000"},
				{Name: "planner_timeout_ms", Description: "Per-planner-call timeout override in milliseconds (100-120000); omitted uses the configured planner default.", Type: "integer", Default: "30000"},
				{Name: "planner_max_output_tokens", Description: "Per-planner-call output token ceiling (8-4096); omitted uses the configured planner cap.", Type: "integer", Default: "256"},
				{Name: "navigation_memory", Description: "Confirmed navigation-memory replay policy: auto (default) or disabled.", Type: "enum", Values: []string{routecapture.NavigationMemoryAuto, routecapture.NavigationMemoryDisabled}, Default: routecapture.NavigationMemoryAuto},
				{Name: "graph", Description: "Optional declarative live agent graph document. Requires planning_mode automatic; see live_graph_components in the catalog for the supported node vocabulary. model/provider/backend/endpoint options stay unsupported because ai-gateway owns provider and model selection.", Type: "json", Multiline: true, Format: "live-graph"},
			},
		},
		{
			Kind:        ControllerArchitectureHarness,
			Status:      StatusAvailable,
			Description: "Run an architecture-resilience benchmark on the deterministic in-process harness built on the real agentgraph execution engine, or live-session mode against real Device Control agent sessions (provider capability-loss and observation-lag faults, live steering, runtime variant switching, human takeover, CPU pressure, delegation batches, live session action throughput and declarative planner decision quality; see architecture_harnesses live_session). Benchmark data declares the workload, fault window and planner-quality cases; controller options select the architecture policy under test. Trial evidence is labelled surface=in-process/engine=agentgraph or surface=live-session/engine=control-agent-session.",
			Options: []Option{
				{Name: "observation_preference", Description: "Preferred observation channel for the declared topology.", Type: "enum", Values: []string{"state", "semantics"}, Default: "state"},
				{Name: "disable_fallback", Description: "Disable declared fallback to the other observation channel when the preferred channel is unavailable.", Type: "boolean", Default: "false"},
				{Name: "staleness_policy", Description: "Whether the policy compares observation sequences to detect stale channels (check) or trusts the preferred channel (ignore).", Type: "enum", Values: []string{"check", "ignore"}, Default: "check"},
				{Name: "steering_policy", Description: "Whether the policy observes live objective changes each tick (live) or keeps the goal cached at start (cached).", Type: "enum", Values: []string{"live", "cached"}, Default: "live"},
				{Name: "takeover_policy", Description: "Whether agent input yields during human takeover (yield) or keeps executing (ignore).", Type: "enum", Values: []string{"yield", "ignore"}, Default: "yield"},
				{Name: "cadence", Description: "Resource-pressure cadence policy recorded with trial evidence.", Type: "enum", Values: []string{"adaptive", "fixed"}, Default: "adaptive"},
				{Name: "delegation", Description: "Delegation level for delegation-efficiency: direct, semantic, skill or agent.", Type: "enum", Values: []string{"direct", "semantic", "skill", "agent"}, Default: "direct"},
				{Name: "pressure_workers", Description: "Real background CPU contention workers for shared-hardware-pressure (bounded by local CPU count).", Type: "integer", Default: "1"},
				{Name: "tokens_per_round_trip", Description: "Declared token estimate per parent round trip for delegation-efficiency token modeling.", Type: "integer", Default: "128"},
				{Name: "max_steps", Description: "Optional trial tick budget override (1-1000).", Type: "integer"},
				{Name: "transport", Description: "Execution surface: deterministic in-process agentgraph harness (in-process) or real Device Control agent sessions and provider faults on a live device (live-session).", Type: "enum", Values: []string{"in-process", "live-session"}, Default: "in-process"},
				{Name: "device", Description: "Device id, serial or exact name for live-session trials (required when transport=live-session).", Type: "string"},
				{Name: "batch_actions", Description: "Number of coordinate-free wait actions in live session batches (1-32, default 12).", Type: "integer", Default: "12"},
				{Name: "action_settle_ms", Description: "Per-action settle time for live session wait actions (1-5000 ms, default 30).", Type: "integer", Default: "30"},
				{Name: "inject_delay_ms", Description: "Post-first-action delay before live steering/takeover injection (1-5000 ms, default 80).", Type: "integer", Default: "80"},
				{Name: "action_kind", Description: "Coordinate-free session action used by session-throughput: wait, key, text or semantic-target.", Type: "enum", Values: []string{"wait", "key", "text", "semantic-target"}, Default: "wait"},
				{Name: "action_target", Description: "Key name, text or semantic target used when session-throughput action_kind is not wait.", Type: "string"},
			},
		},
		{
			Kind:        ControllerExternalCommand,
			Status:      StatusAvailable,
			Description: "Run an operator-configured executable that uses an upstream benchmark adapter (OSWorld, WebArena, MiniWoB++, AndroidWorld, ...). The stdin request carries schema vrooli.device-control.benchmark-adapter/v1 and operation trial or describe; trial returns one typed JSON outcome (optional schema/outcome/task_id/metric_name/token accounting), describe reports setup readiness, task inventory and issues without consuming a trial. The catalog entry declares adapter_command, or a controller spec may set command/args. Cancellation terminates the adapter process group.",
			Options: []Option{
				{Name: "command", Description: "Adapter executable (overrides benchmark.adapter_command).", Type: "string"},
				{Name: "args", Description: "Adapter arguments when command is set (JSON array of strings).", Type: "json", Multiline: true},
				{Name: "working_dir", Description: "Optional working directory for the adapter.", Type: "string"},
				{Name: "env", Description: "Optional extra environment variables (JSON object of strings).", Type: "json", Multiline: true},
				{Name: "task_id", Description: "Optional explicit upstream task id; empty lets the adapter choose deterministically from seed.", Type: "string", Default: ""},
				{Name: "task_set", Description: "Optional upstream task-set selector passed through to the adapter.", Type: "string"},
				{Name: "probe_timeout_ms", Description: "Timeout for adapter describe preflight (100-120000 ms, default 10000).", Type: "integer", Default: "10000"},
			},
		},
	}
}
func Controller(id string) (ControllerInfo, bool) {
	for _, item := range Controllers() {
		if item.Kind == id {
			return item, true
		}
	}
	return ControllerInfo{}, false
}

// NormalizeMetricSource validates the declared telemetry binding for a
// benchmark metric. Empty and route_metric are equivalent: the task harness
// supplies the score explicitly.
func NormalizeMetricSource(source string) (string, error) {
	source = strings.ToLower(strings.TrimSpace(source))
	switch source {
	case "", MetricSourceRouteMetric:
		return "", nil
	case MetricSourceWallMS, MetricSourceActionsPerSecond, MetricSourceInferenceCalls:
		return source, nil
	default:
		return "", fmt.Errorf("metric source must be route_metric, wall_ms, actions_per_second, or inference_calls")
	}
}

// TelemetryMetricSource reports whether execution telemetry alone can produce
// the declared metric value.
func TelemetryMetricSource(source string) bool {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case MetricSourceWallMS, MetricSourceActionsPerSecond, MetricSourceInferenceCalls:
		return true
	default:
		return false
	}
}

// ValidateLiveTask checks the single independently verified terminal
// assertion a live task may declare.
func ValidateLiveTask(task LiveTask) error {
	if strings.TrimSpace(task.Goal) == "" {
		return fmt.Errorf("goal is required")
	}
	assertions := 0
	for _, value := range []string{task.ExpectForegroundPackage, task.ExpectSelectedControl, task.ExpectScreenState} {
		if strings.TrimSpace(value) != "" {
			assertions++
		}
	}
	if assertions != 1 {
		return fmt.Errorf("exactly one terminal assertion (foreground package, selected control, or screen state) is required")
	}
	if state := strings.TrimSpace(task.ExpectScreenState); state != "" && state != "on" && state != "off" {
		return fmt.Errorf("screen state assertion must be on or off")
	}
	return nil
}

// TelemetryMetricValue derives a metric from measured execution telemetry when
// the benchmark declares a telemetry source. A nil result means the caller
// must supply the benchmark score explicitly.
func TelemetryMetricValue(metric Metric, wallMS int64, actions, inferenceCalls int) *float64 {
	source, err := NormalizeMetricSource(metric.Source)
	if err != nil || !TelemetryMetricSource(source) {
		return nil
	}
	var value float64
	switch source {
	case MetricSourceWallMS:
		value = float64(wallMS)
	case MetricSourceActionsPerSecond:
		if wallMS <= 0 {
			return nil
		}
		value = float64(actions) * 1000 / float64(wallMS)
	case MetricSourceInferenceCalls:
		value = float64(inferenceCalls)
	}
	return &value
}
