package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/agentgraph"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/framegraph"
)

// Live agent graphs compose the bounded control loop's planning stage from
// declarative components. The control loop still owns observation capture,
// policy/confirmation checks, action execution and independent outcome
// verification; graph nodes only propose and validate one typed plan per
// iteration. This keeps topology freely configurable without weakening safety.
const (
	LiveGraphObserverWorld      = "observer.world"
	LiveGraphObserverSemantics  = "observer.semantics"
	LiveGraphMemoryRecent       = "memory.recent"
	LiveGraphTransformerProject = "transformer.project"
	LiveGraphPolicySemantic     = "policy.semantic"
	LiveGraphPolicyRules        = "policy.rules"
	LiveGraphPolicyGateway      = "policy.gateway"
	LiveGraphRouterRule         = "router.rule"
	LiveGraphSelectFirst        = "select.first"
	LiveGraphVerifierAction     = "verifier.action"
	LiveGraphBridgePlan         = "bridge.plan"
	LiveGraphDetectorVisual     = "detector.visual"

	LiveGraphObserverFrame  = framegraph.ObserverFrame
	LiveGraphObserverOCR    = framegraph.ObserverOCR
	LiveGraphDetectorColor  = framegraph.DetectorColor
	LiveGraphDetectorBlob   = framegraph.DetectorBlob
	LiveGraphDetectorGap    = framegraph.DetectorGap
	LiveGraphTrackerLinear  = framegraph.TrackerLinear
	LiveGraphPolicyReactive = framegraph.PolicyReactive
	LiveGraphPolicyTracker  = framegraph.PolicyTracker
	LiveGraphPolicyControl  = framegraph.PolicyControl
	LiveGraphPolicyText     = framegraph.PolicyText

	liveGraphMaxBytes = 64 * 1024
	liveGraphMaxNodes = 32
)

type LiveAgentGraphComponentInfo struct {
	Type        string                 `json:"type"`
	Family      string                 `json:"family"`
	Description string                 `json:"description"`
	Fields      []framegraph.FieldInfo `json:"fields,omitempty"`
}

func liveFrameGraphFields(componentType string) []framegraph.FieldInfo {
	for _, component := range framegraph.Components() {
		if component.Type == componentType {
			return append([]framegraph.FieldInfo(nil), component.Fields...)
		}
	}
	return nil
}

// LiveAgentGraphComponents is the declared component vocabulary for live agent
// session graphs.
func LiveAgentGraphComponents() []LiveAgentGraphComponentInfo {
	out := []LiveAgentGraphComponentInfo{
		{Type: LiveGraphObserverWorld, Family: "observation", Description: "Expose the current bounded AgentWorld summary (goal, step_kinds, state, steering, history length, frame/semantics availability). Takes no inputs."},
		{Type: LiveGraphObserverSemantics, Family: "observation", Description: "Project the current semantic snapshot into available, truncated, labels, selected, focused and typed controls. Requires one observer.world input."},
		{Type: LiveGraphMemoryRecent, Family: "memory", Description: "Return recent executed action history summaries. Config max 0-8 (default 4). Takes no inputs.", Fields: []framegraph.FieldInfo{
			{Name: "max", Description: "Recent actions retained (0-8; default 4).", Type: framegraph.FieldInteger, Default: "4"},
		}},
		{Type: LiveGraphTransformerProject, Family: "transform", Description: "Project selected fields from a map observation. Requires one input and config fields.", Fields: []framegraph.FieldInfo{
			framegraph.StringArrayField("fields", "Array of field names to project from the input map."),
		}},
		{Type: LiveGraphPolicySemantic, Family: "policy", Description: "Select one visible actionable control either by exact config target or a safe navigation goal phrase (config target or from_goal=true). Requires one observer.semantics input.", Fields: []framegraph.FieldInfo{
			{Name: "target", Description: "Exact visible control label to activate.", Type: framegraph.FieldString},
			{Name: "from_goal", Description: "Derive the target from the session goal instead of an explicit label.", Type: framegraph.FieldBoolean, Default: "false"},
		}},
		{Type: LiveGraphPolicyRules, Family: "policy", Description: "Evaluate ordered declarative rules over an observation map and return the first matching plan or an optional default plan. Requires input(s), config rules with when+plan, optional source and default.", Fields: []framegraph.FieldInfo{
			{Name: "source", Description: "Optional input node id containing the observation map.", Type: framegraph.FieldString},
			{Name: "rules", Description: "Ordered array of {when, plan} rules.", Type: framegraph.FieldArray, Item: &framegraph.FieldInfo{
				Description: "Rule with an optional condition and plan.", Type: framegraph.FieldObject, Fields: []framegraph.FieldInfo{
					framegraph.ConditionField("when", "Optional condition over the observation map."),
					{Name: "plan", Description: "Plan map returned when the condition matches.", Type: framegraph.FieldJSON, Multiline: true},
				},
			}},
			{Name: "default", Description: "Optional default plan object.", Type: framegraph.FieldJSON, Multiline: true},
		}},
		{Type: LiveGraphPolicyGateway, Family: "policy", Description: "Ask the service's configured bounded agent planner (ai-gateway owns provider/model selection) for one validated plan. Requires one observer.world input; at most one gateway node per graph."},
		{Type: LiveGraphRouterRule, Family: "routing", Description: "Select a named route from ordered declarative field conditions with a required default.", Fields: []framegraph.FieldInfo{
			{Name: "source", Description: "Optional input node id containing the routing map.", Type: framegraph.FieldString},
			framegraph.RouterRulesField("rules", "Ordered array of {field, op, value, route} conditions."),
			{Name: "default", Description: "Required fallback route name.", Type: framegraph.FieldString},
		}},
		{Type: LiveGraphSelectFirst, Family: "routing", Description: "Select the first non-nil input, optionally requiring a declarative predicate (for example confident=true).", Fields: []framegraph.FieldInfo{
			framegraph.ConditionField("predicate", "Optional declarative condition that must pass before selecting."),
		}},
		{Type: LiveGraphVerifierAction, Family: "verification", Description: "Extract and validate a candidate plan against the current world's declared step kinds before the control loop can accept it."},
		{Type: LiveGraphBridgePlan, Family: "adapter", Description: "Convert one shared frame-policy action map into a typed AgentPlan envelope (click -> normalized tap point, key with optional platform key_map, text, or wait as confident=false). A text action carrying focus [x,y] is staged as a tap on the next tick, then the text once the same focus is observed again; the control loop still owns policy, lease, execution and verification.", Fields: []framegraph.FieldInfo{
			{Name: "key_map", Description: "Optional map of logical key names to platform key names (max 8 entries).", Type: framegraph.FieldMap, Item: &framegraph.FieldInfo{Description: "Platform key name.", Type: framegraph.FieldString}},
		}},
		{Type: LiveGraphDetectorVisual, Family: "perception", Description: "Ground a natural-language target on the current live frame with the configured visual resolver (ai-gateway locate.visual role, provider/model gateway-owned) and return logical x/y, bbox, normalized bounds, confidence and provider/model; requires one observer.frame input and config target or from_goal=true plus optional confidence_threshold (0..1, default 0.70).", Fields: []framegraph.FieldInfo{
			{Name: "target", Description: "Natural-language target to locate on the live frame.", Type: framegraph.FieldString},
			{Name: "from_goal", Description: "Derive the visual target from the session goal.", Type: framegraph.FieldBoolean, Default: "false"},
			{Name: "confidence_threshold", Description: "Minimum visual grounding confidence (0-1; default 0.70).", Type: framegraph.FieldNumber, Default: "0.70"},
		}},
	}
	for _, component := range framegraph.Components() {
		out = append(out, LiveAgentGraphComponentInfo{Type: component.Type, Family: component.Family, Description: component.Description, Fields: append([]framegraph.FieldInfo(nil), component.Fields...)})
	}
	return out
}

