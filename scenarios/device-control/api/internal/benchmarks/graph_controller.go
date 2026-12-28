package benchmarks

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/framegraph"
)

// The graph-browser controller composes an agent architecture from declared
// components and runs it against the turn-based playground fixtures. Each node
// is one typed component with named inputs; the engine in internal/agentgraph
// owns ordering, guards and telemetry. No controller branch fixes the topology:
// observation, projection, memory, policy, routing, verification and execution
// can be varied as data and compared through the same experiment engine.

const (
	GraphObserverOracle      = "observer.oracle"
	GraphObserverFrame       = "observer.frame"
	GraphObserverOCR         = "observer.ocr"
	GraphDetectorColor       = "detector.color"
	GraphDetectorBlob        = "detector.blob"
	GraphDetectorGap         = "detector.gap"
	GraphDetectorVLM         = "detector.vlm"
	GraphTrackerLinear       = "tracker.linear"
	GraphTransformerProject  = "transformer.project"
	GraphMemoryRecent        = "memory.recent"
	GraphPolicyHeuristic     = "policy.heuristic"
	GraphPolicyOllama        = "policy.ollama"
	GraphPolicyReactive      = "policy.reactive"
	GraphPolicyTracker       = "policy.tracker"
	GraphPolicyText          = "policy.text"
	GraphPolicyControl       = "policy.control"
	GraphRouterRule          = "router.rule"
	GraphSelectFirst         = "select.first"
	GraphVerifierAction      = "verifier.action"
	GraphExecutorBrowser     = "executor.browser"
	graphBrowserDefaultLimit = 4
)

// GraphComponentInfo makes the composable graph vocabulary queryable so a
// caller can author a topology without reading source. Fields describes the
// component's config schema for schema-generated nested editors; runtime
// validation remains with each handler.
type GraphComponentInfo struct {
	Type        string                 `json:"type"`
	Family      string                 `json:"family"`
	Description string                 `json:"description"`
	Fields      []framegraph.FieldInfo `json:"fields,omitempty"`
}

func frameGraphFields(componentType string) []framegraph.FieldInfo {
	for _, component := range framegraph.Components() {
		if component.Type == componentType {
			return append([]framegraph.FieldInfo(nil), component.Fields...)
		}
	}
	return nil
}

// GraphComponents is the declared component vocabulary of the graph runtime.
func GraphComponents() []GraphComponentInfo {
	return []GraphComponentInfo{
		{Type: GraphObserverOracle, Family: "observation", Description: "Read the fixture's current declared state as the observation map."},
		{Type: GraphObserverFrame, Family: "observation", Description: "Capture the current browser frame as an image observation for frame fixtures (reaction-time, aim-trainer, whack-a-mole, typing-test, chrome-dino, flappy-bird, pong)."},
		{Type: GraphObserverOCR, Family: "perception", Description: "Run local tesseract OCR over a bounded frame ROI, returning normalized text, lines, word boxes and confidence; requires one observer.frame input and optional config roi, language, psm, scale, min_confidence, timeout_ms.", Fields: frameGraphFields(GraphObserverOCR)},
		{Type: GraphDetectorColor, Family: "perception", Description: "Scan declared regions/offsets in a frame for a color predicate and return the first matching center; requires one observer.frame input and config regions/predicate.", Fields: frameGraphFields(GraphDetectorColor)},
		{Type: GraphDetectorBlob, Family: "perception", Description: "Scan a bounded frame ROI for connected color-matching pixel components and return the selected blob centroid/bbox/area (select largest|leftmost|rightmost|topmost|bottommost, default largest); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, select).", Fields: frameGraphFields(GraphDetectorBlob)},
		{Type: GraphDetectorGap, Family: "perception", Description: "Scan vertical columns in a bounded frame ROI for a vertical gap between two color-matching obstacle runs and return the nearest gap ahead (x,y center, gap_top, gap_bottom, gap_height, bbox); requires one observer.frame input and config predicate (optional stride, roi, min_pixels, after_x).", Fields: frameGraphFields(GraphDetectorGap)},
		{Type: GraphDetectorVLM, Family: "perception", Description: "Send a normalized 800x600 frame observation to the configured local vision model (Ollama API or OpenAI-compatible llama-server) and return validated structured detection (mode presence|point, coordinates logical|normalized_1000, optional refine predicate/radius) with bounded JSON retry and inference telemetry; config prompt and optional mode.", Fields: []framegraph.FieldInfo{
			{Name: "prompt", Description: "Required natural-language detection prompt.", Type: framegraph.FieldString, Multiline: true},
			{Name: "mode", Description: "Detection mode: presence or point.", Type: framegraph.FieldEnum, Values: []string{"presence", "point"}, Default: "presence"},
			{Name: "coordinates", Description: "Point coordinate convention: logical or normalized_1000.", Type: framegraph.FieldEnum, Values: []string{"logical", "normalized_1000"}, Default: "logical"},
			framegraph.ColorPredicateField("refine", "Optional color predicate used to refine the returned point."),
			{Name: "refine_radius", Description: "Refinement search radius in logical pixels.", Type: framegraph.FieldNumber},
			{Name: "refine_stride", Description: "Refinement grid stride in pixels.", Type: framegraph.FieldInteger},
			{Name: "refine_min_pixels", Description: "Minimum matching pixels required for refinement.", Type: framegraph.FieldInteger},
		}},
		{Type: GraphTrackerLinear, Family: "tracking", Description: "Track a detector target across ticks with smoothed velocity, jump resets, staleness and bounded look-ahead prediction; requires one detector input and optional config smoothing, horizon_ms, reset_distance, stale_ms.", Fields: frameGraphFields(GraphTrackerLinear)},
		{Type: GraphTransformerProject, Family: "transform", Description: "Project the configured fields from a map observation; requires fields.", Fields: []framegraph.FieldInfo{
			framegraph.StringArrayField("fields", "Array of field names to project from the input map."),
		}},
		{Type: GraphMemoryRecent, Family: "memory", Description: "Return the last N executed actions as history (config max 0-8, default 4).", Fields: []framegraph.FieldInfo{
			{Name: "max", Description: "Recent actions retained (0-8; default 4).", Type: framegraph.FieldInteger, Default: "4"},
		}},
		{Type: GraphPolicyHeuristic, Family: "policy", Description: "Choose a deterministic action and report whether it came from a certain deduction.", Fields: []framegraph.FieldInfo{
			{Name: "state_input", Description: "Optional input node id containing fixture state (defaults to the first input).", Type: framegraph.FieldString},
		}},
		{Type: GraphPolicyOllama, Family: "policy", Description: "Ask a configured local model (Ollama API or OpenAI-compatible llama-server) for one validated JSON action; config prompt_style direct|guided and optional history input.", Fields: []framegraph.FieldInfo{
			{Name: "prompt_style", Description: "Prompt variant: direct or guided.", Type: framegraph.FieldEnum, Values: []string{"direct", "guided"}, Default: "direct"},
			{Name: "state_input", Description: "Optional input node id containing fixture state.", Type: framegraph.FieldString},
			{Name: "history_input", Description: "Optional input node id containing recent action history.", Type: framegraph.FieldString},
		}},
		{Type: GraphPolicyReactive, Family: "policy", Description: "Turn a detector result into a click or wait action; config optional fixed click [x,y] and cooldown_ms.", Fields: frameGraphFields(GraphPolicyReactive)},
		{Type: GraphPolicyTracker, Family: "policy", Description: "Turn a tracker result into a click or wait action using observed or predicted coordinates; config optional target observed|predicted, min_samples and cooldown_ms.", Fields: frameGraphFields(GraphPolicyTracker)},
		{Type: GraphPolicyText, Family: "policy", Description: "Turn an observer.ocr result into a text action after trim/collapse normalization, optionally focusing [x,y] first and bounding max_chars.", Fields: frameGraphFields(GraphPolicyText)},
		{Type: GraphPolicyControl, Family: "policy", Description: "Compare target tracker coordinates (observed or predicted) with actuator tracker coordinates (observed or predicted via actuator) on an axis and emit bounded key actions with deadband, optional max_delta range, directional trigger (both|positive|negative) and cooldown, optionally biasing the target toward a third preview tracker within preview_bias pixels; requires two tracker.linear inputs (target then actuator) plus an optional third preview tracker.", Fields: frameGraphFields(GraphPolicyControl)},
		{Type: GraphRouterRule, Family: "routing", Description: "Select a named route from ordered declarative field conditions with a default.", Fields: []framegraph.FieldInfo{
			{Name: "source", Description: "Optional input node id containing the routing map.", Type: framegraph.FieldString},
			framegraph.RouterRulesField("rules", "Ordered array of {field, op, value, route} conditions."),
			{Name: "default", Description: "Required fallback route name.", Type: framegraph.FieldString},
		}},
		{Type: GraphSelectFirst, Family: "routing", Description: "Select the first non-nil input, optionally requiring a declarative predicate.", Fields: []framegraph.FieldInfo{
			framegraph.ConditionField("predicate", "Optional declarative condition that must pass before selecting."),
		}},
		{Type: GraphVerifierAction, Family: "verification", Description: "Validate and canonicalize a decision against the current fixture observation before execution."},
		{Type: GraphExecutorBrowser, Family: "execution", Description: "Execute a canonical coordinate-free decision through the managed browser and record it as history."},
	}
}

