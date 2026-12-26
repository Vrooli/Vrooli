// Package agentgraph is a small, typed execution engine for declarative agent
// architectures. A graph is data (nodes, inputs, guards, config) validated
// before execution and run one tick at a time: each node's handler maps named
// upstream outputs to one output value, while the engine owns ordering, guards,
// cycle rejection, cancellation and per-node telemetry. It has no device or
// model knowledge; domain components supply the handlers.
package agentgraph

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

// Spec is one declarative graph. Output names the node whose value is the
// graph's result for a tick.
type Spec struct {
	Nodes  []NodeSpec `json:"nodes" yaml:"nodes"`
	Output string     `json:"output" yaml:"output"`
}

// NodeSpec declares one component instance. Inputs name upstream nodes in
// order; When optionally guards execution; Config is component-specific data.
type NodeSpec struct {
	ID     string         `json:"id" yaml:"id"`
	Type   string         `json:"type" yaml:"type"`
	Inputs []string       `json:"inputs,omitempty" yaml:"inputs,omitempty"`
	When   *Condition     `json:"when,omitempty" yaml:"when,omitempty"`
	Config map[string]any `json:"config,omitempty" yaml:"config,omitempty"`
}

// Condition is a small declarative predicate. Input names the node value the
// engine evaluates; Field selects a dot-separated path inside that value; Op
// defaults to equals. Match evaluates a condition against an explicit value.
type Condition struct {
	Input string `json:"input,omitempty" yaml:"input,omitempty"`
	Field string `json:"field,omitempty" yaml:"field,omitempty"`
	Op    string `json:"op,omitempty" yaml:"op,omitempty"`
	Value any    `json:"value,omitempty" yaml:"value,omitempty"`
}

// Call is handed to a handler for one node execution. State is persistent
// per-node scratch data owned by that node across ticks.
type Call struct {
	Node   NodeSpec
	Inputs map[string]any
	State  map[string]any
}

// Result is one node output plus the work that produced it so the engine can
// attribute calls, tokens and wall time to the exact component.
type Result struct {
	Value        any
	Calls        int
	InputTokens  int
	OutputTokens int
}

// Handler implements one node type.
type Handler func(ctx context.Context, call Call) (Result, error)

// NodeTrace is the measured execution of one node within a tick.
type NodeTrace struct {
	NodeID         string `json:"node_id"`
	Type           string `json:"type"`
	Status         string `json:"status"`
	DurationMicros int64  `json:"duration_micros"`
	Calls          int    `json:"calls,omitempty"`
	InputTokens    int    `json:"input_tokens,omitempty"`
	OutputTokens   int    `json:"output_tokens,omitempty"`
	Error          string `json:"error,omitempty"`
}

// NodeStats aggregates one node across all ticks of an engine.
type NodeStats struct {
	Type           string `json:"type"`
	Executions     int    `json:"executions"`
	Skips          int    `json:"skips"`
	Errors         int    `json:"errors"`
	DurationMicros int64  `json:"duration_micros"`
	Calls          int    `json:"calls,omitempty"`
	InputTokens    int    `json:"input_tokens,omitempty"`
	OutputTokens   int    `json:"output_tokens,omitempty"`
}

// TickResult is the outcome of one complete graph pass.
type TickResult struct {
	Ticks          int            `json:"-"`
	Outputs        map[string]any `json:"outputs,omitempty"`
	Output         any            `json:"output,omitempty"`
	Traces         []NodeTrace    `json:"traces,omitempty"`
	DurationMicros int64          `json:"duration_micros"`
}

// Summary is the measured architecture profile of an engine.
type Summary struct {
	Ticks          int                  `json:"ticks"`
	DurationMicros int64                `json:"duration_micros"`
	Nodes          map[string]NodeStats `json:"nodes"`
}

// Engine runs one validated graph. Tick is safe for concurrent calls, though
// benchmark controllers drive it serially.
type Engine struct {
	spec     Spec
	handlers map[string]Handler
	nodes    map[string]NodeSpec
	order    []string
	states   map[string]map[string]any

	mu       sync.Mutex
	ticks    int
	duration time.Duration
	stats    map[string]*NodeStats
}