func liveGraphKnownTypes() map[string]bool {
	out := map[string]bool{}
	for _, component := range LiveAgentGraphComponents() {
		out[component.Type] = true
	}
	return out
}

func liveGraphPlanProducer(nodeType string) bool {
	switch nodeType {
	case LiveGraphPolicySemantic, LiveGraphPolicyRules, LiveGraphPolicyGateway, LiveGraphSelectFirst, LiveGraphBridgePlan:
		return true
	}
	return false
}

func liveGraphNodeConfig(node agentgraph.NodeSpec, target any) error {
	config := node.Config
	if config == nil {
		config = map[string]any{}
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("node %q config: %w", node.ID, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("node %q config: %w", node.ID, err)
	}
	return nil
}

func liveGraphEmptyConfig(node agentgraph.NodeSpec) error {
	return liveGraphNodeConfig(node, &struct{}{})
}

type liveGraphProjectConfig struct {
	Fields []string `json:"fields"`
}

type liveGraphMemoryConfig struct {
	Max *int `json:"max,omitempty"`
}

type liveGraphSemanticPolicyConfig struct {
	Target   string `json:"target,omitempty"`
	FromGoal bool   `json:"from_goal,omitempty"`
}

type liveGraphPolicyRule struct {
	When *agentgraph.Condition `json:"when,omitempty"`
	Plan map[string]any        `json:"plan"`
}

type liveGraphRulesPolicyConfig struct {
	Source  string                `json:"source,omitempty"`
	Rules   []liveGraphPolicyRule `json:"rules,omitempty"`
	Default map[string]any        `json:"default,omitempty"`
}

type liveGraphRouterRule struct {
	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
	Route string `json:"route"`
}

type liveGraphRouterConfig struct {
	Source  string                `json:"source,omitempty"`
	Rules   []liveGraphRouterRule `json:"rules,omitempty"`
	Default string                `json:"default"`
}

type liveGraphSelectConfig struct {
	Predicate *agentgraph.Condition `json:"predicate,omitempty"`
}

type liveGraphBridgeConfig struct {
	KeyMap map[string]string `json:"key_map,omitempty"`
}

func validateLiveGraphBridgeConfig(node agentgraph.NodeSpec) error {
	var cfg liveGraphBridgeConfig
	if err := liveGraphNodeConfig(node, &cfg); err != nil {
		return err
	}
	if len(cfg.KeyMap) > 8 {
		return fmt.Errorf("graph node %q bridge.plan key_map has %d entries; the bound is 8", node.ID, len(cfg.KeyMap))
	}
	seen := map[string]bool{}
	for rawKey, value := range cfg.KeyMap {
		normalized, err := framegraph.NormalizeFrameKey(rawKey)
		if err != nil {
			return fmt.Errorf("graph node %q bridge.plan key_map: %w", node.ID, err)
		}
		if seen[normalized] {
			return fmt.Errorf("graph node %q bridge.plan key_map repeats %s", node.ID, normalized)
		}
		seen[normalized] = true
		mapped := strings.TrimSpace(value)
		if mapped == "" || len(mapped) > 64 || strings.ContainsAny(mapped, " \t\r\n") {
			return fmt.Errorf("graph node %q bridge.plan key_map[%q] must be a non-empty key name without whitespace", node.ID, rawKey)
		}
	}
	return nil
}

type liveGraphVisualDetectorConfig struct {
	Target              string  `json:"target,omitempty"`
	FromGoal            bool    `json:"from_goal,omitempty"`
	ConfidenceThreshold float64 `json:"confidence_threshold,omitempty"`
}

func validateLiveGraphVisualDetectorConfig(node agentgraph.NodeSpec) (liveGraphVisualDetectorConfig, error) {
	var cfg liveGraphVisualDetectorConfig
	if err := liveGraphNodeConfig(node, &cfg); err != nil {
		return cfg, err
	}
	cfg.Target = strings.TrimSpace(cfg.Target)
	if cfg.Target == "" && !cfg.FromGoal {
		return cfg, fmt.Errorf("graph node %q detector.visual requires target or from_goal=true", node.ID)
	}
	if cfg.Target != "" && cfg.FromGoal {
		return cfg, fmt.Errorf("graph node %q detector.visual must use target or from_goal, not both", node.ID)
	}
	if len(cfg.Target) > 256 {
		return cfg, fmt.Errorf("graph node %q detector.visual target exceeds 256 bytes", node.ID)
	}
	if cfg.ConfidenceThreshold < 0 || cfg.ConfidenceThreshold > 1 {
		return cfg, fmt.Errorf("graph node %q detector.visual confidence_threshold must be between 0 and 1", node.ID)
	}
	return cfg, nil
}

func liveGraphMemoryLimit(node agentgraph.NodeSpec) (int, error) {
	var cfg liveGraphMemoryConfig
	if err := liveGraphNodeConfig(node, &cfg); err != nil {
		return 0, err
	}
	if cfg.Max == nil {
		return 4, nil
	}
	if *cfg.Max < 0 || *cfg.Max > 8 {
		return 0, fmt.Errorf("node %q memory max must be between 0 and 8", node.ID)
	}
	return *cfg.Max, nil
}

func decodeLiveGraphPlan(value any) (internalflows.AgentPlan, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return internalflows.AgentPlan{}, fmt.Errorf("encode plan: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var plan internalflows.AgentPlan
	if err := decoder.Decode(&plan); err != nil {
		return internalflows.AgentPlan{}, fmt.Errorf("decode plan: %w", err)
	}
	if err := internalflows.ValidateAgentPlan(plan, []string{plan.StepKind}); err != nil {
		return internalflows.AgentPlan{}, err
	}
	return plan, nil
}

func normalizeLiveGraphMap(raw any) (map[string]any, error) {
	if raw == nil {
		return nil, fmt.Errorf("live graph document is required")
	}
	var document map[string]any
	if text, ok := raw.(string); ok {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("live graph document is empty")
		}
		if err := yaml.Unmarshal([]byte(text), &document); err != nil {
			return nil, fmt.Errorf("parse live graph document: %w", err)
		}
	} else {
		encoded, err := json.Marshal(raw)
		if err != nil {
			return nil, fmt.Errorf("encode live graph document: %w", err)
		}
		if err := json.Unmarshal(encoded, &document); err != nil {
			return nil, fmt.Errorf("decode live graph document: %w", err)
		}
	}
	if len(document) == 0 {
		return nil, fmt.Errorf("live graph document is empty")
	}
	return document, nil
}

// DecodeLiveGraphSpec strictly decodes and validates one live session graph.
func DecodeLiveGraphSpec(raw any) (agentgraph.Spec, error) {
	document, err := normalizeLiveGraphMap(raw)
	if err != nil {
		return agentgraph.Spec{}, err
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return agentgraph.Spec{}, fmt.Errorf("encode live graph specification: %w", err)
	}
	if len(encoded) > liveGraphMaxBytes {
		return agentgraph.Spec{}, fmt.Errorf("live graph document exceeds %d bytes", liveGraphMaxBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var spec agentgraph.Spec
	if err := decoder.Decode(&spec); err != nil {
		return agentgraph.Spec{}, fmt.Errorf("decode live graph specification: %w", err)
	}
	if err := ValidateLiveGraphSpec(spec); err != nil {
		return agentgraph.Spec{}, err
	}
	return spec, nil
}

// NormalizeLiveGraphDocument returns the canonical JSON-like document for a
// validated live graph so route decisions and runtime options persist the same
// shape they execute.
func NormalizeLiveGraphDocument(raw any) (map[string]any, error) {
	document, err := normalizeLiveGraphMap(raw)
	if err != nil {
		return nil, err
	}
	if _, err := DecodeLiveGraphSpec(document); err != nil {
		return nil, err
	}
	return document, nil
}

// ValidateLiveGraphSpec checks the live vocabulary, input typing, node configs
// and plan shapes without executing anything.
func ValidateLiveGraphSpec(spec agentgraph.Spec) error {
	if len(spec.Nodes) == 0 {
		return fmt.Errorf("live graph requires at least one node")
	}
	if len(spec.Nodes) > liveGraphMaxNodes {
		return fmt.Errorf("live graph has %d nodes; the bound is %d", len(spec.Nodes), liveGraphMaxNodes)
	}
	if err := agentgraph.Validate(spec, liveGraphKnownTypes()); err != nil {
		return err
	}
	nodeTypes := map[string]string{}
	for _, node := range spec.Nodes {
		nodeTypes[node.ID] = node.Type
	}
	gateways := 0
	for _, node := range spec.Nodes {
		inputs := node.Inputs
		requireInputType := func(index int, want string) error {
			if index >= len(inputs) || nodeTypes[inputs[index]] != want {
				got := ""
				if index < len(inputs) {
					got = nodeTypes[inputs[index]]
				}
				return fmt.Errorf("graph node %q (%s) input %d requires %s, got %q", node.ID, node.Type, index+1, want, got)
			}
			return nil
		}
		requireOneInput := func() error {
			if len(inputs) != 1 {
				return fmt.Errorf("graph node %q (%s) requires exactly one input", node.ID, node.Type)
			}
			return nil
		}
		switch node.Type {
		case LiveGraphObserverWorld, LiveGraphMemoryRecent:
			if len(inputs) != 0 {
				return fmt.Errorf("graph node %q (%s) takes no inputs", node.ID, node.Type)
			}
			if node.Type == LiveGraphMemoryRecent {
				if _, err := liveGraphMemoryLimit(node); err != nil {
					return err
				}
			} else if err := liveGraphEmptyConfig(node); err != nil {
				return err
			}
		case LiveGraphObserverSemantics:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverWorld); err != nil {
				return err
			}
			if err := liveGraphEmptyConfig(node); err != nil {
				return err
			}
		case LiveGraphPolicyGateway:
			gateways++
			if gateways > 1 {
				return fmt.Errorf("live graph may declare at most one %s node", LiveGraphPolicyGateway)
			}
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverWorld); err != nil {
				return err
			}
			if err := liveGraphEmptyConfig(node); err != nil {
				return err
			}
		case LiveGraphTransformerProject:
			if err := requireOneInput(); err != nil {
				return err
			}
			var cfg liveGraphProjectConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if len(cfg.Fields) == 0 {
				return fmt.Errorf("graph node %q requires at least one projected field", node.ID)
			}
			seen := map[string]bool{}
			for _, field := range cfg.Fields {
				if strings.TrimSpace(field) == "" || seen[field] {
					return fmt.Errorf("graph node %q has an empty or repeated projected field %q", node.ID, field)
				}
				seen[field] = true
			}
		case LiveGraphPolicySemantic:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverSemantics); err != nil {
				return err
			}
			var cfg liveGraphSemanticPolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			cfg.Target = strings.TrimSpace(cfg.Target)
			if cfg.Target == "" && !cfg.FromGoal {
				return fmt.Errorf("graph node %q policy.semantic requires target or from_goal=true", node.ID)
			}
			if cfg.Target != "" && cfg.FromGoal {
				return fmt.Errorf("graph node %q policy.semantic must use target or from_goal, not both", node.ID)
			}
			if len(cfg.Target) > 256 {
				return fmt.Errorf("graph node %q policy.semantic target exceeds 256 bytes", node.ID)
			}
		case LiveGraphPolicyRules:
			if len(inputs) == 0 {
				return fmt.Errorf("graph node %q (%s) requires at least one input", node.ID, node.Type)
			}
			var cfg liveGraphRulesPolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if cfg.Source != "" {
				found := false
				for _, input := range inputs {
					if input == cfg.Source {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("graph node %q source %q is not one of its inputs", node.ID, cfg.Source)
				}
			}
			if len(cfg.Rules) == 0 && len(cfg.Default) == 0 {
				return fmt.Errorf("graph node %q policy.rules requires rules or default", node.ID)
			}
			for index, rule := range cfg.Rules {
				if rule.When == nil {
					return fmt.Errorf("graph node %q rule %d requires when", node.ID, index+1)
				}
				if err := agentgraph.ValidateCondition(*rule.When); err != nil {
					return fmt.Errorf("graph node %q rule %d: %w", node.ID, index+1, err)
				}
				if _, err := decodeLiveGraphPlan(rule.Plan); err != nil {
					return fmt.Errorf("graph node %q rule %d plan: %w", node.ID, index+1, err)
				}
			}
			if len(cfg.Default) > 0 {
				if _, err := decodeLiveGraphPlan(cfg.Default); err != nil {
					return fmt.Errorf("graph node %q default plan: %w", node.ID, err)
				}
			}
		case LiveGraphRouterRule:
			if err := requireOneInput(); err != nil {
				return err
			}
			var cfg liveGraphRouterConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if strings.TrimSpace(cfg.Default) == "" {
				return fmt.Errorf("graph node %q router requires a default route", node.ID)
			}
			if cfg.Source != "" && cfg.Source != inputs[0] {
				return fmt.Errorf("graph node %q source %q is not one of its inputs", node.ID, cfg.Source)
			}
			for index, rule := range cfg.Rules {
				if strings.TrimSpace(rule.Route) == "" {
					return fmt.Errorf("graph node %q rule %d requires a route", node.ID, index+1)
				}
				if err := agentgraph.ValidateCondition(agentgraph.Condition{Field: rule.Field, Op: rule.Op, Value: rule.Value}); err != nil {
					return fmt.Errorf("graph node %q rule %d: %w", node.ID, index+1, err)
				}
			}
		case LiveGraphSelectFirst:
			if len(inputs) == 0 {
				return fmt.Errorf("graph node %q (%s) requires at least one input", node.ID, node.Type)
			}
			var cfg liveGraphSelectConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if cfg.Predicate != nil {
				if err := agentgraph.ValidateCondition(*cfg.Predicate); err != nil {
					return fmt.Errorf("graph node %q predicate: %w", node.ID, err)
				}
			}
		case LiveGraphObserverFrame:
			if len(inputs) != 0 {
				return fmt.Errorf("graph node %q (%s) takes no inputs", node.ID, node.Type)
			}
			if err := liveGraphEmptyConfig(node); err != nil {
				return err
			}
		case LiveGraphObserverOCR:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverFrame); err != nil {
				return err
			}
			var cfg framegraph.OCRConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateOCRConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphDetectorColor:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverFrame); err != nil {
				return err
			}
			var cfg framegraph.ColorDetectorConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateColorDetectorConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphDetectorBlob:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverFrame); err != nil {
				return err
			}
			var cfg framegraph.BlobDetectorConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateBlobDetectorConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphDetectorGap:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverFrame); err != nil {
				return err
			}
			var cfg framegraph.GapDetectorConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateGapDetectorConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphTrackerLinear:
			if err := requireOneInput(); err != nil {
				return err
			}
			if inputType := nodeTypes[inputs[0]]; inputType != LiveGraphDetectorColor && inputType != LiveGraphDetectorBlob && inputType != LiveGraphDetectorGap && inputType != LiveGraphDetectorVisual {
				return fmt.Errorf("graph node %q (%s) input 1 requires detector.color, detector.blob, detector.gap or detector.visual, got %q", node.ID, node.Type, inputType)
			}
			var cfg framegraph.TrackerConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateTrackerConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphPolicyReactive:
			if err := requireOneInput(); err != nil {
				return err
			}
			if inputType := nodeTypes[inputs[0]]; inputType != LiveGraphDetectorColor && inputType != LiveGraphDetectorBlob && inputType != LiveGraphDetectorVisual {
				return fmt.Errorf("graph node %q (%s) input 1 requires detector.color, detector.blob or detector.visual, got %q", node.ID, node.Type, inputType)
			}
			var cfg framegraph.ReactivePolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateReactivePolicyConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphPolicyTracker:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphTrackerLinear); err != nil {
				return err
			}
			var cfg framegraph.TrackerPolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateTrackerPolicyConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphPolicyControl:
			if len(inputs) != 2 {
				return fmt.Errorf("graph node %q (%s) requires exactly two inputs (target then actuator)", node.ID, node.Type)
			}
			for index := range inputs {
				if err := requireInputType(index, LiveGraphTrackerLinear); err != nil {
					return err
				}
			}
			var cfg framegraph.ControlPolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateControlPolicyConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphPolicyText:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverOCR); err != nil {
				return err
			}
			var cfg framegraph.TextPolicyConfig
			if err := liveGraphNodeConfig(node, &cfg); err != nil {
				return err
			}
			if err := framegraph.ValidateTextPolicyConfig(cfg); err != nil {
				return fmt.Errorf("graph node %q: %w", node.ID, err)
			}
		case LiveGraphDetectorVisual:
			if err := requireOneInput(); err != nil {
				return err
			}
			if err := requireInputType(0, LiveGraphObserverFrame); err != nil {
				return err
			}
			if _, err := validateLiveGraphVisualDetectorConfig(node); err != nil {
				return err
			}
		case LiveGraphBridgePlan:
			if err := requireOneInput(); err != nil {
				return err
			}
			switch nodeTypes[inputs[0]] {
			case LiveGraphPolicyReactive, LiveGraphPolicyTracker, LiveGraphPolicyControl, LiveGraphPolicyText:
			default:
				return fmt.Errorf("graph node %q (%s) input 1 requires a frame policy node, got %q", node.ID, node.Type, nodeTypes[inputs[0]])
			}
			if err := validateLiveGraphBridgeConfig(node); err != nil {
				return err
			}
		case LiveGraphVerifierAction:
			if err := requireOneInput(); err != nil {
				return err
			}
			if !liveGraphPlanProducer(nodeTypes[inputs[0]]) {
				return fmt.Errorf("graph node %q verifier.action requires a plan-producing input, got %q", node.ID, nodeTypes[inputs[0]])
			}
			if err := liveGraphEmptyConfig(node); err != nil {
				return err
			}
		default:
			return fmt.Errorf("graph node %q uses unsupported live component type %q", node.ID, node.Type)
		}
	}
	if outputType := nodeTypes[spec.Output]; outputType != LiveGraphVerifierAction && !liveGraphPlanProducer(outputType) {
		return fmt.Errorf("live graph output %q must be a plan policy or verifier.action node, got %s", spec.Output, outputType)
	}
	return nil
}