func knownGraphTypes() map[string]bool {
	out := map[string]bool{}
	for _, component := range GraphComponents() {
		out[component.Type] = true
	}
	return out
}

type graphControllerConfig struct {
	Spec      agentgraph.Spec
	UsesModel bool
	Model     ollamaConfig
}

type graphProjectConfig struct {
	Fields []string `json:"fields"`
}

type graphMemoryConfig struct {
	Max *int `json:"max,omitempty"`
}

type graphHeuristicConfig struct {
	StateInput string `json:"state_input,omitempty"`
}

type graphOllamaNodeConfig struct {
	PromptStyle  string `json:"prompt_style,omitempty"`
	StateInput   string `json:"state_input,omitempty"`
	HistoryInput string `json:"history_input,omitempty"`
}

type graphRouteRule struct {
	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
	Route string `json:"route"`
}

type graphRouterConfig struct {
	Source  string           `json:"source,omitempty"`
	Rules   []graphRouteRule `json:"rules,omitempty"`
	Default string           `json:"default"`
}

type graphSelectConfig struct {
	Predicate *agentgraph.Condition `json:"predicate,omitempty"`
}

type graphColorPredicate = framegraph.ColorPredicate
type graphColorRegion = framegraph.ColorRegion
type graphColorDetectorConfig = framegraph.ColorDetectorConfig
type graphReactivePolicyConfig = framegraph.ReactivePolicyConfig
type graphBlobDetectorConfig = framegraph.BlobDetectorConfig
type graphGapDetectorConfig = framegraph.GapDetectorConfig
type graphTrackerConfig = framegraph.TrackerConfig
type graphTrackerPolicyConfig = framegraph.TrackerPolicyConfig
type graphOCRConfig = framegraph.OCRConfig
type graphTextPolicyConfig = framegraph.TextPolicyConfig
type graphControlPolicyConfig = framegraph.ControlPolicyConfig
type graphOCRWord = framegraph.OCRWord

type graphVLMDetectorConfig struct {
	Prompt          string                     `json:"prompt"`
	Mode            string                     `json:"mode,omitempty"`
	Coordinates     string                     `json:"coordinates,omitempty"`
	Refine          *framegraph.ColorPredicate `json:"refine,omitempty"`
	RefineRadius    float64                    `json:"refine_radius,omitempty"`
	RefineStride    int                        `json:"refine_stride,omitempty"`
	RefineMinPixels int                        `json:"refine_min_pixels,omitempty"`
}