// Validate checks node identity, known component types, input references,
// conditions and acyclicity without executing anything.
func Validate(spec Spec, knownTypes map[string]bool) error {
	if strings.TrimSpace(spec.Output) == "" {
		return fmt.Errorf("graph requires output node")
	}
	if len(spec.Nodes) == 0 {
		return fmt.Errorf("graph requires at least one node")
	}
	nodes := make(map[string]NodeSpec, len(spec.Nodes))
	for index, node := range spec.Nodes {
		id := strings.TrimSpace(node.ID)
		if id == "" {
			return fmt.Errorf("graph node %d requires an id", index+1)
		}
		if id != node.ID {
			return fmt.Errorf("graph node id %q has surrounding whitespace", node.ID)
		}
		if _, exists := nodes[id]; exists {
			return fmt.Errorf("graph node id %q is duplicated", id)
		}
		if strings.TrimSpace(node.Type) == "" {
			return fmt.Errorf("graph node %q requires a type", id)
		}
		if !knownTypes[node.Type] {
			return fmt.Errorf("graph node %q uses unknown component type %q", id, node.Type)
		}
		nodes[id] = node
	}
	if _, ok := nodes[spec.Output]; !ok {
		return fmt.Errorf("graph output %q is not a declared node", spec.Output)
	}
	for _, node := range spec.Nodes {
		seenInputs := map[string]bool{}
		for _, input := range node.Inputs {
			if input == node.ID {
				return fmt.Errorf("graph node %q cannot depend on itself", node.ID)
			}
			if _, ok := nodes[input]; !ok {
				return fmt.Errorf("graph node %q input %q is not a declared node", node.ID, input)
			}
			if seenInputs[input] {
				return fmt.Errorf("graph node %q repeats input %q", node.ID, input)
			}
			seenInputs[input] = true
		}
		if node.When != nil {
			if err := ValidateCondition(*node.When); err != nil {
				return fmt.Errorf("graph node %q condition: %w", node.ID, err)
			}
			if strings.TrimSpace(node.When.Input) == "" {
				return fmt.Errorf("graph node %q condition requires an input node", node.ID)
			}
			if _, ok := nodes[node.When.Input]; !ok {
				return fmt.Errorf("graph node %q condition input %q is not a declared node", node.ID, node.When.Input)
			}
		}
	}
	_, err := topologicalOrder(spec)
	return err
}

// ValidateCondition rejects unknown operators and missing values.
func ValidateCondition(condition Condition) error {
	op := normalizeOp(condition.Op)
	switch op {
	case "equals", "not_equals":
		if condition.Value == nil {
			return fmt.Errorf("operator %q requires a value", op)
		}
	case "in":
		if _, ok := condition.Value.([]any); !ok {
			if stringsArray, ok := condition.Value.([]string); !ok || len(stringsArray) == 0 {
				return fmt.Errorf("operator \"in\" requires a list value")
			}
		}
	case "exists", "not_exists":
	case "gt", "gte", "lt", "lte":
		if _, ok := numberValue(condition.Value); !ok {
			return fmt.Errorf("operator %q requires a numeric value", op)
		}
	default:
		return fmt.Errorf("unknown condition operator %q", condition.Op)
	}
	return nil
}

func normalizeOp(raw string) string {
	op := strings.ToLower(strings.TrimSpace(raw))
	if op == "" {
		return "equals"
	}
	return op
}

