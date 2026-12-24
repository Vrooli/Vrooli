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
	FamilyPlayground = "playground"
	FamilyExternal   = "external"
	FamilyDevice     = "device"

	StatusAvailable     = "available"
	StatusPlanned       = "planned"
	StatusRequiresSetup = "requires_setup"

	DirectionHigher = "higher"
	DirectionLower  = "lower"

	ControllerScriptedBrowser = "scripted-browser"
	ControllerExternalCommand = "external-command"
	ControllerOllamaBrowser   = "ollama-browser"
	ControllerGraphBrowser    = "graph-browser"
	ControllerSimulated       = "simulated-policy"
	ControllerAgentSession    = "agent-session"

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
	ID             string    `json:"id" yaml:"id"`
	Name           string    `json:"name" yaml:"name"`
	Family         string    `json:"family" yaml:"family"`
	Surface        string    `json:"surface" yaml:"surface"`
	Level          int       `json:"level" yaml:"level"`
	Status         string    `json:"status" yaml:"status"`
	Adapter        string    `json:"adapter,omitempty" yaml:"adapter"`
	AdapterCommand []string  `json:"adapter_command,omitempty" yaml:"adapter_command"`
	Upstream       string    `json:"upstream,omitempty" yaml:"upstream"`
	Description    string    `json:"description" yaml:"description"`
	Task           string    `json:"task,omitempty" yaml:"task"`
	Tags           []string  `json:"tags,omitempty" yaml:"tags"`
	Fixture        string    `json:"fixture,omitempty" yaml:"fixture"`
	Controller     string    `json:"controller,omitempty" yaml:"controller"`
	RequiresSetup  string    `json:"requires_setup,omitempty" yaml:"requires_setup"`
	Live           *LiveTask `json:"live,omitempty" yaml:"live,omitempty"`
	Metric         Metric    `json:"metric" yaml:"metric"`
	Protocol       Protocol  `json:"protocol" yaml:"protocol"`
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

// Catalog is the versioned benchmark declaration file.
type Catalog struct {
	Version    int         `json:"version" yaml:"version"`
	Benchmarks []Benchmark `json:"benchmarks" yaml:"benchmarks"`
	TaskSets   []TaskSet   `json:"task_sets,omitempty" yaml:"task_sets,omitempty"`
}

// CatalogStats is a compact summary returned with the catalog.
type CatalogStats struct {
	Total         int `json:"total"`
	Available     int `json:"available"`
	Playground    int `json:"playground"`
	External      int `json:"external"`
	Device        int `json:"device"`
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
	if err := ValidateCatalog(catalog); err != nil {
		return Catalog{}, fmt.Errorf("validate merged benchmark catalog: %w", err)
	}
	return catalog, nil
}