func decodeGraphSpec(raw any) (agentgraph.Spec, error) {
	var spec agentgraph.Spec
	if text, ok := raw.(string); ok {
		var document map[string]any
		if err := yaml.Unmarshal([]byte(text), &document); err != nil {
			return spec, fmt.Errorf("parse graph document: %w", err)
		}
		raw = document
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return spec, fmt.Errorf("encode graph specification: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return spec, fmt.Errorf("decode graph specification: %w", err)
	}
	return spec, nil
}

func decodeGraphNodeConfig(node agentgraph.NodeSpec, target any) error {
	return framegraph.DecodeNodeConfig(node, target)
}

func graphMemoryLimit(node agentgraph.NodeSpec) (int, error) {
	var cfg graphMemoryConfig
	if err := decodeGraphNodeConfig(node, &cfg); err != nil {
		return 0, err
	}
	if cfg.Max == nil {
		return graphBrowserDefaultLimit, nil
	}
	if *cfg.Max < 0 || *cfg.Max > 8 {
		return 0, fmt.Errorf("node %q memory max must be between 0 and 8", node.ID)
	}
	return *cfg.Max, nil
}

func validateGraphColorPredicate(predicate graphColorPredicate) error {
	return framegraph.ValidateColorPredicate(predicate)
}

func validGraphLogicalPoint(x, y float64) bool {
	return framegraph.ValidLogicalPoint(x, y)
}

func validateGraphColorDetectorConfig(cfg graphColorDetectorConfig) error {
	return framegraph.ValidateColorDetectorConfig(cfg)
}

func validateGraphReactivePolicyConfig(cfg graphReactivePolicyConfig) error {
	return framegraph.ValidateReactivePolicyConfig(cfg)
}

func validateGraphBlobDetectorConfig(cfg graphBlobDetectorConfig) error {
	return framegraph.ValidateBlobDetectorConfig(cfg)
}

func validateGraphGapDetectorConfig(cfg graphGapDetectorConfig) error {
	return framegraph.ValidateGapDetectorConfig(cfg)
}

func validateGraphTrackerConfig(cfg graphTrackerConfig) error {
	return framegraph.ValidateTrackerConfig(cfg)
}

func validateGraphTrackerPolicyConfig(cfg graphTrackerPolicyConfig) error {
	return framegraph.ValidateTrackerPolicyConfig(cfg)
}

func validateGraphVLMDetectorConfig(cfg graphVLMDetectorConfig) error {
	prompt := strings.TrimSpace(cfg.Prompt)
	if prompt == "" {
		return fmt.Errorf("detector.vlm requires a non-empty prompt")
	}
	if len(prompt) > 2000 {
		return fmt.Errorf("detector.vlm prompt must be at most 2000 characters")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "" && mode != "presence" && mode != "point" {
		return fmt.Errorf("detector.vlm mode must be presence or point")
	}
	coordinates := strings.ToLower(strings.TrimSpace(cfg.Coordinates))
	if coordinates != "" && coordinates != "logical" && coordinates != "normalized_1000" {
		return fmt.Errorf("detector.vlm coordinates must be logical or normalized_1000")
	}
	if cfg.Refine != nil {
		if err := validateGraphColorPredicate(*cfg.Refine); err != nil {
			return fmt.Errorf("detector.vlm refine: %w", err)
		}
		if cfg.RefineRadius != 0 && (math.IsNaN(cfg.RefineRadius) || math.IsInf(cfg.RefineRadius, 0) || cfg.RefineRadius < 16 || cfg.RefineRadius > 300) {
			return fmt.Errorf("detector.vlm refine_radius must be between 16 and 300")
		}
		if cfg.RefineStride != 0 && (cfg.RefineStride < 2 || cfg.RefineStride > 20) {
			return fmt.Errorf("detector.vlm refine_stride must be between 2 and 20")
		}
		if cfg.RefineMinPixels != 0 && (cfg.RefineMinPixels < 1 || cfg.RefineMinPixels > 10000) {
			return fmt.Errorf("detector.vlm refine_min_pixels must be between 1 and 10000")
		}
	}
	return nil
}

func validateGraphOCRConfig(cfg graphOCRConfig) error {
	return framegraph.ValidateOCRConfig(cfg)
}

func validateGraphTextPolicyConfig(cfg graphTextPolicyConfig) error {
	return framegraph.ValidateTextPolicyConfig(cfg)
}

func graphNormalizeFrameKey(raw string) (string, error) {
	return framegraph.NormalizeFrameKey(raw)
}

func validateGraphControlPolicyConfig(cfg graphControlPolicyConfig) error {
	return framegraph.ValidateControlPolicyConfig(cfg)
}

const graphBrowserFixtureSummary = "reaction-time, aim-trainer, whack-a-mole, typing-test, chrome-dino, flappy-bird and pong and turn-based fixtures 2048 and minesweeper"

func graphFrameFixture(fixture string) bool {
	return fixture == "reaction-time" || fixture == "aim-trainer" || fixture == "whack-a-mole" || fixture == "typing-test" || fixture == "chrome-dino" || fixture == "flappy-bird" || fixture == "pong"
}

func validateGraphFixtureCapabilities(spec agentgraph.Spec, fixture string) error {
	frame := graphFrameFixture(fixture)
	typing := fixture == "typing-test"
	control := fixture == "pong" || fixture == "chrome-dino" || fixture == "flappy-bird"
	counts := map[string]int{}
	for _, node := range spec.Nodes {
		counts[node.Type]++
		if frame && typing {
			switch node.Type {
			case GraphObserverFrame, GraphObserverOCR, GraphPolicyText, GraphExecutorBrowser:
			default:
				return fmt.Errorf("typing frame graph fixture %q does not support node type %q; use observer.frame, observer.ocr, policy.text and executor.browser", fixture, node.Type)
			}
		} else if frame && control {
			switch node.Type {
			case GraphObserverFrame, GraphDetectorColor, GraphDetectorBlob, GraphDetectorGap, GraphTrackerLinear, GraphPolicyControl, GraphExecutorBrowser:
			default:
				return fmt.Errorf("control frame graph fixture %q does not support node type %q; use observer.frame, detector.color|detector.blob|detector.gap, tracker.linear, policy.control and executor.browser", fixture, node.Type)
			}
		} else if frame {
			switch node.Type {
			case GraphObserverFrame, GraphDetectorColor, GraphDetectorBlob, GraphDetectorVLM, GraphTrackerLinear, GraphPolicyReactive, GraphPolicyTracker, GraphExecutorBrowser:
			default:
				return fmt.Errorf("frame graph fixture %q does not support node type %q; use observer.frame, detector.color|detector.blob|detector.vlm, tracker.linear, policy.reactive|policy.tracker and executor.browser", fixture, node.Type)
			}
		} else {
			switch node.Type {
			case GraphObserverFrame, GraphObserverOCR, GraphDetectorColor, GraphDetectorBlob, GraphDetectorVLM, GraphTrackerLinear, GraphPolicyReactive, GraphPolicyTracker, GraphPolicyText, GraphPolicyControl:
				return fmt.Errorf("turn-based graph fixture %q does not support frame node type %q", fixture, node.Type)
			}
		}
	}
	if frame && typing {
		for _, required := range []string{GraphObserverFrame, GraphObserverOCR, GraphPolicyText, GraphExecutorBrowser} {
			if counts[required] == 0 {
				return fmt.Errorf("typing frame graph fixture %q requires at least one %s node", fixture, required)
			}
		}
	} else if frame && control {
		if counts[GraphObserverFrame] == 0 {
			return fmt.Errorf("control frame graph fixture %q requires at least one %s node", fixture, GraphObserverFrame)
		}
		if counts[GraphTrackerLinear] < 2 {
			return fmt.Errorf("control frame graph fixture %q requires at least two %s nodes", fixture, GraphTrackerLinear)
		}
		if counts[GraphPolicyControl] == 0 {
			return fmt.Errorf("control frame graph fixture %q requires at least one %s node", fixture, GraphPolicyControl)
		}
		if counts[GraphExecutorBrowser] == 0 {
			return fmt.Errorf("control frame graph fixture %q requires at least one %s node", fixture, GraphExecutorBrowser)
		}
	} else if frame {
		if counts[GraphObserverFrame] == 0 {
			return fmt.Errorf("frame graph fixture %q requires at least one %s node", fixture, GraphObserverFrame)
		}
		if counts[GraphDetectorColor]+counts[GraphDetectorBlob]+counts[GraphDetectorVLM] == 0 {
			return fmt.Errorf("frame graph fixture %q requires at least one detector node", fixture)
		}
		if counts[GraphPolicyReactive]+counts[GraphPolicyTracker] == 0 {
			return fmt.Errorf("frame graph fixture %q requires at least one frame policy node", fixture)
		}
		if counts[GraphExecutorBrowser] == 0 {
			return fmt.Errorf("frame graph fixture %q requires at least one %s node", fixture, GraphExecutorBrowser)
		}
	}
	return nil
}

func validateGraphSpec(spec agentgraph.Spec) (bool, error) {
	if err := agentgraph.Validate(spec, knownGraphTypes()); err != nil {
		return false, err
	}
	usesModel := false
	executors := 0
	policies := 0
	nodeTypes := map[string]string{}
	for _, node := range spec.Nodes {
		nodeTypes[node.ID] = node.Type
	}
	for _, node := range spec.Nodes {
		needsInput := node.Type != GraphObserverOracle && node.Type != GraphObserverFrame && node.Type != GraphMemoryRecent
		if !needsInput && len(node.Inputs) > 0 {
			return false, fmt.Errorf("graph node %q (%s) takes no inputs", node.ID, node.Type)
		}
		if needsInput && len(node.Inputs) == 0 {
			return false, fmt.Errorf("graph node %q (%s) requires at least one input", node.ID, node.Type)
		}
		inputSet := map[string]bool{}
		for _, input := range node.Inputs {
			inputSet[input] = true
		}
		requireInput := func(name, label string) error {
			if name != "" && !inputSet[name] {
				return fmt.Errorf("graph node %q %s %q is not one of its inputs", node.ID, label, name)
			}
			return nil
		}
		switch node.Type {
		case GraphObserverOracle, GraphObserverFrame, GraphVerifierAction, GraphExecutorBrowser:
			if err := decodeGraphNodeConfig(node, &struct{}{}); err != nil {
				return false, err
			}
			if node.Type == GraphVerifierAction || node.Type == GraphExecutorBrowser {
				if len(node.Inputs) != 1 {
					return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
				}
			}
			if node.Type == GraphExecutorBrowser {
				executors++
			}
		case GraphDetectorColor:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphObserverFrame {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverFrame, nodeTypes[node.Inputs[0]])
			}
			var cfg graphColorDetectorConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphColorDetectorConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphDetectorBlob:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphObserverFrame {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverFrame, nodeTypes[node.Inputs[0]])
			}
			var cfg graphBlobDetectorConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphBlobDetectorConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphDetectorGap:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphObserverFrame {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverFrame, nodeTypes[node.Inputs[0]])
			}
			var cfg graphGapDetectorConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphGapDetectorConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphDetectorVLM:
			usesModel = true
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphObserverFrame {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverFrame, nodeTypes[node.Inputs[0]])
			}
			var cfg graphVLMDetectorConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphVLMDetectorConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphObserverOCR:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphObserverFrame {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverFrame, nodeTypes[node.Inputs[0]])
			}
			var cfg graphOCRConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphOCRConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphTrackerLinear:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if inputType := nodeTypes[node.Inputs[0]]; inputType != GraphDetectorColor && inputType != GraphDetectorBlob && inputType != GraphDetectorGap && inputType != GraphDetectorVLM {
				return false, fmt.Errorf("graph node %q (%s) requires a detector input, got %q", node.ID, node.Type, inputType)
			}
			var cfg graphTrackerConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphTrackerConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphPolicyReactive:
			policies++
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if nodeTypes[node.Inputs[0]] != GraphDetectorColor && nodeTypes[node.Inputs[0]] != GraphDetectorBlob && nodeTypes[node.Inputs[0]] != GraphDetectorVLM {
				return false, fmt.Errorf("graph node %q (%s) requires a detector input, got %q", node.ID, node.Type, nodeTypes[node.Inputs[0]])
			}
			var cfg graphReactivePolicyConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphReactivePolicyConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphPolicyTracker:
			policies++
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if inputType := nodeTypes[node.Inputs[0]]; inputType != GraphTrackerLinear {
				return false, fmt.Errorf("graph node %q (%s) requires a %s input, got %q", node.ID, node.Type, GraphTrackerLinear, inputType)
			}
			var cfg graphTrackerPolicyConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphTrackerPolicyConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphPolicyText:
			policies++
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			if inputType := nodeTypes[node.Inputs[0]]; inputType != GraphObserverOCR {
				return false, fmt.Errorf("graph node %q (%s) requires an %s input, got %q", node.ID, node.Type, GraphObserverOCR, inputType)
			}
			var cfg graphTextPolicyConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphTextPolicyConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphPolicyControl:
			policies++
			if len(node.Inputs) < 2 || len(node.Inputs) > 3 {
				return false, fmt.Errorf("graph node %q (%s) requires two or three inputs (target, actuator and optional preview)", node.ID, node.Type)
			}
			for index, input := range node.Inputs {
				if inputType := nodeTypes[input]; inputType != GraphTrackerLinear {
					return false, fmt.Errorf("graph node %q (%s) input %d requires a %s input, got %q", node.ID, node.Type, index+1, GraphTrackerLinear, inputType)
				}
			}
			var cfg graphControlPolicyConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := validateGraphControlPolicyConfig(cfg); err != nil {
				return false, fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case GraphTransformerProject:
			if len(node.Inputs) != 1 {
				return false, fmt.Errorf("graph node %q requires exactly one input", node.ID)
			}
			var cfg graphProjectConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if len(cfg.Fields) == 0 {
				return false, fmt.Errorf("graph node %q requires at least one projected field", node.ID)
			}
			seen := map[string]bool{}
			for _, field := range cfg.Fields {
				if strings.TrimSpace(field) == "" {
					return false, fmt.Errorf("graph node %q has an empty projected field", node.ID)
				}
				if seen[field] {
					return false, fmt.Errorf("graph node %q repeats projected field %q", node.ID, field)
				}
				seen[field] = true
			}
		case GraphMemoryRecent:
			if _, err := graphMemoryLimit(node); err != nil {
				return false, err
			}
		case GraphPolicyHeuristic:
			policies++
			var cfg graphHeuristicConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if err := requireInput(cfg.StateInput, "state_input"); err != nil {
				return false, err
			}
		case GraphPolicyOllama:
			policies++
			usesModel = true
			var cfg graphOllamaNodeConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			style := strings.ToLower(strings.TrimSpace(cfg.PromptStyle))
			if style != "" && style != "direct" && style != "guided" {
				return false, fmt.Errorf("graph node %q prompt_style must be direct or guided", node.ID)
			}
			if err := requireInput(cfg.StateInput, "state_input"); err != nil {
				return false, err
			}
			if err := requireInput(cfg.HistoryInput, "history_input"); err != nil {
				return false, err
			}
		case GraphRouterRule:
			var cfg graphRouterConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if strings.TrimSpace(cfg.Default) == "" {
				return false, fmt.Errorf("graph node %q router requires a default route", node.ID)
			}
			if err := requireInput(cfg.Source, "source"); err != nil {
				return false, err
			}
			for index, rule := range cfg.Rules {
				if strings.TrimSpace(rule.Route) == "" {
					return false, fmt.Errorf("graph node %q rule %d requires a route", node.ID, index+1)
				}
				if err := agentgraph.ValidateCondition(agentgraph.Condition{Field: rule.Field, Op: rule.Op, Value: rule.Value}); err != nil {
					return false, fmt.Errorf("graph node %q rule %d: %w", node.ID, index+1, err)
				}
			}
		case GraphSelectFirst:
			var cfg graphSelectConfig
			if err := decodeGraphNodeConfig(node, &cfg); err != nil {
				return false, err
			}
			if cfg.Predicate != nil {
				if cfg.Predicate.Input != "" {
					return false, fmt.Errorf("graph node %q predicate must not name an input; it is evaluated against each input", node.ID)
				}
				if err := agentgraph.ValidateCondition(*cfg.Predicate); err != nil {
					return false, fmt.Errorf("graph node %q predicate: %w", node.ID, err)
				}
			}
		}
	}
	if policies == 0 {
		return false, fmt.Errorf("graph requires at least one policy node (%s, %s, %s, %s, %s or %s)", GraphPolicyHeuristic, GraphPolicyOllama, GraphPolicyReactive, GraphPolicyTracker, GraphPolicyText, GraphPolicyControl)
	}
	if executors == 0 {
		return false, fmt.Errorf("graph requires at least one %s node", GraphExecutorBrowser)
	}
	return usesModel, nil
}