// Match evaluates a condition against a concrete value. Missing fields fail
// equality, membership and ordering comparisons; exists reports presence.
func Match(condition Condition, value any) (bool, error) {
	if err := ValidateCondition(condition); err != nil {
		return false, err
	}
	current := value
	exists := value != nil
	if field := strings.TrimSpace(condition.Field); field != "" {
		path, ok := lookupField(current, field)
		current, exists = path, ok && path != nil
	} else if !exists {
		current = nil
	}
	switch normalizeOp(condition.Op) {
	case "exists":
		return exists, nil
	case "not_exists":
		return !exists, nil
	}
	if !exists {
		if normalizeOp(condition.Op) == "not_equals" {
			return true, nil
		}
		return false, nil
	}
	switch normalizeOp(condition.Op) {
	case "equals":
		return valuesEqual(current, condition.Value), nil
	case "not_equals":
		return !valuesEqual(current, condition.Value), nil
	case "in":
		for _, candidate := range conditionList(condition.Value) {
			if valuesEqual(current, candidate) {
				return true, nil
			}
		}
		return false, nil
	case "gt", "gte", "lt", "lte":
		left, okLeft := numberValue(current)
		right, okRight := numberValue(condition.Value)
		if !okLeft || !okRight {
			return false, nil
		}
		switch normalizeOp(condition.Op) {
		case "gt":
			return left > right, nil
		case "gte":
			return left >= right, nil
		case "lt":
			return left < right, nil
		default:
			return left <= right, nil
		}
	default:
		return false, fmt.Errorf("unknown condition operator %q", condition.Op)
	}
}

func conditionList(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []string:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = item
		}
		return out
	default:
		return nil
	}
}

func lookupField(value any, path string) (any, bool) {
	current := value
	for _, segment := range strings.Split(path, ".") {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			return nil, false
		}
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[segment]
			if !ok {
				return nil, false
			}
			current = next
		case map[string]string:
			next, ok := typed[segment]
			if !ok {
				return nil, false
			}
			current = next
		default:
			return nil, false
		}
	}
	return current, true
}

func valuesEqual(left, right any) bool {
	if leftNumber, okLeft := numberValue(left); okLeft {
		if rightNumber, okRight := numberValue(right); okRight {
			return math.Abs(leftNumber-rightNumber) < 1e-9
		}
		return false
	}
	return reflect.DeepEqual(left, right)
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case float32:
		number := float64(typed)
		return number, !math.IsNaN(number) && !math.IsInf(number, 0)
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		return 0, false
	}
}

func topologicalOrder(spec Spec) ([]string, error) {
	dependents := make(map[string][]string, len(spec.Nodes))
	indegree := make(map[string]int, len(spec.Nodes))
	for _, node := range spec.Nodes {
		indegree[node.ID] = 0
	}
	for _, node := range spec.Nodes {
		dependencies := map[string]bool{}
		for _, input := range node.Inputs {
			dependencies[input] = true
		}
		if node.When != nil && strings.TrimSpace(node.When.Input) != "" {
			dependencies[node.When.Input] = true
		}
		for dependency := range dependencies {
			dependents[dependency] = append(dependents[dependency], node.ID)
			indegree[node.ID]++
		}
	}
	ready := make([]string, 0, len(spec.Nodes))
	for _, node := range spec.Nodes {
		if indegree[node.ID] == 0 {
			ready = append(ready, node.ID)
		}
	}
	order := make([]string, 0, len(spec.Nodes))
	for len(ready) > 0 {
		current := ready[0]
		ready = ready[1:]
		order = append(order, current)
		added := false
		for _, next := range dependents[current] {
			indegree[next]--
			if indegree[next] == 0 {
				ready = append(ready, next)
				added = true
			}
		}
		if added {
			// Declaration order is the deterministic tie-break for ready nodes.
			position := map[string]int{}
			for index, node := range spec.Nodes {
				position[node.ID] = index
			}
			sort.SliceStable(ready, func(i, j int) bool { return position[ready[i]] < position[ready[j]] })
		}
	}
	if len(order) != len(spec.Nodes) {
		cyclic := make([]string, 0)
		for _, node := range spec.Nodes {
			if indegree[node.ID] > 0 {
				cyclic = append(cyclic, node.ID)
			}
		}
		sort.Strings(cyclic)
		return nil, fmt.Errorf("graph contains a dependency cycle through %s", strings.Join(cyclic, ", "))
	}
	return order, nil
}