// LiveGraphPlanner implements the bounded agent planner seam using one
// declarative graph. The control loop still observes, authorizes, executes
// and verifies; this planner chooses and validates one typed plan per turn.
type LiveGraphPlanner struct {
	spec        agentgraph.Spec
	specHash    string
	usesGateway bool
	base        internalflows.AgentPlanner
	engine      *agentgraph.Engine

	visualLocator LiveGraphVisualLocator

	mu              sync.Mutex
	world           internalflows.AgentWorld
	gatewayEvidence *internalflows.AgentInferenceEvidence
	decodedFrame    image.Image
}

// LiveGraphVisualLocator resolves a natural-language target on one frame. The
// service wires this to the same ai-gateway locate.visual resolver used by
// flow target resolution so provider and model selection stay gateway-owned.
type LiveGraphVisualLocator func(ctx context.Context, target string, frame internalflows.Frame) (internalflows.Result, error)

// LiveGraphOption configures optional planner seams without widening the
// declarative graph contract.
type LiveGraphOption func(*LiveGraphPlanner)

// WithLiveGraphVisualLocator injects the service visual resolver for
// detector.visual nodes.
func WithLiveGraphVisualLocator(locator LiveGraphVisualLocator) LiveGraphOption {
	return func(p *LiveGraphPlanner) { p.visualLocator = locator }
}