func resolveGraphConfig(controller ControllerSpec) (graphControllerConfig, error) {
	raw, ok := controller.Options["graph"]
	if !ok || raw == nil {
		return graphControllerConfig{}, fmt.Errorf("graph-browser requires a graph option with nodes and output")
	}
	spec, err := decodeGraphSpec(raw)
	if err != nil {
		return graphControllerConfig{}, err
	}
	usesModel, err := validateGraphSpec(spec)
	if err != nil {
		return graphControllerConfig{}, err
	}
	cfg := graphControllerConfig{Spec: spec, UsesModel: usesModel}
	if usesModel {
		model, err := resolveOllamaConfig(controller)
		if err != nil {
			return graphControllerConfig{}, err
		}
		cfg.Model = model
	}
	return cfg, nil
}

func graphFixtureSupported(fixture string) bool {
	return graphFrameFixture(fixture) || fixture == "2048" || fixture == "minesweeper"
}

// ---- runtime handlers -----------------------------------------------------

type graphDecision struct {
	Action       map[string]any
	Calls        int
	InputTokens  int
	OutputTokens int
}

type graphHost interface {
	ObserveGraph(ctx context.Context) (map[string]any, error)
	History(limit int) []string
	Heuristic(ctx context.Context, observation map[string]any) (map[string]any, bool, error)
	ModelDecision(ctx context.Context, observation map[string]any, history []string, promptStyle string) (graphDecision, error)
	ValidateAction(action map[string]any) (map[string]any, error)
	ExecuteAction(ctx context.Context, action map[string]any) (map[string]any, error)
}

func extractGraphAction(value any) (map[string]any, error) {
	mapped, ok := value.(map[string]any)
	if !ok || mapped == nil {
		return nil, fmt.Errorf("decision must be an object")
	}
	if nested, ok := mapped["action"].(map[string]any); ok {
		return nested, nil
	}
	if _, ok := mapped["action"].(string); ok {
		return mapped, nil
	}
	return nil, fmt.Errorf("decision must carry an action object or action name")
}

