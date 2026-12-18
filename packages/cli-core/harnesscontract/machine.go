package harnesscontract

import (
	"fmt"
	"sort"
	"strings"
)

// Machine is a deterministic finite state machine declared as data.
type Machine struct {
	Description string       `json:"description"`
	Initial     string       `json:"initial"`
	States      []State      `json:"states"`
	Events      []string     `json:"events"`
	Transitions []Transition `json:"transitions"`
}

// State is one machine state. A terminal state has no outgoing transition.
type State struct {
	ID          string `json:"id"`
	Terminal    bool   `json:"terminal"`
	Description string `json:"description"`
}

// Transition is one (from, event) -> to edge. The graph must be deterministic:
// a state and event pair has at most one target.
type Transition struct {
	From  string `json:"from"`
	Event string `json:"event"`
	To    string `json:"to"`
}

// TraceStep is one applied event.
type TraceStep struct {
	Index int    `json:"index"`
	From  string `json:"from"`
	Event string `json:"event"`
	To    string `json:"to"`
}

// TraceResult is the outcome of walking events through a machine.
type TraceResult struct {
	Machine    string      `json:"machine"`
	Valid      bool        `json:"valid"`
	FinalState string      `json:"final_state"`
	Steps      []TraceStep `json:"steps"`
	Error      string      `json:"error,omitempty"`
}

// ValidationError lists every invariant a contract violates at once.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return strings.Join(e.Problems, "; ")
}