func NewLiveGraphPlanner(spec agentgraph.Spec, base internalflows.AgentPlanner, options ...LiveGraphOption) (*LiveGraphPlanner, error) {
	if err := ValidateLiveGraphSpec(spec); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode live graph specification: %w", err)
	}
	digest := sha256.Sum256(encoded)
	planner := &LiveGraphPlanner{
		spec: spec, specHash: "sha256:" + hex.EncodeToString(digest[:]), base: base,
	}
	for _, option := range options {
		if option != nil {
			option(planner)
		}
	}
	usesPolicyGateway := false
	usesVisual := false
	for _, node := range spec.Nodes {
		switch node.Type {
		case LiveGraphPolicyGateway:
			usesPolicyGateway = true
			planner.usesGateway = true
		case LiveGraphDetectorVisual:
			usesVisual = true
			planner.usesGateway = true
		}
	}
	if usesPolicyGateway && base == nil {
		return nil, fmt.Errorf("live graph policy.gateway requires a configured agent planner")
	}
	if usesVisual && planner.visualLocator == nil {
		return nil, fmt.Errorf("live graph detector.visual requires a configured visual resolver")
	}
	engine, err := agentgraph.New(spec, planner.handlers())
	if err != nil {
		return nil, err
	}
	planner.engine = engine
	return planner, nil
}