func selectGraphObservation(node agentgraph.NodeSpec, inputs map[string]any, preferred, fixture string) (map[string]any, error) {
	if preferred != "" {
		value, ok := inputs[preferred]
		if !ok || value == nil {
			return nil, fmt.Errorf("state_input %q produced no observation", preferred)
		}
		mapped, ok := value.(map[string]any)
		if !ok || mapped == nil {
			return nil, fmt.Errorf("state_input %q must produce an observation map", preferred)
		}
		return mapped, nil
	}
	candidates := make([]map[string]any, 0, len(node.Inputs))
	for _, id := range node.Inputs {
		if mapped, ok := inputs[id].(map[string]any); ok && mapped != nil {
			candidates = append(candidates, mapped)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("node %q requires an observation map input", node.ID)
	}
	key := "grid"
	if fixture == "minesweeper" {
		key = "revealed"
	}
	matches := make([]map[string]any, 0, len(candidates))
	for _, candidate := range candidates {
		if _, ok := candidate[key]; ok {
			matches = append(matches, candidate)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return nil, fmt.Errorf("node %q has multiple observation inputs; set state_input", node.ID)
}

func selectGraphHistory(node agentgraph.NodeSpec, inputs map[string]any, preferred string) ([]string, error) {
	if preferred != "" {
		value, ok := inputs[preferred]
		if !ok {
			return nil, fmt.Errorf("history_input %q produced no value", preferred)
		}
		return stringSliceValue(value)
	}
	for _, id := range node.Inputs {
		if value, ok := inputs[id]; ok {
			if list, isList := value.([]string); isList {
				return append([]string(nil), list...), nil
			}
		}
	}
	return nil, nil
}

func stringSliceValue(value any) ([]string, error) {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("history must contain only strings")
			}
			out = append(out, text)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("history input must be a string list")
	}
}

type graphActionHost interface {
	ValidateAction(map[string]any) (map[string]any, error)
	ExecuteAction(context.Context, map[string]any) (map[string]any, error)
}

func graphActionHandlers(host graphActionHost) map[string]agentgraph.Handler {
	return map[string]agentgraph.Handler{
		GraphVerifierAction: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			value := call.Inputs[call.Node.Inputs[0]]
			action, err := extractGraphAction(value)
			if err != nil {
				return agentgraph.Result{}, err
			}
			canonical, err := host.ValidateAction(action)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: canonical}, nil
		},
		GraphExecutorBrowser: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			value := call.Inputs[call.Node.Inputs[0]]
			action, err := extractGraphAction(value)
			if err != nil {
				return agentgraph.Result{}, err
			}
			summary, err := host.ExecuteAction(ctx, action)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: summary}, nil
		},
	}
}

func graphSampleLogicalPixel(img image.Image, x, y float64) (int, int, int, bool) {
	return framegraph.SampleLogicalPixel(img, x, y)
}

func graphColorPredicateMatches(predicate graphColorPredicate, r, g, b int) bool {
	return framegraph.PredicateMatches(predicate, r, g, b)
}

func graphColorDetect(cfg graphColorDetectorConfig, img image.Image) map[string]any {
	return framegraph.ColorDetect(cfg, img)
}

type graphBlob struct {
	x, y, minX, minY, maxX, maxY float64
	pixels                       int
}

func graphDetectBlobs(cfg graphBlobDetectorConfig, img image.Image) map[string]any {
	return framegraph.DetectBlobs(cfg, img)
}

type graphGapComponent struct {
	minX, maxX, gapTop, gapBottom float64
	columns                       int
}

func graphDetectGap(cfg graphGapDetectorConfig, img image.Image) map[string]any {
	return framegraph.DetectGap(cfg, img)
}

func graphTrackerUpdate(state map[string]any, cfg graphTrackerConfig, detector map[string]any, nowNS int64) map[string]any {
	return framegraph.TrackerUpdate(state, cfg, detector, nowNS)
}

func graphTrackerDecision(call agentgraph.Call, cfg graphTrackerPolicyConfig, tracker map[string]any) agentgraph.Result {
	return framegraph.TrackerDecision(call, cfg, tracker)
}

func graphNumericValue(value any) (float64, bool) {
	return framegraph.NumericValue(value)
}

func graphReactiveDecision(call agentgraph.Call, cfg graphReactivePolicyConfig, detector map[string]any) agentgraph.Result {
	return framegraph.ReactiveDecision(call, cfg, detector)
}

func graphNormalizeFrameForVLM(img image.Image) image.Image {
	bounds := img.Bounds()
	if bounds.Min.X == 0 && bounds.Min.Y == 0 && bounds.Dx() == 800 && bounds.Dy() == 600 {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, 800, 600))
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return dst
	}
	for y := 0; y < 600; y++ {
		sy := bounds.Min.Y + y*bounds.Dy()/600
		for x := 0; x < 800; x++ {
			sx := bounds.Min.X + x*bounds.Dx()/800
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	return dst
}

func graphEncodeFrameBase64(img image.Image) (string, error) {
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: traceJPEGQuality}); err != nil {
		return "", fmt.Errorf("encode VLM frame: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes()), nil
}

func graphVLMDetect(ctx context.Context, run *playgroundRun, model ollamaConfig, cfg graphVLMDetectorConfig, img image.Image) (map[string]any, error) {
	if strings.TrimSpace(model.Model) == "" {
		return nil, fmt.Errorf("detector.vlm requires model configuration on the controller")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = "presence"
	}
	encoded, err := graphEncodeFrameBase64(graphNormalizeFrameForVLM(img))
	if err != nil {
		return nil, err
	}
	coordinates := strings.ToLower(strings.TrimSpace(cfg.Coordinates))
	if coordinates == "" {
		coordinates = "logical"
	}
	systemPrompt := "You are inspecting one 800x600 screenshot. Reply with exactly one JSON object and no prose: {\"found\": true} when the user-described target is present, otherwise {\"found\": false}."
	if mode == "point" {
		if coordinates == "normalized_1000" {
			systemPrompt = "You are inspecting one 800x600 screenshot. Reply with exactly one JSON object and no prose: {\"found\": true, \"x\": center_x, \"y\": center_y} when the user-described target is visible, with x and y as normalized integers from 0 to 1000; otherwise {\"found\": false}."
		} else {
			systemPrompt = "You are inspecting one 800x600 screenshot. Reply with exactly one JSON object and no prose: {\"found\": true, \"x\": center_x, \"y\": center_y} when the user-described target is visible (x in 0..800, y in 0..600), otherwise {\"found\": false}."
		}
	}
	messages := []ollamaMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: strings.TrimSpace(cfg.Prompt) + " Inspect the screenshot and reply with JSON only.", Images: []string{encoded}},
	}
	started := time.Now()
	action, err := run.askModelJSON(ctx, model, messages, func(action map[string]any) error {
		found, ok := action["found"].(bool)
		if !ok {
			return fmt.Errorf("response must contain boolean field \"found\"")
		}
		if !found || mode != "point" {
			return nil
		}
		x, xOK := graphNumericValue(action["x"])
		y, yOK := graphNumericValue(action["y"])
		if !xOK || !yOK || math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
			return fmt.Errorf("found point requires numeric x,y")
		}
		if coordinates == "normalized_1000" {
			if x < 0 || x > 1000 || y < 0 || y > 1000 {
				return fmt.Errorf("found normalized point requires x,y inside 0..1000")
			}
		} else if !validGraphLogicalPoint(x, y) {
			return fmt.Errorf("found point requires numeric x,y inside 800x600")
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("detector.vlm: %w", err)
	}
	found, _ := action["found"].(bool)
	output := map[string]any{
		"found": found, "positive": found, "mode": mode,
		"model": model.Model, "endpoint": model.Endpoint,
		"duration_ms": time.Since(started).Milliseconds(), "source": "vlm",
	}
	if found && mode == "point" {
		x, _ := graphNumericValue(action["x"])
		y, _ := graphNumericValue(action["y"])
		if coordinates == "normalized_1000" {
			rawX, rawY := x, y
			x, y = x*800/1000, y*600/1000
			output["raw_x"], output["raw_y"] = rawX, rawY
		}
		output["coordinates"] = coordinates
		output["x"], output["y"] = x, y
		if cfg.Refine != nil {
			radius := cfg.RefineRadius
			if radius == 0 {
				radius = 80
			}
			stride := cfg.RefineStride
			if stride == 0 {
				stride = 4
			}
			minPixels := cfg.RefineMinPixels
			if minPixels == 0 {
				minPixels = 2
			}
			x0, y0 := math.Max(0, x-radius), math.Max(0, y-radius)
			x1, y1 := math.Min(800, x+radius), math.Min(600, y+radius)
			if x1-x0 >= 2 && y1-y0 >= 2 {
				refined := graphDetectBlobs(graphBlobDetectorConfig{
					Predicate: *cfg.Refine,
					Stride:    stride,
					MinPixels: minPixels,
					ROI:       []float64{x0, y0, x1 - x0, y1 - y0},
				}, img)
				if okFound, _ := refined["found"].(bool); okFound {
					rx, _ := graphNumericValue(refined["x"])
					ry, _ := graphNumericValue(refined["y"])
					output["coarse_x"], output["coarse_y"] = x, y
					output["x"], output["y"] = rx, ry
					output["refined"] = true
					output["refine_delta"] = math.Hypot(rx-x, ry-y)
					output["refine_area"] = refined["area"]
				} else {
					output["refined"] = false
				}
			}
		}
	}
	return output, nil
}