func parseCatalog(raw []byte) (Catalog, error) {
	var catalog Catalog
	if err := yaml.Unmarshal(raw, &catalog); err != nil {
		return Catalog{}, err
	}
	if err := ValidateCatalog(catalog); err != nil {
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
		case FamilyPlayground, FamilyExternal, FamilyDevice:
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

type Option struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Values      []string `json:"values,omitempty"`
	Default     string   `json:"default,omitempty"`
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
				{Name: "observation", Description: "Reaction-time observation source.", Values: []string{"frame", "oracle"}, Default: "frame"},
				{Name: "input_mode", Description: "Typing-text delivery mode.", Values: []string{"text", "keys"}, Default: "text"},
				{Name: "poll_ms", Description: "Polling interval for oracle observations (10-500 ms).", Default: "25"},
				{Name: "record_trace", Description: "Record a bounded frame observation trace with oracle labels for offline replay (supported on reaction-time and whack-a-mole frame loops).", Values: []string{"false", "true"}, Default: "false"},
			},
		},
		{
			Kind:        ControllerOllamaBrowser,
			Status:      StatusAvailable,
			Description: "Ask a local chat model for one JSON action per turn on a turn-based playground fixture (2048, minesweeper), then perform that action through the managed browser. Supports Ollama API or an OpenAI-compatible local server such as GPU-backed llama-server. Records inference calls and prompt/eval tokens; Gate fails before trials when the model or endpoint is unavailable.",
			Options: []Option{
				{Name: "backend", Description: "Model API backend: ollama (default) or openai (OpenAI-compatible /v1/chat/completions, including llama-server aliases).", Values: []string{"ollama", "openai", "llama-server"}, Default: "ollama"},
				{Name: "endpoint", Description: "Model HTTP endpoint (default depends on backend: Ollama 11434 or OpenAI-compatible 8080).", Default: "http://127.0.0.1:11434"},
				{Name: "model", Description: "Model name; defaults to DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL."},
				{Name: "max_tokens", Description: "Per-decision completion token bound (8-4096, default 96).", Default: "96"},
				{Name: "timeout_ms", Description: "Per-decision timeout in milliseconds (default 60000 to allow a cold local model load).", Default: "60000"},
				{Name: "temperature", Description: "Model temperature (default 0).", Default: "0"},
				{Name: "prompt_style", Description: "Prompt variant: direct (default) or guided (asks the model to weigh the declared heuristics silently before answering).", Values: []string{"direct", "guided"}, Default: "direct"},
				{Name: "history", Description: "Number of recent actions included in the next prompt (0-8, default 0).", Default: "0"},
				{Name: "seed", Description: "Optional deterministic model seed."},
				{Name: "thinking", Description: "Thinking-model mode: auto, true or false (default auto)."},
				{Name: "max_moves", Description: "Optional page-enforced turn budget for screening long games."},
				{Name: "poll_ms", Description: "Polling interval for graph frame capture or oracle state (1-500 ms, default 5).", Default: "5"},
			},
		},
		{
			Kind:        ControllerGraphBrowser,
			Status:      StatusAvailable,
			Description: "Compose an agent architecture from declared graph nodes and run it against frame playground fixtures (reaction-time, aim-trainer, whack-a-mole: observer.frame, detector.color|detector.blob|detector.vlm, tracker.linear, policy.reactive|policy.tracker, executor.browser; typing-test: observer.frame, observer.ocr, policy.text, executor.browser; chrome-dino, flappy-bird, pong: observer.frame, detector.color|detector.blob|detector.gap, dual tracker.linear, policy.control with actuator prediction/range/directional trigger, executor.browser) or turn-based fixtures (2048, minesweeper: observer.oracle, transformer.project, memory.recent, policy.heuristic, policy.ollama, router.rule, select.first, verifier.action, executor.browser). Node topology, color/blob/gap/VLM perception with optional point refinement, tracking/prediction, OCR/text actions, key control, prompt style, memory and routing are data; per-node executions, calls, tokens and duration are recorded in trial evidence.",
			Options: []Option{
				{Name: "graph", Description: "Graph document with nodes (id, type, inputs, when, config) and output node id. See graph_components in the catalog for the component vocabulary.", Default: ""},
				{Name: "backend", Description: "Model API backend when the graph contains model nodes: ollama (default) or openai (OpenAI-compatible /v1/chat/completions, including llama-server aliases).", Values: []string{"ollama", "openai", "llama-server"}, Default: "ollama"},
				{Name: "endpoint", Description: "Model HTTP endpoint when the graph contains policy.ollama or detector.vlm (default depends on backend: Ollama 11434 or OpenAI-compatible 8080).", Default: "http://127.0.0.1:11434"},
				{Name: "model", Description: "Model name when the graph contains policy.ollama or detector.vlm; defaults to DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL."},
				{Name: "max_tokens", Description: "Per-decision completion token bound (8-4096, default 96).", Default: "96"},
				{Name: "timeout_ms", Description: "Per-decision timeout in milliseconds (default 60000).", Default: "60000"},
				{Name: "temperature", Description: "Model temperature (default 0).", Default: "0"},
				{Name: "seed", Description: "Optional deterministic model seed."},
				{Name: "thinking", Description: "Thinking-model mode: auto, true or false (default auto)."},
				{Name: "max_moves", Description: "Optional page-enforced turn budget for screening long games."},
				{Name: "poll_ms", Description: "Polling interval for oracle state (1-500 ms, default 5).", Default: "5"},
				{Name: "trial_timeout_ms", Description: "Optional per-trial timeout override in milliseconds (100-600000) for slow models or scripts."},
			},
		},
		{
			Kind:        ControllerSimulated,
			Status:      StatusAvailable,
			Description: "Run a declared replay policy closed-loop against a deterministic Go fixture model with no browser or device. The experiment engine still owns seeds, early stopping, budgets, Pareto frontiers and routing, so policies can be screened and optimized offline.",
			Options: []Option{
				{Name: "policy", Description: "Declared replay policy id (defaults to the single policy for the fixture when unambiguous)."},
				{Name: "max_steps", Description: "Decision/step budget per trial (default simulator limit)."},
				{Name: "max_moves", Description: "Fixture turn budget for 2048 or minesweeper."},
			},
		},
		{
			Kind:        ControllerAgentSession,
			Status:      StatusAvailable,
			Description: "Run a declared live device benchmark task through Device Control's bounded agent runtime with the selected planning mode, observation preference, run limits, planner limits, navigation-memory policy or declarative live agent graph. Device tasks require one independently verified terminal assertion and a telemetry metric source; route-bound agent-session runs apply the same typed options and fail closed for unsupported kinds or options.",
			Options: []Option{
				{Name: "planning_mode", Description: "Validated planning route.", Values: []string{routecapture.PlanningModeAutomatic, routecapture.PlanningModeDirect, routecapture.PlanningModeDecision}, Default: routecapture.PlanningModeAutomatic},
				{Name: "observation_preference", Description: "Preferred observation route inside the configured observation policy.", Values: []string{routecapture.ObservationSemanticFirst, routecapture.ObservationImageFirst, routecapture.ObservationSemanticOnly, routecapture.ObservationImageOnly}, Default: routecapture.ObservationSemanticFirst},
				{Name: "max_iterations", Description: "Run iteration ceiling (1-8).", Default: "8"},
				{Name: "max_duration_ms", Description: "Run time ceiling in milliseconds.", Default: "90000"},
				{Name: "planner_timeout_ms", Description: "Per-planner-call timeout override in milliseconds (100-120000); omitted uses the configured planner default.", Default: "30000"},
				{Name: "planner_max_output_tokens", Description: "Per-planner-call output token ceiling (8-4096); omitted uses the configured planner cap.", Default: "256"},
				{Name: "navigation_memory", Description: "Confirmed navigation-memory replay policy: auto (default) or disabled.", Values: []string{routecapture.NavigationMemoryAuto, routecapture.NavigationMemoryDisabled}, Default: routecapture.NavigationMemoryAuto},
				{Name: "graph", Description: "Optional declarative live agent graph document. Requires planning_mode automatic; see live_graph_components in the catalog for the supported node vocabulary. model/provider/backend/endpoint options stay unsupported because ai-gateway owns provider and model selection."},
			},
		},
		{
			Kind:        ControllerExternalCommand,
			Status:      StatusAvailable,
			Description: "Run an operator-configured executable that uses an upstream benchmark adapter (OSWorld, WebArena, MiniWoB++, AndroidWorld, ...). The request is one JSON object on stdin and one typed JSON outcome on stdout; the catalog entry declares adapter_command, or a controller spec may set command/args. Cancellation terminates the adapter process group.",
			Options: []Option{
				{Name: "command", Description: "Adapter executable (overrides benchmark.adapter_command)."},
				{Name: "args", Description: "Adapter arguments when command is set."},
				{Name: "working_dir", Description: "Optional working directory for the adapter."},
				{Name: "env", Description: "Optional extra environment variables."},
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