func (p *LiveGraphPlanner) Plan(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, error) {
	plan, _, err := p.PlanWithEvidence(ctx, world)
	return plan, err
}

func (p *LiveGraphPlanner) PlanWithEvidence(ctx context.Context, world internalflows.AgentWorld) (internalflows.AgentPlan, *internalflows.AgentInferenceEvidence, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.world = world
	p.gatewayEvidence = nil
	p.decodedFrame = nil
	tick, err := p.engine.Tick(ctx)
	if err != nil {
		return internalflows.AgentPlan{}, nil, err
	}
	plan, err := extractLiveGraphPlan(tick.Output)
	if err != nil {
		return internalflows.AgentPlan{}, nil, err
	}
	return plan, p.gatewayEvidence, nil
}

func (p *LiveGraphPlanner) GraphSummary() agentgraph.Summary { return p.engine.Summary() }
func (p *LiveGraphPlanner) GraphSpecHash() string            { return p.specHash }
func (p *LiveGraphPlanner) GraphUsesGateway() bool           { return p.usesGateway }

func liveGraphPlanMap(plan internalflows.AgentPlan) map[string]any {
	raw, _ := json.Marshal(plan)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func liveGraphEnvelope(plan *internalflows.AgentPlan, source string, confident bool) map[string]any {
	out := map[string]any{"source": source, "confident": confident}
	if plan != nil {
		out["plan"] = liveGraphPlanMap(*plan)
	}
	return out
}

func extractLiveGraphPlan(value any) (internalflows.AgentPlan, error) {
	mapped, ok := value.(map[string]any)
	if !ok || mapped == nil {
		return internalflows.AgentPlan{}, fmt.Errorf("live graph output is not a plan envelope")
	}
	if raw, hasPlan := mapped["plan"]; hasPlan {
		if confident, present := mapped["confident"]; present {
			if flag, ok := confident.(bool); !ok || !flag {
				return internalflows.AgentPlan{}, fmt.Errorf("live graph produced no confident plan")
			}
		}
		if raw == nil {
			return internalflows.AgentPlan{}, fmt.Errorf("live graph produced no plan")
		}
		return decodeLiveGraphPlan(raw)
	}
	return decodeLiveGraphPlan(mapped)
}

func liveGraphWorldObservation(world internalflows.AgentWorld) map[string]any {
	state := map[string]any{}
	if raw, err := json.Marshal(world.State); err == nil {
		_ = json.Unmarshal(raw, &state)
	}
	observation := map[string]any{
		"goal": world.Goal, "step_kinds": append([]string(nil), world.StepKinds...),
		"state": state, "frame_available": world.FrameAvailable,
		"semantics_available": world.Semantics != nil,
		"steering":            append([]string(nil), world.Steering...),
		"history_length":      len(world.History),
	}
	if world.FrameAvailable {
		observation["frame_width"] = world.FrameWidth
		observation["frame_height"] = world.FrameHeight
		observation["frame_media_type"] = world.FrameMediaType
	}
	if world.Semantics != nil {
		observation["semantics_truncated"] = world.Semantics.Truncated
		observation["semantics_source"] = world.Semantics.Source
	}
	return observation
}

func liveGraphSemanticsObservation(world internalflows.AgentWorld) map[string]any {
	observation := map[string]any{
		"available": world.Semantics != nil, "truncated": false,
		"labels": []string{}, "controls": []map[string]any{}, "count": 0, "selected": "", "focused": "",
	}
	if world.Semantics == nil {
		return observation
	}
	snapshot := world.Semantics
	observation["truncated"] = snapshot.Truncated
	labels := map[string]bool{}
	labelCounts := map[string]int{}
	controls := make([]map[string]any, 0, len(snapshot.Elements))
	for _, element := range snapshot.Elements {
		label := strings.TrimSpace(element.Text)
		if element.TextRedacted {
			label = ""
		}
		if label == "" {
			label = strings.TrimSpace(element.Description)
		}
		if label == "" {
			label = strings.TrimSpace(element.ResourceID)
		}
		selected := element.Selected != nil && *element.Selected
		controls = append(controls, map[string]any{
			"label": label, "text": label, "description": element.Description,
			"resource_id": element.ResourceID, "clickable": element.Clickable,
			"focusable": element.Focusable, "editable": element.Editable, "enabled": element.Enabled,
			"selected": selected, "focused": element.Focused, "redacted": element.TextRedacted,
		})
		actionable := element.Enabled && !element.Editable && (element.Clickable || element.Focusable)
		if actionable && label != "" && !labels[label] {
			labels[label] = true
		}
		if actionable && label != "" {
			labelCounts[label]++
		}
	}
	ordered := make([]string, 0, len(labels))
	selected, focused := "", ""
	for _, control := range controls {
		label, _ := control["label"].(string)
		if label == "" {
			continue
		}
		if control["selected"] == true && labelCounts[label] == 1 {
			if selected != "" {
				selected = ""
				break
			}
			selected = label
		}
	}
	for _, control := range controls {
		label, _ := control["label"].(string)
		if label == "" || control["focused"] != true || labelCounts[label] != 1 {
			continue
		}
		if focused != "" {
			focused = ""
			break
		}
		focused = label
	}
	// Preserve stable declaration order for labels.
	seen := map[string]bool{}
	for _, control := range controls {
		label, _ := control["label"].(string)
		if label == "" || seen[label] || !labels[label] {
			continue
		}
		seen[label] = true
		ordered = append(ordered, label)
	}
	observation["labels"] = ordered
	observation["controls"] = controls
	observation["count"] = len(ordered)
	observation["selected"] = selected
	observation["focused"] = focused
	return observation
}

func (p *LiveGraphPlanner) liveFrameObservation(context.Context) (agentgraph.Result, error) {
	if !p.world.FrameAvailable || len(p.world.FrameBytes) == 0 {
		return agentgraph.Result{}, fmt.Errorf("observer.frame requires a captured live frame")
	}
	if p.decodedFrame == nil {
		img, _, err := image.Decode(bytes.NewReader(p.world.FrameBytes))
		if err != nil {
			return agentgraph.Result{}, fmt.Errorf("decode live frame: %w", err)
		}
		p.decodedFrame = img
	}
	bounds := p.decodedFrame.Bounds()
	return agentgraph.Result{Value: map[string]any{
		"image": p.decodedFrame, "width": bounds.Dx(), "height": bounds.Dy(),
		"bytes": p.world.FrameBytes, "media_type": p.world.FrameMediaType, "frame_digest": p.world.FrameDigest,
	}}, nil
}

// liveGraphVisualEvidence preserves resolver attribution when available and
// synthesizes the minimal routing facts for test or custom locators that return
// a vision result without usage metadata. A semantic/anchor-only resolution
// creates no inference evidence.
func liveGraphVisualEvidence(result internalflows.Result, latencyMS int64) *internalflows.AgentInferenceEvidence {
	if result.Inference != nil {
		evidence := *result.Inference
		if strings.TrimSpace(evidence.Role) == "" {
			evidence.Role = internalflows.LocateVisualRole
		}
		if strings.TrimSpace(evidence.Outcome) == "" {
			if result.Status == "resolved" {
				evidence.Outcome = "selected"
			} else {
				evidence.Outcome = result.Status
			}
		}
		if evidence.LatencyMS == 0 {
			evidence.LatencyMS = latencyMS
		}
		return &evidence
	}
	if result.Rung != internalflows.VisionRung && strings.TrimSpace(result.Provider) == "" {
		return nil
	}
	outcome := result.Status
	if result.Status == "resolved" {
		outcome = "selected"
	}
	return &internalflows.AgentInferenceEvidence{
		Role:                 internalflows.LocateVisualRole,
		Provider:             result.Provider,
		Model:                result.Model,
		Outcome:              outcome,
		InputModalities:      []string{"text", "image"},
		GatewayCallAttempted: true,
		LatencyMS:            latencyMS,
		GatewayRunMS:         latencyMS,
	}
}

func (p *LiveGraphPlanner) visualDetect(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
	cfg, err := validateLiveGraphVisualDetectorConfig(call.Node)
	if err != nil {
		return agentgraph.Result{}, err
	}
	observation, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
	if !ok || observation == nil {
		return agentgraph.Result{}, fmt.Errorf("detector.visual requires an observer.frame input")
	}
	if !p.world.FrameAvailable || len(p.world.FrameBytes) == 0 || p.world.FrameWidth <= 0 || p.world.FrameHeight <= 0 || strings.TrimSpace(p.world.FrameMediaType) == "" {
		return agentgraph.Result{}, fmt.Errorf("detector.visual requires a captured live frame")
	}
	if p.visualLocator == nil {
		return agentgraph.Result{}, fmt.Errorf("detector.visual requires a configured visual resolver")
	}
	target := cfg.Target
	if cfg.FromGoal {
		target = strings.TrimSpace(p.world.Goal)
	}
	if target == "" {
		return agentgraph.Result{}, fmt.Errorf("detector.visual target is empty")
	}
	frame := internalflows.Frame{
		Bytes: p.world.FrameBytes, MediaType: p.world.FrameMediaType,
		Width: p.world.FrameWidth, Height: p.world.FrameHeight,
		OriginalWidth: p.world.FrameWidth, OriginalHeight: p.world.FrameHeight,
	}
	started := time.Now()
	result, err := p.visualLocator(ctx, target, frame)
	if err != nil {
		var unavailable *internalflows.UnavailableError
		if errors.As(err, &unavailable) {
			return agentgraph.Result{Value: map[string]any{
				"found": false, "positive": false, "source": "visual",
				"reason":      "vision_unavailable: " + unavailable.Reason,
				"duration_ms": time.Since(started).Milliseconds(),
			}}, nil
		}
		if errors.Is(err, internalflows.ErrUnresolved) {
			return agentgraph.Result{Value: map[string]any{
				"found": false, "positive": false, "source": "visual",
				"reason": err.Error(), "duration_ms": time.Since(started).Milliseconds(),
			}}, nil
		}
		return agentgraph.Result{}, fmt.Errorf("detector.visual: %w", err)
	}
	if evidence := liveGraphVisualEvidence(result, time.Since(started).Milliseconds()); evidence != nil {
		p.gatewayEvidence = evidence
	}
	if result.Status != "resolved" {
		reason := strings.TrimSpace(result.UnavailableReason)
		if reason == "" {
			reason = result.Status
		}
		return agentgraph.Result{Value: map[string]any{
			"found": false, "positive": false, "source": "visual",
			"reason": reason, "duration_ms": time.Since(started).Milliseconds(),
		}}, nil
	}
	bounds := result.Bounds
	if len(bounds) != 4 || bounds[0] < 0 || bounds[1] < 0 || bounds[2] > 1 || bounds[3] > 1 || bounds[0] > bounds[2] || bounds[1] > bounds[3] {
		return agentgraph.Result{}, fmt.Errorf("detector.visual resolver returned invalid normalized bounds")
	}
	x := (bounds[0] + bounds[2]) / 2 * framegraph.LogicalWidth
	y := (bounds[1] + bounds[3]) / 2 * framegraph.LogicalHeight
	value := map[string]any{
		"found": true, "positive": true, "mode": "point", "source": "visual",
		"x": x, "y": y, "bounds": bounds,
		"bbox":       []float64{bounds[0] * framegraph.LogicalWidth, bounds[1] * framegraph.LogicalHeight, bounds[2] * framegraph.LogicalWidth, bounds[3] * framegraph.LogicalHeight},
		"confidence": result.Confidence, "rung": result.Rung,
		"provider": result.Provider, "model": result.Model,
		"fallback_used": result.FallbackUsed, "target": target,
		"duration_ms": time.Since(started).Milliseconds(),
	}
	calls := 0
	if result.Rung == internalflows.VisionRung {
		calls = 1
	}
	return agentgraph.Result{Value: value, Calls: calls}, nil
}

// Focused text cannot be represented by one typed AgentPlan: tap and text are
// distinct operations with distinct policy and readback requirements. The
// bridge therefore stages the focus tap in its node state, then emits the text
// on the next tick only when the policy still proposes the same focus. A
// changed focus, wait, click, key or unfocused text clears the stage.
const (
	liveGraphBridgeFocusArmed = "focus_text_armed"
	liveGraphBridgeFocusX     = "focus_text_x"
	liveGraphBridgeFocusY     = "focus_text_y"
)

func clearLiveGraphBridgeFocus(state map[string]any) {
	if state == nil {
		return
	}
	delete(state, liveGraphBridgeFocusArmed)
	delete(state, liveGraphBridgeFocusX)
	delete(state, liveGraphBridgeFocusY)
}

func (p *LiveGraphPlanner) bridgePlan(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
	var cfg liveGraphBridgeConfig
	if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
		return agentgraph.Result{}, err
	}
	action, err := framegraph.ParseAction(call.Inputs[call.Node.Inputs[0]])
	if err != nil {
		return agentgraph.Result{}, err
	}
	if action.Kind == "wait" || !action.Found {
		clearLiveGraphBridgeFocus(call.State)
		envelope := liveGraphEnvelope(nil, "frame", false)
		if action.Reason != "" {
			envelope["reason"] = action.Reason
		}
		return agentgraph.Result{Value: envelope}, nil
	}
	var plan internalflows.AgentPlan
	switch action.Kind {
	case "click":
		clearLiveGraphBridgeFocus(call.State)
		plan = internalflows.AgentPlan{
			StepKind: "tap",
			Point: &internalflows.AgentPoint{
				X: action.X / framegraph.LogicalWidth, Y: action.Y / framegraph.LogicalHeight,
			},
		}
	case "key":
		clearLiveGraphBridgeFocus(call.State)
		key := action.Key
		for rawKey, mapped := range cfg.KeyMap {
			normalized, normalizeErr := framegraph.NormalizeFrameKey(rawKey)
			if normalizeErr == nil && normalized == action.Key {
				key = strings.TrimSpace(mapped)
				break
			}
		}
		plan = internalflows.AgentPlan{StepKind: "key", Value: key}
	case "text":
		if action.Focus != nil {
			armed, _ := call.State[liveGraphBridgeFocusArmed].(bool)
			armedX, _ := call.State[liveGraphBridgeFocusX].(float64)
			armedY, _ := call.State[liveGraphBridgeFocusY].(float64)
			if !armed || armedX != action.Focus.X || armedY != action.Focus.Y {
				call.State[liveGraphBridgeFocusArmed] = true
				call.State[liveGraphBridgeFocusX] = action.Focus.X
				call.State[liveGraphBridgeFocusY] = action.Focus.Y
				plan = internalflows.AgentPlan{
					StepKind: "tap",
					Point: &internalflows.AgentPoint{
						X: action.Focus.X / framegraph.LogicalWidth, Y: action.Focus.Y / framegraph.LogicalHeight,
					},
				}
				if err := internalflows.ValidateAgentPlan(plan, []string{plan.StepKind}); err != nil {
					return agentgraph.Result{}, err
				}
				envelope := liveGraphEnvelope(&plan, "frame", true)
				envelope["action"] = "tap"
				envelope["stage"] = "focus_tap"
				envelope["next_action"] = "text"
				return agentgraph.Result{Value: envelope}, nil
			}
			clearLiveGraphBridgeFocus(call.State)
		} else {
			clearLiveGraphBridgeFocus(call.State)
		}
		plan = internalflows.AgentPlan{StepKind: "text", Value: action.Text}
	default:
		return agentgraph.Result{}, fmt.Errorf("bridge.plan does not support action %q", action.Kind)
	}
	if err := internalflows.ValidateAgentPlan(plan, []string{plan.StepKind}); err != nil {
		return agentgraph.Result{}, err
	}
	envelope := liveGraphEnvelope(&plan, "frame", true)
	envelope["action"] = action.Kind
	return agentgraph.Result{Value: envelope}, nil
}