func graphControlDecision(call agentgraph.Call, cfg graphControlPolicyConfig, target, actuator map[string]any, preview ...map[string]any) agentgraph.Result {
	return framegraph.ControlDecision(call, cfg, target, actuator, preview...)
}

func parseTesseractTSVOutput(raw string, minConfidence float64) (string, []string, []graphOCRWord, float64) {
	return framegraph.ParseTesseractTSVOutput(raw, minConfidence)
}

func graphOCRImage(ctx context.Context, cfg graphOCRConfig, img image.Image) (map[string]any, error) {
	return framegraph.OCRImage(ctx, cfg, img)
}

var graphOCRRunner = graphOCRImage

func normalizeGraphOCRText(raw, mode string) string {
	return framegraph.NormalizeOCRText(raw, mode)
}

func graphTextDecision(cfg graphTextPolicyConfig, observation map[string]any) (agentgraph.Result, error) {
	return framegraph.TextDecision(cfg, observation)
}

func graphFrameHandlers(host *graphFrameHost) map[string]agentgraph.Handler {
	handlers := framegraph.Handlers(framegraph.HandlerOptions{
		ObserveFrame: host.ObserveFrame,
		OCR: func(ctx context.Context, cfg framegraph.OCRConfig, img image.Image) (map[string]any, error) {
			return graphOCRRunner(ctx, cfg, img)
		},
	})
	handlers[GraphDetectorVLM] = func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
		var cfg graphVLMDetectorConfig
		if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
			return agentgraph.Result{}, err
		}
		img, err := framegraph.ImageFromValue(call.Inputs[call.Node.Inputs[0]])
		if err != nil {
			return agentgraph.Result{}, err
		}
		callsBefore := host.run.inferenceCalls
		inputBefore := host.run.inputTokens
		outputBefore := host.run.outputTokens
		value, err := graphVLMDetect(ctx, host.run, host.model, cfg, img)
		result := agentgraph.Result{
			Calls:        host.run.inferenceCalls - callsBefore,
			InputTokens:  host.run.inputTokens - inputBefore,
			OutputTokens: host.run.outputTokens - outputBefore,
		}
		if err != nil {
			return result, err
		}
		result.Value = value
		return result, nil
	}
	for name, handler := range graphActionHandlers(host) {
		handlers[name] = handler
	}
	return handlers
}

func graphHandlers(host graphHost, fixture string) map[string]agentgraph.Handler {
	handlers := map[string]agentgraph.Handler{
		GraphObserverOracle: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			state, err := host.ObserveGraph(ctx)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: state}, nil
		},
		GraphTransformerProject: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg graphProjectConfig
			if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			value, ok := call.Inputs[call.Node.Inputs[0]]
			if !ok || value == nil {
				return agentgraph.Result{}, fmt.Errorf("project input %q produced no value", call.Node.Inputs[0])
			}
			mapped, ok := value.(map[string]any)
			if !ok {
				return agentgraph.Result{}, fmt.Errorf("project input must be a map observation")
			}
			projected := make(map[string]any, len(cfg.Fields))
			for _, field := range cfg.Fields {
				item, present := mapped[field]
				if !present {
					return agentgraph.Result{}, fmt.Errorf("observation has no field %q to project", field)
				}
				projected[field] = item
			}
			return agentgraph.Result{Value: projected}, nil
		},
		GraphMemoryRecent: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			limit, err := graphMemoryLimit(call.Node)
			if err != nil {
				return agentgraph.Result{}, err
			}
			history := host.History(limit)
			if history == nil {
				history = []string{}
			}
			return agentgraph.Result{Value: history}, nil
		},
		GraphPolicyHeuristic: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg graphHeuristicConfig
			if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			observation, err := selectGraphObservation(call.Node, call.Inputs, cfg.StateInput, fixture)
			if err != nil {
				return agentgraph.Result{}, err
			}
			action, confident, err := host.Heuristic(ctx, observation)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{Value: map[string]any{
				"action": action, "source": "heuristic", "confident": confident,
			}}, nil
		},
		GraphPolicyOllama: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg graphOllamaNodeConfig
			if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			observation, err := selectGraphObservation(call.Node, call.Inputs, cfg.StateInput, fixture)
			if err != nil {
				return agentgraph.Result{}, err
			}
			history, err := selectGraphHistory(call.Node, call.Inputs, cfg.HistoryInput)
			if err != nil {
				return agentgraph.Result{}, err
			}
			decision, err := host.ModelDecision(ctx, observation, history, cfg.PromptStyle)
			if err != nil {
				return agentgraph.Result{}, err
			}
			return agentgraph.Result{
				Value: map[string]any{
					"action": decision.Action, "source": "ollama", "confident": true,
				},
				Calls: decision.Calls, InputTokens: decision.InputTokens, OutputTokens: decision.OutputTokens,
			}, nil
		},
		GraphRouterRule: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg graphRouterConfig
			if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			source := cfg.Source
			if source == "" {
				source = call.Node.Inputs[0]
			}
			value := call.Inputs[source]
			if value == nil {
				return agentgraph.Result{Value: cfg.Default}, nil
			}
			for _, rule := range cfg.Rules {
				matched, err := agentgraph.Match(agentgraph.Condition{Field: rule.Field, Op: rule.Op, Value: rule.Value}, value)
				if err != nil {
					return agentgraph.Result{}, err
				}
				if matched {
					return agentgraph.Result{Value: rule.Route}, nil
				}
			}
			return agentgraph.Result{Value: cfg.Default}, nil
		},
		GraphSelectFirst: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg graphSelectConfig
			if err := decodeGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			for _, id := range call.Node.Inputs {
				value := call.Inputs[id]
				if value == nil {
					continue
				}
				if cfg.Predicate == nil {
					return agentgraph.Result{Value: value}, nil
				}
				matched, err := agentgraph.Match(*cfg.Predicate, value)
				if err != nil {
					return agentgraph.Result{}, err
				}
				if matched {
					return agentgraph.Result{Value: value}, nil
				}
			}
			return agentgraph.Result{}, fmt.Errorf("node %q found no input matching its predicate", call.Node.ID)
		},
	}
	for name, handler := range graphActionHandlers(host) {
		handlers[name] = handler
	}
	return handlers
}

// ---- browser-backed host --------------------------------------------------

type graphBrowserHost struct {
	run             *playgroundRun
	fixture         string
	model           ollamaConfig
	state           PlaygroundState
	hasState        bool
	lastObservation map[string]any
	advanced        bool
	done            bool
	lastAction      map[string]any
}

func (h *graphBrowserHost) setState(state PlaygroundState) {
	h.state = state
	h.hasState = true
	h.done = state.Phase == "done"
	h.advanced = false
}

func (h *graphBrowserHost) ObserveGraph(context.Context) (map[string]any, error) {
	if !h.hasState {
		return nil, fmt.Errorf("no fixture state is available")
	}
	data := stateData(h.state)
	observed := make(map[string]any, len(data))
	for key, value := range data {
		observed[key] = value
	}
	h.lastObservation = observed
	return observed, nil
}