// New validates and constructs an engine for spec.
func New(spec Spec, handlers map[string]Handler) (*Engine, error) {
	known := make(map[string]bool, len(handlers))
	for kind, handler := range handlers {
		if handler != nil {
			known[kind] = true
		}
	}
	if err := Validate(spec, known); err != nil {
		return nil, err
	}
	order, err := topologicalOrder(spec)
	if err != nil {
		return nil, err
	}
	nodes := make(map[string]NodeSpec, len(spec.Nodes))
	for _, node := range spec.Nodes {
		nodes[node.ID] = node
	}
	return &Engine{
		spec: spec, handlers: handlers, nodes: nodes, order: order,
		states: map[string]map[string]any{}, stats: map[string]*NodeStats{},
	}, nil
}

// Tick executes one complete pass in dependency order. A node guarded by a
// false condition is skipped and yields a nil output. A handler error stops the
// pass and is returned with the traces recorded so far.
func (e *Engine) Tick(ctx context.Context) (TickResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return TickResult{}, err
	}
	started := time.Now()
	e.ticks++
	outputs := make(map[string]any, len(e.order))
	traces := make([]NodeTrace, 0, len(e.order))
	result := TickResult{Ticks: e.ticks, Outputs: outputs}
	for _, id := range e.order {
		if err := ctx.Err(); err != nil {
			return TickResult{Outputs: outputs, Traces: traces, DurationMicros: time.Since(started).Microseconds()}, err
		}
		node := e.nodes[id]
		stats := e.stats[id]
		if stats == nil {
			stats = &NodeStats{Type: node.Type}
			e.stats[id] = stats
		}
		if node.When != nil {
			ok, err := Match(*node.When, outputs[node.When.Input])
			if err != nil {
				stats.Errors++
				traces = append(traces, NodeTrace{NodeID: id, Type: node.Type, Status: "error", Error: err.Error()})
				return TickResult{Outputs: outputs, Traces: traces, DurationMicros: time.Since(started).Microseconds()}, fmt.Errorf("graph node %q condition: %w", id, err)
			}
			if !ok {
				stats.Skips++
				outputs[id] = nil
				traces = append(traces, NodeTrace{NodeID: id, Type: node.Type, Status: "skipped"})
				continue
			}
		}
		inputs := make(map[string]any, len(node.Inputs))
		for _, input := range node.Inputs {
			inputs[input] = outputs[input]
		}
		state := e.states[id]
		if state == nil {
			state = map[string]any{}
			e.states[id] = state
		}
		nodeStarted := time.Now()
		handler := e.handlers[node.Type]
		res, err := handler(ctx, Call{Node: node, Inputs: inputs, State: state})
		elapsed := time.Since(nodeStarted)
		trace := NodeTrace{
			NodeID: id, Type: node.Type, DurationMicros: elapsed.Microseconds(),
			Calls: res.Calls, InputTokens: res.InputTokens, OutputTokens: res.OutputTokens,
		}
		stats.Executions++
		stats.DurationMicros += elapsed.Microseconds()
		stats.Calls += res.Calls
		stats.InputTokens += res.InputTokens
		stats.OutputTokens += res.OutputTokens
		if err != nil {
			stats.Errors++
			trace.Status = "error"
			trace.Error = err.Error()
			traces = append(traces, trace)
			return TickResult{Outputs: outputs, Traces: traces, DurationMicros: time.Since(started).Microseconds()}, fmt.Errorf("graph node %q (%s): %w", id, node.Type, err)
		}
		outputs[id] = res.Value
		trace.Status = "ok"
		traces = append(traces, trace)
	}
	total := time.Since(started)
	e.duration += total
	result.Outputs = outputs
	result.Output = outputs[e.spec.Output]
	result.Traces = traces
	result.DurationMicros = total.Microseconds()
	return result, nil
}

// Summary returns a copy of the measured node profile.
func (e *Engine) Summary() Summary {
	e.mu.Lock()
	defer e.mu.Unlock()
	nodes := make(map[string]NodeStats, len(e.stats))
	for id, stats := range e.stats {
		nodes[id] = *stats
	}
	return Summary{Ticks: e.ticks, DurationMicros: e.duration.Microseconds(), Nodes: nodes}
}