func (p *LiveGraphPlanner) handlers() map[string]agentgraph.Handler {
	handlers := map[string]agentgraph.Handler{
		LiveGraphObserverWorld: func(context.Context, agentgraph.Call) (agentgraph.Result, error) {
			return agentgraph.Result{Value: liveGraphWorldObservation(p.world)}, nil
		},
		LiveGraphObserverSemantics: func(context.Context, agentgraph.Call) (agentgraph.Result, error) {
			return agentgraph.Result{Value: liveGraphSemanticsObservation(p.world)}, nil
		},
		LiveGraphMemoryRecent: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			limit, err := liveGraphMemoryLimit(call.Node)
			if err != nil {
				return agentgraph.Result{}, err
			}
			history := p.world.History
			if limit < len(history) {
				history = history[len(history)-limit:]
			}
			items := make([]string, 0, len(history))
			for _, entry := range history {
				line := entry.StepKind
				if entry.Target != "" {
					line += " " + entry.Target
				}
				if entry.Outcome != "" {
					line += " -> " + entry.Outcome
				}
				items = append(items, line)
			}
			return agentgraph.Result{Value: items}, nil
		},
		LiveGraphTransformerProject: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg liveGraphProjectConfig
			if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			mapped, ok := call.Inputs[call.Node.Inputs[0]].(map[string]any)
			if !ok || mapped == nil {
				return agentgraph.Result{}, fmt.Errorf("project input must be a map observation")
			}
			projected := make(map[string]any, len(cfg.Fields))
			for _, field := range cfg.Fields {
				value, present := mapped[field]
				if !present {
					return agentgraph.Result{}, fmt.Errorf("observation has no field %q to project", field)
				}
				projected[field] = value
			}
			return agentgraph.Result{Value: projected}, nil
		},
		LiveGraphPolicySemantic: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg liveGraphSemanticPolicyConfig
			if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			if p.world.Semantics == nil {
				return agentgraph.Result{Value: liveGraphEnvelope(nil, "semantic", false)}, nil
			}
			var plan internalflows.AgentPlan
			found := false
			if target := strings.TrimSpace(cfg.Target); target != "" {
				if label, ok := exactVisibleLabel(*p.world.Semantics, target); ok {
					plan, found = internalflows.AgentPlan{StepKind: "semantic-target", Action: label}, true
				}
			} else {
				plan, found = directAgentSemanticLabelPlan(p.world.Goal, *p.world.Semantics, map[string]bool{"semantic-target": true})
			}
			if !found {
				return agentgraph.Result{Value: liveGraphEnvelope(nil, "semantic", false)}, nil
			}
			return agentgraph.Result{Value: liveGraphEnvelope(&plan, "semantic", true)}, nil
		},
		LiveGraphPolicyRules: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg liveGraphRulesPolicyConfig
			if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			source := cfg.Source
			if source == "" {
				source = call.Node.Inputs[0]
			}
			value := call.Inputs[source]
			for _, rule := range cfg.Rules {
				matched, err := agentgraph.Match(*rule.When, value)
				if err != nil {
					return agentgraph.Result{}, err
				}
				if !matched {
					continue
				}
				plan, err := decodeLiveGraphPlan(rule.Plan)
				if err != nil {
					return agentgraph.Result{}, err
				}
				return agentgraph.Result{Value: liveGraphEnvelope(&plan, "rules", true)}, nil
			}
			if len(cfg.Default) > 0 {
				plan, err := decodeLiveGraphPlan(cfg.Default)
				if err != nil {
					return agentgraph.Result{}, err
				}
				return agentgraph.Result{Value: liveGraphEnvelope(&plan, "rules", true)}, nil
			}
			return agentgraph.Result{Value: liveGraphEnvelope(nil, "rules", false)}, nil
		},
		LiveGraphPolicyGateway: func(ctx context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			if p.base == nil {
				return agentgraph.Result{}, fmt.Errorf("policy.gateway requires a configured agent planner")
			}
			var plan internalflows.AgentPlan
			var evidence *internalflows.AgentInferenceEvidence
			var err error
			if measured, ok := p.base.(internalflows.AgentPlannerWithEvidence); ok {
				plan, evidence, err = measured.PlanWithEvidence(ctx, p.world)
			} else {
				plan, err = p.base.Plan(ctx, p.world)
			}
			if err != nil {
				return agentgraph.Result{}, err
			}
			p.gatewayEvidence = evidence
			result := agentgraph.Result{Value: liveGraphEnvelope(&plan, "gateway", true), Calls: 1}
			if evidence != nil {
				if evidence.InputTokens != nil {
					result.InputTokens = int(*evidence.InputTokens)
				}
				if evidence.OutputTokens != nil {
					result.OutputTokens = int(*evidence.OutputTokens)
				}
			}
			return result, nil
		},
		LiveGraphRouterRule: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg liveGraphRouterConfig
			if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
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
		LiveGraphSelectFirst: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			var cfg liveGraphSelectConfig
			if err := liveGraphNodeConfig(call.Node, &cfg); err != nil {
				return agentgraph.Result{}, err
			}
			var reasons []string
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
				if mapped, ok := value.(map[string]any); ok {
					if reason, _ := mapped["reason"].(string); strings.TrimSpace(reason) != "" {
						reasons = append(reasons, id+": "+strings.TrimSpace(reason))
					}
				}
			}
			if len(reasons) > 0 {
				if len(reasons) > 4 {
					reasons = reasons[:4]
				}
				detail := strings.Join(reasons, "; ")
				if len(detail) > 400 {
					detail = detail[:400] + "..."
				}
				return agentgraph.Result{}, fmt.Errorf("node %q found no input matching its predicate (%s)", call.Node.ID, detail)
			}
			return agentgraph.Result{}, fmt.Errorf("node %q found no input matching its predicate", call.Node.ID)
		},
		LiveGraphVerifierAction: func(_ context.Context, call agentgraph.Call) (agentgraph.Result, error) {
			value := call.Inputs[call.Node.Inputs[0]]
			source, plan, err := extractLiveGraphCandidate(value)
			if err != nil {
				return agentgraph.Result{}, err
			}
			if err := internalflows.ValidateAgentPlan(plan, p.world.StepKinds); err != nil {
				return agentgraph.Result{}, fmt.Errorf("verifier.action: %w", err)
			}
			envelope := liveGraphEnvelope(&plan, source, true)
			envelope["verified"] = true
			return agentgraph.Result{Value: envelope}, nil
		},
		LiveGraphBridgePlan:     p.bridgePlan,
		LiveGraphDetectorVisual: p.visualDetect,
	}
	for name, handler := range framegraph.Handlers(framegraph.HandlerOptions{ObserveFrame: p.liveFrameObservation}) {
		handlers[name] = handler
	}
	return handlers
}