func (h *graphBrowserHost) history(limit int) []string {
	return h.run.recentActions(limit)
}

func (h *graphBrowserHost) currentObservation() (map[string]any, error) {
	if h.lastObservation == nil {
		return nil, fmt.Errorf("no observation has been taken")
	}
	return h.lastObservation, nil
}

func (h *graphBrowserHost) History(limit int) []string { return h.history(limit) }

func (h *graphBrowserHost) Heuristic(_ context.Context, observation map[string]any) (map[string]any, bool, error) {
	switch h.fixture {
	case "2048":
		grid, ok := parseGrid2048(observation["grid"])
		if !ok {
			return nil, false, fmt.Errorf("2048 observation has an invalid grid")
		}
		direction := choose2048Move(grid)
		if direction == "" {
			return nil, false, fmt.Errorf("2048 has no legal move in an active game")
		}
		return map[string]any{"action": strings.ToLower(strings.TrimPrefix(direction, "Arrow"))}, true, nil
	case "minesweeper":
		revealed, ok := parseMineGrid(observation["revealed"])
		if !ok {
			return nil, false, fmt.Errorf("minesweeper observation has an invalid revealed grid")
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(observation["flagged"], rows, cols)
		if !ok {
			flagged = make([][]bool, rows)
			for index := range flagged {
				flagged[index] = make([]bool, cols)
			}
		}
		move, certain, ok := chooseMinesweeperMoveWithConfidence(revealed, flagged)
		if !ok {
			return nil, false, fmt.Errorf("minesweeper has no legal move in an active game")
		}
		name := "reveal"
		if move.flag {
			name = "flag"
		}
		return map[string]any{"action": name, "row": move.r, "col": move.c}, certain, nil
	default:
		return nil, false, fmt.Errorf("heuristic policy does not support fixture %q", h.fixture)
	}
}

func (h *graphBrowserHost) ModelDecision(ctx context.Context, observation map[string]any, history []string, promptStyle string) (graphDecision, error) {
	style := strings.ToLower(strings.TrimSpace(promptStyle))
	if style == "" {
		style = "direct"
	}
	beforeCalls, beforeInput, beforeOutput := h.run.inferenceCalls, h.run.inputTokens, h.run.outputTokens
	delta := func() (int, int, int) {
		return h.run.inferenceCalls - beforeCalls, h.run.inputTokens - beforeInput, h.run.outputTokens - beforeOutput
	}
	switch h.fixture {
	case "2048":
		grid, ok := parseGrid2048(observation["grid"])
		if !ok {
			return graphDecision{}, fmt.Errorf("2048 observation has an invalid grid")
		}
		legal := legal2048Actions(grid)
		if len(legal) == 0 {
			return graphDecision{}, fmt.Errorf("2048 has no legal move in an active game")
		}
		choice, err := h.run.askModelAction(ctx, h.model, model2048Messages(grid, legal, style, history), func(action map[string]any) (string, error) {
			name, _ := action["action"].(string)
			name = strings.ToLower(strings.TrimSpace(name))
			if containsString(legal, name) {
				return name, nil
			}
			return "", fmt.Errorf("action %q is not in legal actions %v", name, legal)
		})
		if err != nil {
			return graphDecision{}, err
		}
		calls, input, output := delta()
		return graphDecision{Action: map[string]any{"action": choice}, Calls: calls, InputTokens: input, OutputTokens: output}, nil
	case "minesweeper":
		revealed, ok := parseMineGrid(observation["revealed"])
		if !ok {
			return graphDecision{}, fmt.Errorf("minesweeper observation has an invalid revealed grid")
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(observation["flagged"], rows, cols)
		if !ok {
			return graphDecision{}, fmt.Errorf("minesweeper observation has an invalid flagged grid")
		}
		messages := modelMinesweeperMessages(revealed, flagged, int(dataFloat(observation, "safe_revealed")), int(dataFloat(observation, "safe_total")), style, history)
		choice, err := h.run.askModelAction(ctx, h.model, messages, func(action map[string]any) (string, error) {
			parsed, err := validateMineAction(action, revealed, flagged)
			if err != nil {
				return "", err
			}
			encoded, _ := json.Marshal(map[string]any{"action": parsed.Action, "row": parsed.Row, "col": parsed.Col})
			return string(encoded), nil
		})
		if err != nil {
			return graphDecision{}, err
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(choice), &parsed); err != nil {
			return graphDecision{}, fmt.Errorf("decode validated mine action: %w", err)
		}
		move, err := validateMineAction(parsed, revealed, flagged)
		if err != nil {
			return graphDecision{}, err
		}
		calls, input, output := delta()
		return graphDecision{
			Action: map[string]any{"action": move.Action, "row": move.Row, "col": move.Col},
			Calls:  calls, InputTokens: input, OutputTokens: output,
		}, nil
	default:
		return graphDecision{}, fmt.Errorf("model policy does not support fixture %q", h.fixture)
	}
}

func (h *graphBrowserHost) ValidateAction(action map[string]any) (map[string]any, error) {
	observation, err := h.currentObservation()
	if err != nil {
		return nil, err
	}
	switch h.fixture {
	case "2048":
		grid, ok := parseGrid2048(observation["grid"])
		if !ok {
			return nil, fmt.Errorf("verifier requires a 2048 observation grid")
		}
		legal := legal2048Actions(grid)
		name, _ := action["action"].(string)
		name = strings.ToLower(strings.TrimSpace(name))
		if !containsString(legal, name) {
			return nil, fmt.Errorf("2048 action %q is not legal %v", name, legal)
		}
		return map[string]any{"action": name}, nil
	case "minesweeper":
		revealed, ok := parseMineGrid(observation["revealed"])
		if !ok {
			return nil, fmt.Errorf("verifier requires a minesweeper observation grid")
		}
		rows, cols := len(revealed), len(revealed[0])
		flagged, ok := parseBoolGrid(observation["flagged"], rows, cols)
		if !ok {
			return nil, fmt.Errorf("verifier requires a minesweeper flagged grid")
		}
		parsed, err := validateMineAction(action, revealed, flagged)
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": parsed.Action, "row": parsed.Row, "col": parsed.Col}, nil
	default:
		return nil, fmt.Errorf("verifier does not support fixture %q", h.fixture)
	}
}

func (h *graphBrowserHost) ExecuteAction(ctx context.Context, action map[string]any) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch h.fixture {
	case "2048":
		name, _ := action["action"].(string)
		keys := map[string]string{"left": "ArrowLeft", "right": "ArrowRight", "up": "ArrowUp", "down": "ArrowDown"}
		key, ok := keys[name]
		if !ok {
			return nil, fmt.Errorf("2048 action %q has no key mapping", name)
		}
		h.lastAction = map[string]any{"action": name}
		if err := h.run.pressKey(key); err != nil {
			return nil, fmt.Errorf("2048 key: %w", err)
		}
		h.run.rememberAction(name)
		time.Sleep(h.run.pollInterval())
		return map[string]any{"executed": true, "fixture": "2048", "action": name}, nil
	case "minesweeper":
		if !h.hasState {
			return nil, fmt.Errorf("no fixture state is available")
		}
		name, _ := action["action"].(string)
		row, okRow := actionInteger(action["row"])
		col, okCol := actionInteger(action["col"])
		if !okRow || !okCol {
			return nil, fmt.Errorf("minesweeper action requires integer row and col")
		}
		h.lastAction = map[string]any{"action": name, "row": row, "col": col}
		data := stateData(h.state)
		baseSequence := h.state.Sequence
		targetFlagMode := name != "reveal"
		if targetFlagMode != dataBool(data, "flag_mode") {
			if err := h.run.pressKey("f"); err != nil {
				return nil, fmt.Errorf("minesweeper flag toggle: %w", err)
			}
			time.Sleep(h.run.pollInterval())
			toggled, err := h.run.nextState(baseSequence)
			if err != nil {
				return nil, err
			}
			baseSequence = toggled.Sequence
			h.setState(toggled)
			if h.done {
				return map[string]any{"executed": true, "fixture": "minesweeper", "done": true}, nil
			}
			data = stateData(toggled)
		}
		cellSize := dataFloat(data, "cell_size")
		originX := dataFloat(data, "origin_x")
		originY := dataFloat(data, "origin_y")
		x := originX + (float64(col)+0.5)*cellSize
		y := originY + (float64(row)+0.5)*cellSize
		if err := h.run.click(x, y); err != nil {
			return nil, fmt.Errorf("minesweeper click: %w", err)
		}
		h.run.rememberAction(fmt.Sprintf("%s(%d,%d)", name, row, col))
		clicked, err := h.run.nextState(baseSequence)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		previous := h.state.Sequence
		h.setState(clicked)
		if !h.done && clicked.Sequence > previous {
			h.advanced = true
		}
		if h.done {
			return map[string]any{"executed": true, "fixture": "minesweeper", "done": true}, nil
		}
		return map[string]any{"executed": true, "fixture": "minesweeper"}, nil
	default:
		return nil, fmt.Errorf("executor does not support fixture %q", h.fixture)
	}
}

type graphFrameHost struct {
	run     *playgroundRun
	fixture string
	model   ollamaConfig
}

func (h *graphFrameHost) ObserveFrame(ctx context.Context) (agentgraph.Result, error) {
	img, err := h.run.session.Frame(ctx)
	if err != nil {
		return agentgraph.Result{}, fmt.Errorf("capture benchmark frame: %w", err)
	}
	*h.run.observations++
	bounds := img.Bounds()
	return agentgraph.Result{Value: map[string]any{
		"image": img, "width": bounds.Dx(), "height": bounds.Dy(), "fixture": h.fixture,
	}}, nil
}

func (h *graphFrameHost) ValidateAction(action map[string]any) (map[string]any, error) {
	parsed, err := framegraph.ParseAction(action)
	if err != nil {
		return nil, err
	}
	return parsed.Map(), nil
}

func (h *graphFrameHost) ExecuteAction(ctx context.Context, action map[string]any) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	canonical, err := h.ValidateAction(action)
	if err != nil {
		return nil, err
	}
	if canonical["action"] == "wait" {
		return map[string]any{"executed": false, "fixture": h.fixture, "action": "wait"}, nil
	}
	if canonical["action"] == "key" {
		key, _ := canonical["key"].(string)
		*h.run.actions++
		if err := h.run.session.Key(ctx, key); err != nil {
			return nil, fmt.Errorf("%s key %s: %w", h.fixture, key, err)
		}
		return map[string]any{"executed": true, "fixture": h.fixture, "action": "key", "key": key}, nil
	}
	if canonical["action"] == "text" {
		text, _ := canonical["text"].(string)
		focus, _ := canonical["focus"].([]float64)
		if len(focus) == 2 {
			if err := h.run.click(focus[0], focus[1]); err != nil {
				return nil, fmt.Errorf("%s focus click: %w", h.fixture, err)
			}
		}
		*h.run.actions++
		if err := h.run.session.Text(ctx, text); err != nil {
			return nil, fmt.Errorf("%s text: %w", h.fixture, err)
		}
		summary := map[string]any{
			"executed": true, "fixture": h.fixture, "action": "text", "chars": len([]rune(text)),
		}
		if len(focus) == 2 {
			summary["focus"] = focus
		}
		return summary, nil
	}
	x, _ := graphNumericValue(canonical["x"])
	y, _ := graphNumericValue(canonical["y"])
	if err := h.run.click(x, y); err != nil {
		return nil, fmt.Errorf("%s click: %w", h.fixture, err)
	}
	return map[string]any{"executed": true, "fixture": h.fixture, "action": "click", "x": x, "y": y}, nil
}