// Validate checks the document-level invariants. It deliberately reports every
// problem rather than the first so one pass is enough to repair a contract.
func (c *Contract) Validate() error {
	var problems []string
	problems = append(problems, c.validateLadder()...)
	problems = append(problems, c.validateProfiles()...)
	problems = append(problems, c.validateProbes()...)
	problems = append(problems, c.validateTaxonomy()...)
	problems = append(problems, c.validateObservedValues()...)
	problems = append(problems, c.validateBehavior()...)
	problems = append(problems, c.validateControls()...)
	problems = append(problems, c.validateTransport()...)
	problems = append(problems, c.validateCoverage()...)
	problems = append(problems, c.validateMeasurement()...)
	if len(c.Machines) == 0 {
		problems = append(problems, "machines must not be empty")
	}
	names := make([]string, 0, len(c.Machines))
	for name := range c.Machines {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		problems = append(problems, c.Machines[name].validate(name)...)
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

func (c *Contract) validateLadder() []string {
	var problems []string
	if c.SchemaVersion != SchemaVersion {
		problems = append(problems, fmt.Sprintf("schema_version must be %q", SchemaVersion))
	}
	if strings.TrimSpace(c.Harness.ID) == "" || strings.TrimSpace(c.Harness.DisplayName) == "" {
		problems = append(problems, "harness.id and harness.display_name are required")
	}
	if len(c.CapabilityLadder.Stages) == 0 {
		problems = append(problems, "capability_ladder.stages must not be empty")
	}
	seen := map[string]bool{}
	for index, stage := range c.CapabilityLadder.Stages {
		if stage.ID == "" || seen[stage.ID] {
			problems = append(problems, fmt.Sprintf("capability stage %d has an empty or duplicate id", index))
		}
		seen[stage.ID] = true
		if stage.Order != index+1 {
			problems = append(problems, fmt.Sprintf("capability stage %q order must be %d", stage.ID, index+1))
		}
		for _, kind := range stage.RequiresEvidence {
			if strings.TrimSpace(kind) == "" {
				problems = append(problems, fmt.Sprintf("capability stage %q has an empty evidence kind", stage.ID))
			}
		}
	}
	return problems
}

func (c *Contract) validateProfiles() []string {
	var problems []string
	for name, profile := range c.AgentProfiles {
		if strings.TrimSpace(name) == "" {
			problems = append(problems, "agent profile id must be non-empty")
			continue
		}
		if strings.TrimSpace(profile.Prompt) == "" || profile.Steps < 0 || strings.TrimSpace(profile.Mode) == "" {
			problems = append(problems, fmt.Sprintf("agent profile %q requires a prompt, non-negative steps and a mode", name))
		}
		if len(profile.Tools) == 0 {
			problems = append(problems, fmt.Sprintf("agent profile %q requires a tool map", name))
		}
	}
	return problems
}

func (c *Contract) validateProbes() []string {
	var problems []string
	if strings.TrimSpace(c.ProbeSuite.Version) == "" {
		problems = append(problems, "probe_suite.version is required")
	}
	seen := map[string]bool{}
	required := 0
	for _, probe := range c.ProbeSuite.Probes {
		if probe.ID == "" || seen[probe.ID] {
			problems = append(problems, "probe ids must be non-empty and unique")
			continue
		}
		seen[probe.ID] = true
		if probe.Required {
			required++
		}
		if strings.TrimSpace(probe.Label) == "" {
			problems = append(problems, fmt.Sprintf("probe %q requires a label", probe.ID))
		}
	}
	if required == 0 {
		problems = append(problems, "probe_suite must declare at least one required probe")
	}
	return problems
}

func (c *Contract) validateTaxonomy() []string {
	var problems []string
	ids := map[string]bool{}
	reachable := map[string]bool{}
	for _, category := range c.ErrorTaxonomy.Categories {
		if category.ID == "" || ids[category.ID] {
			problems = append(problems, "error categories must have non-empty unique ids")
			continue
		}
		ids[category.ID] = true
		if strings.TrimSpace(category.Owner) == "" {
			problems = append(problems, fmt.Sprintf("error category %q requires an owner", category.ID))
		}
		if strings.TrimSpace(category.Remediation) == "" {
			problems = append(problems, fmt.Sprintf("error category %q requires a remediation", category.ID))
		}
		if len(category.Signals) > 0 {
			reachable[category.ID] = true
		}
	}
	for errorType, category := range c.ErrorTaxonomy.StructuredTypes {
		if strings.TrimSpace(errorType) == "" {
			problems = append(problems, "structured error types must have a non-empty name")
			continue
		}
		if errorType != strings.ToLower(errorType) {
			problems = append(problems, fmt.Sprintf("structured error type %q must be lower-case", errorType))
		}
		if !ids[category] {
			problems = append(problems, fmt.Sprintf("structured error type %q maps to undeclared category %q", errorType, category))
			continue
		}
		reachable[category] = true
	}
	// A category no signal can reach is dead data: it can only be produced by
	// the default fallback, which means it should not be a separate category.
	for _, category := range c.ErrorTaxonomy.Categories {
		if category.ID != "" && category.ID != c.ErrorTaxonomy.Default && !reachable[category.ID] {
			problems = append(problems, fmt.Sprintf("error category %q has no signal and no structured error type", category.ID))
		}
	}
	if !ids[c.ErrorTaxonomy.Default] {
		problems = append(problems, "error_taxonomy.default must name a declared category")
	}
	return problems
}

// validateObservedValues keeps the closed-world vocabulary honest: every target
// must be a state on the machine that value describes, and one raw value may not
// map to two outcomes.
func (c *Contract) validateObservedValues() []string {
	checks := []struct {
		kind    string
		machine string
		values  map[string][]string
	}{
		{ObservedFinishReason, "provider_request", c.ObservedValues.FinishReason},
		{ObservedToolStatus, "tool_call", c.ObservedValues.ToolStatus},
		{ObservedCompactionStatus, "compaction", c.ObservedValues.CompactionStatus},
	}
	var problems []string
	for _, check := range checks {
		machine, ok := c.Machines[check.machine]
		if !ok {
			problems = append(problems, fmt.Sprintf("observed_values.%s requires machine %q", check.kind, check.machine))
			continue
		}
		if len(check.values) == 0 {
			problems = append(problems, fmt.Sprintf("observed_values.%s must declare at least one state mapping", check.kind))
			continue
		}
		seen := map[string]bool{}
		for state, values := range check.values {
			if _, ok := machine.state(state); !ok {
				problems = append(problems, fmt.Sprintf("observed_values.%s maps to undeclared state %q on machine %q", check.kind, state, check.machine))
				continue
			}
			for _, value := range values {
				key := normalizeObservedValue(value)
				if seen[key] {
					problems = append(problems, fmt.Sprintf("observed_values.%s maps value %q more than once", check.kind, value))
					continue
				}
				seen[key] = true
			}
		}
	}
	return problems
}

func (c *Contract) validateBehavior() []string {
	var problems []string
	context := c.Behavior.Context
	if context.CompactionTriggerRatio <= 0 || context.CompactionTriggerRatio >= 1 {
		problems = append(problems, "behavior.context.compaction_trigger_ratio must be inside (0,1)")
	}
	if context.CompactionTargetRatio <= 0 || context.CompactionTargetRatio >= context.CompactionTriggerRatio {
		problems = append(problems, "behavior.context.compaction_target_ratio must be inside (0, trigger)")
	}
	if context.ReserveOutputRatio < 0 || context.ReserveOutputRatio >= 1 {
		problems = append(problems, "behavior.context.reserve_output_ratio must be inside [0,1)")
	}
	if c.Behavior.Pricing.CacheReadMultiplier < 0 || c.Behavior.Pricing.CacheWriteMultiplier < 0 {
		problems = append(problems, "behavior.pricing multipliers must be non-negative")
	}
	if c.Behavior.Retry.MaxAttempts < 0 {
		problems = append(problems, "behavior.retry.max_attempts must be non-negative")
	}
	declared := map[string]bool{}
	for _, category := range c.ErrorTaxonomy.Categories {
		declared[category.ID] = true
	}
	for id, attempts := range c.Behavior.Retry.MaxAttemptsByCategory {
		if attempts < 0 {
			problems = append(problems, fmt.Sprintf("retry category %q must be non-negative", id))
		}
		if !declared[id] {
			problems = append(problems, fmt.Sprintf("retry category %q is not a declared taxonomy category", id))
		}
	}
	compression := c.Behavior.Compression
	if strings.TrimSpace(compression.Technique) == "" || strings.TrimSpace(compression.FailureMode) == "" {
		problems = append(problems, "behavior.compression requires a technique and failure_mode")
	}
	if len(compression.Preserved) == 0 || len(compression.Dropped) == 0 {
		problems = append(problems, "behavior.compression must declare what it preserves and drops")
	}
	requiredCapability := c.Admission.ToolCapability
	if requiredCapability == "" {
		problems = append(problems, "admission.tool_capability is required")
	}
	switch strings.ToLower(strings.TrimSpace(c.Admission.MeasurementMode)) {
	case "", "off", "warn", "enforce":
	default:
		problems = append(problems, "admission.measurement_mode must be off, warn or enforce")
	}
	return problems
}

// validateControls binds every operation to a declared machine and real events.
// A control is executable only if each required state can actually take one of
// the operation's events; otherwise a caller would wait for an impossible
// transition. Keeping the binding here means the control surface has no second
// description to drift from the machines.
func (c *Contract) validateControls() []string {
	var problems []string
	if len(c.Controls.Operations) == 0 {
		problems = append(problems, "controls.operations must not be empty")
	}
	seen := map[string]bool{}
	for _, operation := range c.Controls.Operations {
		if strings.TrimSpace(operation.ID) == "" || seen[operation.ID] {
			problems = append(problems, "control ids must be non-empty and unique")
			continue
		}
		seen[operation.ID] = true
		if strings.TrimSpace(operation.Description) == "" || strings.TrimSpace(operation.Effect) == "" {
			problems = append(problems, fmt.Sprintf("control %q requires a description and effect", operation.ID))
		}
		if strings.TrimSpace(operation.Machine) == "" {
			problems = append(problems, fmt.Sprintf("control %q must name a machine", operation.ID))
		}
		if len(operation.Events) == 0 {
			problems = append(problems, fmt.Sprintf("control %q must declare at least one event", operation.ID))
		}
		if len(operation.RequiresState) == 0 {
			problems = append(problems, fmt.Sprintf("control %q must declare at least one required state", operation.ID))
			continue
		}
		machineName := operation.Machine
		if strings.TrimSpace(machineName) == "" {
			machineName = "run"
		}
		machine, ok := c.Machines[machineName]
		if !ok {
			problems = append(problems, fmt.Sprintf("control %q references undeclared machine %q", operation.ID, machineName))
			continue
		}
		for _, event := range operation.Events {
			if !containsFold(machine.Events, event) {
				problems = append(problems, fmt.Sprintf("control %q uses undeclared event %q on machine %q", operation.ID, event, machineName))
			}
		}
		for _, state := range operation.RequiresState {
			if _, ok := machine.state(state); !ok {
				problems = append(problems, fmt.Sprintf("control %q requires undeclared %s state %q", operation.ID, machineName, state))
				continue
			}
			applicable := false
			for _, event := range operation.Events {
				if _, ok := machine.next(state, event); ok {
					applicable = true
					break
				}
			}
			if !applicable {
				problems = append(problems, fmt.Sprintf("control %q has no declared transition from %s state %q", operation.ID, machineName, state))
			}
		}
	}
	return problems
}

// validateTransport keeps the executable binding honest: a supported control
// must name a real HTTP method and path, every path placeholder must be a
// declared parameter, and a multi-outcome control must say how each event maps
// to a request value. An unsupported control must explain why.
func (c *Contract) validateTransport() []string {
	var problems []string
	if strings.TrimSpace(c.Transport.Adapter) == "" || len(c.Transport.Command) == 0 {
		problems = append(problems, "transport requires an adapter and a command")
	}
	allowedMethods := map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}
	allowedTypes := map[string]bool{"string": true, "bool": true, "json": true, "csv": true, "model_ref": true}
	for _, operation := range c.Controls.Operations {
		problems = append(problems, c.validateTransportBinding(operation, allowedMethods, allowedTypes)...)
	}
	return problems
}

func (c *Contract) validateTransportBinding(operation Operation, allowedMethods, allowedTypes map[string]bool) []string {
	var problems []string
	binding := operation.Transport
	if !binding.Supported {
		if strings.TrimSpace(binding.Reason) == "" {
			problems = append(problems, fmt.Sprintf("control %q is unsupported but has no reason", operation.ID))
		}
		return problems
	}
	if !allowedMethods[strings.ToUpper(binding.Method)] {
		problems = append(problems, fmt.Sprintf("control %q has invalid transport method %q", operation.ID, binding.Method))
	}
	if !strings.HasPrefix(binding.Path, "/") {
		problems = append(problems, fmt.Sprintf("control %q transport path must start with /", operation.ID))
	}
	for _, param := range binding.Params {
		if !strings.Contains(binding.Path, "{"+param+"}") {
			problems = append(problems, fmt.Sprintf("control %q transport param %q is not in the path", operation.ID, param))
		}
	}
	for _, placeholder := range pathPlaceholders(binding.Path) {
		if !containsFold(binding.Params, placeholder) {
			problems = append(problems, fmt.Sprintf("control %q path placeholder %q is not a declared param", operation.ID, placeholder))
		}
	}
	problems = append(problems, validateTransportBody(operation.ID, "body", binding.Body, binding.OptionalBody, allowedTypes)...)
	problems = append(problems, validateTransportEventInputs(operation, binding)...)
	if binding.CreateSession {
		if !strings.HasPrefix(binding.CreatePath, "/") {
			problems = append(problems, fmt.Sprintf("control %q create path must start with /", operation.ID))
		}
		problems = append(problems, validateTransportBody(operation.ID, "create", binding.CreateBody, binding.CreateOptionalBody, allowedTypes)...)
	}
	problems = append(problems, c.validateTransportFollowUp(operation, binding)...)
	return problems
}

func validateTransportBody(operationID, label string, fields map[string]TransportField, optional []string, allowedTypes map[string]bool) []string {
	var problems []string
	for _, field := range optional {
		if _, ok := fields[field]; !ok {
			problems = append(problems, fmt.Sprintf("control %q %s optional field %q is not declared", operationID, label, field))
		}
	}
	for field, source := range fields {
		if strings.TrimSpace(source.From) == "" {
			problems = append(problems, fmt.Sprintf("control %q %s field %q has no input", operationID, label, field))
		}
		if !allowedTypes[source.Type] {
			problems = append(problems, fmt.Sprintf("control %q %s field %q has unknown type %q", operationID, label, field, source.Type))
		}
	}
	return problems
}

func validateTransportEventInputs(operation Operation, binding TransportBinding) []string {
	var problems []string
	for event, values := range binding.EventInputs {
		if !containsFold(operation.Events, event) {
			problems = append(problems, fmt.Sprintf("control %q event input %q is not a declared event", operation.ID, event))
		}
		for field := range values {
			_, isBody := binding.Body[field]
			if !isBody && !containsFold(binding.Params, field) {
				problems = append(problems, fmt.Sprintf("control %q event input %q sets undeclared body field or param %q", operation.ID, event, field))
			}
		}
	}
	if len(operation.Events) > 1 {
		for _, event := range operation.Events {
			if _, ok := binding.EventInputs[event]; !ok {
				problems = append(problems, fmt.Sprintf("control %q has multiple events but no input mapping for %q", operation.ID, event))
			}
		}
	}
	return problems
}

func (c *Contract) validateTransportFollowUp(operation Operation, binding TransportBinding) []string {
	if binding.FollowUp == nil {
		return nil
	}
	follow, ok := c.Operation(binding.FollowUp.Operation)
	if !ok {
		return []string{fmt.Sprintf("control %q follow-up names unknown operation %q", operation.ID, binding.FollowUp.Operation)}
	}
	if !follow.Transport.Supported {
		return []string{fmt.Sprintf("control %q follow-up operation %q is unsupported", operation.ID, binding.FollowUp.Operation)}
	}
	return nil
}

func pathPlaceholders(path string) []string {
	var placeholders []string
	for {
		start := strings.Index(path, "{")
		if start < 0 {
			return placeholders
		}
		end := strings.Index(path[start:], "}")
		if end < 0 {
			return placeholders
		}
		placeholders = append(placeholders, path[start+1:start+end])
		path = path[start+end+1:]
	}
}

// validateMeasurement keeps health thresholds inside their natural range. A
// rate above 1 can never fail; a negative rate can never pass.
func (c *Contract) validateMeasurement() []string {
	var problems []string
	measurement := c.Measurement
	if strings.TrimSpace(measurement.Description) == "" {
		problems = append(problems, "measurement.description is required")
	}
	if measurement.MinTurns <= 0 {
		problems = append(problems, "measurement.min_turns must be positive")
	}
	if measurement.MinCompactions < 0 {
		problems = append(problems, "measurement.min_compactions must be non-negative")
	}
	if measurement.MaxAvgTurnMS < 0 {
		problems = append(problems, "measurement.max_avg_turn_ms must be non-negative")
	}
	for name, value := range map[string]int64{
		"max_avg_first_token_ms": measurement.MaxAvgFirstTokenMS,
		"max_avg_generation_ms":  measurement.MaxAvgGenerationMS,
		"max_avg_tool_ms":        measurement.MaxAvgToolMS,
		"max_avg_settlement_ms":  measurement.MaxAvgSettlementMS,
	} {
		if value < 0 {
			problems = append(problems, "measurement."+name+" must be non-negative")
		}
	}
	if measurement.MaxTurnSampleMS < 0 {
		problems = append(problems, "measurement.max_turn_sample_ms must be non-negative")
	}
	if measurement.MaxAgeDays <= 0 {
		problems = append(problems, "measurement.max_age_days must be positive")
	}
	for name, value := range map[string]float64{
		"max_empty_completion_rate":   measurement.MaxEmptyCompletionRate,
		"max_unclassified_error_rate": measurement.MaxUnclassifiedErrorRate,
		"max_compaction_failure_rate": measurement.MaxCompactionFailureRate,
		"max_unmapped_value_rate":     measurement.MaxUnmappedValueRate,
		"min_cache_read_share":        measurement.MinCacheReadShare,
	} {
		if value < 0 || value > 1 {
			problems = append(problems, fmt.Sprintf("measurement.%s must be inside [0,1]", name))
		}
	}
	return problems
}

// validate enforces graph invariants. The checks are intentionally strict:
// unreachable states, nondeterminism and terminal transitions are defects, not
// stylistic choices, because a trace verifier depends on all three.
func (m *Machine) validate(name string) []string {
	var problems []string
	prefix := "machine " + name
	if m.Initial == "" {
		problems = append(problems, prefix+": initial state is required")
	}
	states := map[string]State{}
	for _, state := range m.States {
		if state.ID == "" {
			problems = append(problems, prefix+": state id is required")
			continue
		}
		if _, exists := states[state.ID]; exists {
			problems = append(problems, fmt.Sprintf("%s: duplicate state %q", prefix, state.ID))
			continue
		}
		states[state.ID] = state
	}
	if _, ok := states[m.Initial]; !ok && m.Initial != "" {
		problems = append(problems, fmt.Sprintf("%s: initial state %q is not declared", prefix, m.Initial))
	}
	events := map[string]bool{}
	for _, event := range m.Events {
		if event == "" || events[event] {
			problems = append(problems, fmt.Sprintf("%s: event ids must be non-empty and unique", prefix))
		}
		events[event] = true
	}
	edges := map[string]Transition{}
	outgoing := map[string]int{}
	usedEvents := map[string]bool{}
	for _, transition := range m.Transitions {
		key := transition.From + "\x00" + transition.Event
		if previous, exists := edges[key]; exists {
			problems = append(problems, fmt.Sprintf("%s: (%s,%s) is nondeterministic: %s and %s", prefix, transition.From, transition.Event, previous.To, transition.To))
		}
		edges[key] = transition
		if _, ok := states[transition.From]; !ok {
			problems = append(problems, fmt.Sprintf("%s: transition from unknown state %q", prefix, transition.From))
		}
		if _, ok := states[transition.To]; !ok {
			problems = append(problems, fmt.Sprintf("%s: transition to unknown state %q", prefix, transition.To))
		}
		if !events[transition.Event] {
			problems = append(problems, fmt.Sprintf("%s: transition uses undeclared event %q", prefix, transition.Event))
		}
		outgoing[transition.From]++
		usedEvents[transition.Event] = true
	}
	unused := make([]string, 0)
	for event := range events {
		if !usedEvents[event] {
			unused = append(unused, event)
		}
	}
	sort.Strings(unused)
	for _, event := range unused {
		problems = append(problems, fmt.Sprintf("%s: event %q is declared but never used", prefix, event))
	}
	for _, state := range m.States {
		if state.Terminal {
			if outgoing[state.ID] > 0 {
				problems = append(problems, fmt.Sprintf("%s: terminal state %q has outgoing transitions", prefix, state.ID))
			}
			continue
		}
		if outgoing[state.ID] == 0 {
			problems = append(problems, fmt.Sprintf("%s: non-terminal state %q has no outgoing transition", prefix, state.ID))
		}
	}
	problems = append(problems, m.unreachable(states, prefix)...)
	problems = append(problems, m.unableToTerminate(states, prefix)...)
	return problems
}

// unableToTerminate catches a live dead end: a state that can move but can never
// reach a terminal. That is a real defect for a run or a request, while a
// long-lived entity machine (a model lifecycle) may deliberately have no
// terminal, so the check only applies when the machine declares one.
func (m *Machine) unableToTerminate(states map[string]State, prefix string) []string {
	hasTerminal := false
	reverse := map[string][]string{}
	for _, state := range m.States {
		if state.Terminal {
			hasTerminal = true
		}
	}
	if !hasTerminal {
		return nil
	}
	for _, transition := range m.Transitions {
		reverse[transition.To] = append(reverse[transition.To], transition.From)
	}
	reaches := map[string]bool{}
	queue := make([]string, 0, len(states))
	for _, state := range m.States {
		if state.Terminal {
			reaches[state.ID] = true
			queue = append(queue, state.ID)
		}
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, previous := range reverse[current] {
			if reaches[previous] {
				continue
			}
			reaches[previous] = true
			queue = append(queue, previous)
		}
	}
	var problems []string
	for _, state := range m.States {
		if !reaches[state.ID] {
			problems = append(problems, fmt.Sprintf("%s: state %q cannot reach a terminal state", prefix, state.ID))
		}
	}
	return problems
}

func (m *Machine) unreachable(states map[string]State, prefix string) []string {
	reachable := map[string]bool{}
	if _, ok := states[m.Initial]; ok {
		queue := []string{m.Initial}
		reachable[m.Initial] = true
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			for _, transition := range m.Transitions {
				if transition.From != current || reachable[transition.To] {
					continue
				}
				reachable[transition.To] = true
				queue = append(queue, transition.To)
			}
		}
	}
	var problems []string
	for _, state := range m.States {
		if !reachable[state.ID] {
			problems = append(problems, fmt.Sprintf("%s: state %q is unreachable from %q", prefix, state.ID, m.Initial))
		}
	}
	return problems
}

// Walk applies events from the initial state. It returns a valid result only
// when every event has exactly one declared transition.
func (m *Machine) Walk(events []string) TraceResult {
	result := TraceResult{Machine: m.Initial, FinalState: m.Initial, Steps: make([]TraceStep, 0, len(events))}
	if _, ok := m.state(m.Initial); !ok {
		result.Error = fmt.Sprintf("initial state %q is not declared", m.Initial)
		return result
	}
	for index, event := range events {
		next, ok := m.next(result.FinalState, event)
		if !ok {
			result.Error = fmt.Sprintf("no transition from %q on %q", result.FinalState, event)
			return result
		}
		result.Steps = append(result.Steps, TraceStep{Index: index, From: result.FinalState, Event: event, To: next})
		result.FinalState = next
	}
	result.Valid = true
	return result
}

func (m *Machine) next(from, event string) (string, bool) {
	for _, transition := range m.Transitions {
		if transition.From == from && transition.Event == event {
			return transition.To, true
		}
	}
	return "", false
}

func (m *Machine) state(id string) (State, bool) {
	for _, state := range m.States {
		if state.ID == id {
			return state, true
		}
	}
	return State{}, false
}