func extractLiveGraphCandidate(value any) (string, internalflows.AgentPlan, error) {
	mapped, ok := value.(map[string]any)
	if !ok || mapped == nil {
		return "", internalflows.AgentPlan{}, fmt.Errorf("verifier.action input is not a plan envelope")
	}
	source, _ := mapped["source"].(string)
	if confident, present := mapped["confident"]; present {
		flag, ok := confident.(bool)
		if !ok || !flag {
			if reason, _ := mapped["reason"].(string); strings.TrimSpace(reason) != "" {
				return source, internalflows.AgentPlan{}, fmt.Errorf("verifier.action received no confident candidate plan: %s", strings.TrimSpace(reason))
			}
			return source, internalflows.AgentPlan{}, fmt.Errorf("verifier.action received no confident candidate plan")
		}
	}
	raw := any(mapped)
	if candidate, present := mapped["plan"]; present {
		if candidate == nil {
			if reason, _ := mapped["reason"].(string); strings.TrimSpace(reason) != "" {
				return source, internalflows.AgentPlan{}, fmt.Errorf("verifier.action received no candidate plan: %s", strings.TrimSpace(reason))
			}
			return source, internalflows.AgentPlan{}, fmt.Errorf("verifier.action received no candidate plan")
		}
		raw = candidate
	}
	plan, err := decodeLiveGraphPlan(raw)
	if err != nil {
		return source, internalflows.AgentPlan{}, fmt.Errorf("verifier.action: %w", err)
	}
	return source, plan, nil
}