func (r *playgroundRun) graphBrowser(ctx context.Context, cfg graphControllerConfig) error {
	if !graphFixtureSupported(r.benchmark.Fixture) {
		return fmt.Errorf("graph-browser supports %s, not %q", graphBrowserFixtureSummary, r.benchmark.Fixture)
	}
	if err := validateGraphFixtureCapabilities(cfg.Spec, r.benchmark.Fixture); err != nil {
		return err
	}
	if graphFrameFixture(r.benchmark.Fixture) {
		host := &graphFrameHost{run: r, fixture: r.benchmark.Fixture, model: cfg.Model}
		engine, err := agentgraph.New(cfg.Spec, graphFrameHandlers(host))
		if err != nil {
			return err
		}
		r.graphUsedModel = cfg.UsesModel
		if cfg.UsesModel {
			r.graphModel = cfg.Model.Model
		}
		playErr := r.runGraphFrame(ctx, engine, host)
		summary := engine.Summary()
		r.graphSummary = &summary
		return playErr
	}
	host := &graphBrowserHost{run: r, fixture: r.benchmark.Fixture, model: cfg.Model}
	engine, err := agentgraph.New(cfg.Spec, graphHandlers(host, r.benchmark.Fixture))
	if err != nil {
		return err
	}
	r.graphUsedModel = cfg.UsesModel
	if cfg.UsesModel {
		r.graphModel = cfg.Model.Model
	}
	var playErr error
	switch r.benchmark.Fixture {
	case "2048":
		playErr = r.runGraph2048(ctx, engine, host)
	case "minesweeper":
		playErr = r.runGraphMinesweeper(ctx, engine, host)
	default:
		playErr = fmt.Errorf("graph-browser does not support fixture %q", r.benchmark.Fixture)
	}
	summary := engine.Summary()
	r.graphSummary = &summary
	return playErr
}

func (r *playgroundRun) runGraphFrame(ctx context.Context, engine *agentgraph.Engine, host *graphFrameHost) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.resultReady() {
			return nil
		}
		if _, err := engine.Tick(ctx); err != nil {
			return err
		}
		if r.resultReady() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pollInterval()):
		}
	}
}

func (r *playgroundRun) runGraph2048(ctx context.Context, engine *agentgraph.Engine, host *graphBrowserHost) error {
	lastMoves := -1
	for {
		if r.resultReady() {
			return nil
		}
		state, err := r.waitForState(func(state PlaygroundState) bool {
			return state.Phase == "done" || (state.Phase == "active" && int(dataFloat(stateData(state), "moves")) != lastMoves)
		})
		if err != nil {
			return err
		}
		if state.Phase == "done" {
			return nil
		}
		lastMoves = int(dataFloat(stateData(state), "moves"))
		observedData := stateData(state)
		host.setState(state)
		if _, err := engine.Tick(ctx); err != nil {
			return err
		}
		if host.lastAction != nil {
			if r.trace != nil {
				r.trace.addState(observedData, host.lastAction)
			}
			host.lastAction = nil
		}
		if r.resultReady() {
			return nil
		}
	}
}

func (r *playgroundRun) runGraphMinesweeper(ctx context.Context, engine *agentgraph.Engine, host *graphBrowserHost) error {
	lastSequence := -1
	var pending *PlaygroundState
	for {
		if r.resultReady() {
			return nil
		}
		var state PlaygroundState
		if pending != nil {
			state = *pending
			pending = nil
		} else {
			var err error
			state, err = r.waitForState(func(state PlaygroundState) bool {
				return state.Phase == "done" || (state.Phase == "active" && state.Sequence > lastSequence)
			})
			if err != nil {
				return err
			}
		}
		if state.Phase == "done" {
			return nil
		}
		lastSequence = state.Sequence
		observedData := stateData(state)
		host.setState(state)
		if _, err := engine.Tick(ctx); err != nil {
			return err
		}
		if host.lastAction != nil {
			if r.trace != nil {
				r.trace.addState(observedData, host.lastAction)
			}
			host.lastAction = nil
		}
		if host.done || r.resultReady() {
			return nil
		}
		if host.advanced {
			advanced := host.state
			host.advanced = false
			pending = &advanced
		}
	}
}
