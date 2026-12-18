package harnesscontract

import (
	"sort"
	"strings"
)

// DimensionTelemetry is one non-model view of the same measured events: an
// agent, a provider, or a subagent tree rooted at a session.
type DimensionTelemetry struct {
	Name               string            `json:"name"`
	Sessions           int               `json:"sessions,omitempty"`
	Turns              int               `json:"turns"`
	EmptyTurns         int               `json:"empty_turns,omitempty"`
	ToolCalls          int               `json:"tool_calls,omitempty"`
	ToolErrors         int               `json:"tool_errors,omitempty"`
	Compactions        int               `json:"compactions,omitempty"`
	CompactionFailures int               `json:"compaction_failures,omitempty"`
	Cost               float64           `json:"cost,omitempty"`
	Usage              Usage             `json:"usage"`
	CacheReadShare     float64           `json:"cache_read_share,omitempty"`
	AvgTurnMS          int64             `json:"avg_turn_ms,omitempty"`
	Phases             LatencyBreakdown  `json:"phases,omitempty"`
	Errors             []CategorySummary `json:"errors,omitempty"`
}

// ToolTelemetry is the failure and latency profile of one tool name.
type ToolTelemetry struct {
	Name      string            `json:"name"`
	Calls     int               `json:"calls"`
	Errors    int               `json:"errors"`
	ErrorRate float64           `json:"error_rate"`
	TotalMS   int64             `json:"total_ms,omitempty"`
	AvgMS     int64             `json:"avg_ms,omitempty"`
	MaxMS     int64             `json:"max_ms,omitempty"`
	ErrorsBy  []CategorySummary `json:"error_categories,omitempty"`
}

// PermissionTelemetry aggregates permission-denied observations.
type PermissionTelemetry struct {
	Denied  int            `json:"denied"`
	ByAgent map[string]int `json:"by_agent,omitempty"`
	ByTool  map[string]int `json:"by_tool,omitempty"`
}

// TelemetryDimensions is the complete non-model aggregation.
type TelemetryDimensions struct {
	Agents      []DimensionTelemetry `json:"agents,omitempty"`
	Providers   []DimensionTelemetry `json:"providers,omitempty"`
	Trees       []DimensionTelemetry `json:"trees,omitempty"`
	Tools       []ToolTelemetry      `json:"tools,omitempty"`
	Permissions PermissionTelemetry  `json:"permissions"`
}

type dimensionAgg struct {
	name          string
	sessions      map[string]bool
	turns         int
	emptyTurns    int
	toolCalls     int
	toolErrors    int
	compactions   int
	compFailures  int
	cost          float64
	usage         Usage
	turnMS        int64
	latencySample int
	phaseTotals   phaseAggregate
	observations  []Observation
}

func newDimension(name string) *dimensionAgg {
	return &dimensionAgg{name: name, sessions: map[string]bool{}}
}

func (a *dimensionAgg) addTurn(turn TurnRecord, includeCost bool, maxSampleMS int64) {
	if turn.SessionID != "" {
		a.sessions[turn.SessionID] = true
	}
	a.turns++
	a.usage = addUsage(a.usage, turn.Usage)
	if includeCost {
		a.cost += turn.Cost
	}
	if turn.DurationMS > 0 && (maxSampleMS <= 0 || turn.DurationMS <= maxSampleMS) {
		a.turnMS += turn.DurationMS
		a.latencySample++
	}
	if turn.EmptyCompletion() {
		a.emptyTurns++
	}
	a.phaseTotals.add(turn.Phases)
	for _, call := range turn.ToolCalls {
		a.toolCalls++
		if strings.EqualFold(strings.TrimSpace(call.Status), "error") {
			a.toolErrors++
		}
	}
	a.observations = append(a.observations, turnObservations(turn)...)
}

func (a *dimensionAgg) addCompaction(compaction CompactionRecord, includeCost bool) {
	if compaction.SessionID != "" {
		a.sessions[compaction.SessionID] = true
	}
	a.compactions++
	if includeCost {
		a.cost += compaction.Cost
	}
	a.usage = addUsage(a.usage, compaction.Usage)
	if strings.EqualFold(strings.TrimSpace(compaction.Status), "failed") {
		a.compFailures++
	}
	a.observations = append(a.observations, compactionObservations(compaction)...)
}

func (a *dimensionAgg) finish(c *Contract) DimensionTelemetry {
	out := DimensionTelemetry{
		Name: a.name, Sessions: len(a.sessions), Turns: a.turns, EmptyTurns: a.emptyTurns,
		ToolCalls: a.toolCalls, ToolErrors: a.toolErrors, Compactions: a.compactions,
		CompactionFailures: a.compFailures, Cost: a.cost, Usage: a.usage,
		CacheReadShare: a.usage.CacheReadShare(), Phases: a.phaseTotals.breakdown(),
	}
	if a.latencySample > 0 {
		out.AvgTurnMS = a.turnMS / int64(a.latencySample)
	}
	if summary := c.Summarize(a.observations); len(summary.Categories) > 0 {
		out.Errors = summary.Categories
	}
	return out
}

type toolAgg struct {
	name         string
	calls        int
	errors       int
	totalMS      int64
	maxMS        int64
	samples      int
	observations []Observation
}

func (a *toolAgg) finish(c *Contract) ToolTelemetry {
	out := ToolTelemetry{Name: a.name, Calls: a.calls, Errors: a.errors, TotalMS: a.totalMS, MaxMS: a.maxMS}
	if a.calls > 0 {
		out.ErrorRate = float64(a.errors) / float64(a.calls)
	}
	if a.samples > 0 {
		out.AvgMS = a.totalMS / int64(a.samples)
	}
	if summary := c.Summarize(a.observations); len(summary.Categories) > 0 {
		out.ErrorsBy = summary.Categories
	}
	return out
}

// Dimensions aggregates the same normalized telemetry by agent, provider, tool
// and subagent tree. It is deliberately a second pass: a dimension does not
// change the authoritative model or session bill.
func (c *Contract) Dimensions(telemetry Telemetry) TelemetryDimensions {
	builder := &dimensionsBuilder{
		contract: c, agents: map[string]*dimensionAgg{}, providers: map[string]*dimensionAgg{},
		trees: map[string]*dimensionAgg{}, tools: map[string]*toolAgg{},
	}
	parent := map[string]string{}
	for _, session := range telemetry.Sessions {
		if session.ID != "" {
			parent[session.ID] = session.ParentID
		}
	}
	roots := map[string]string{}
	var rootOf func(string) string
	rootOf = func(id string) string {
		if root, ok := roots[id]; ok {
			return root
		}
		path := []string{}
		seen := map[string]bool{}
		current := id
		for current != "" {
			if seen[current] {
				break
			}
			seen[current] = true
			path = append(path, current)
			next := parent[current]
			if next == "" {
				break
			}
			current = next
		}
		root := current
		if root == "" && len(path) > 0 {
			root = path[len(path)-1]
		}
		for _, item := range path {
			roots[item] = root
		}
		return root
	}
	turnCost := map[string]float64{}
	for _, turn := range telemetry.Turns {
		turnCost[turn.SessionID] += turn.Cost
	}
	for _, compaction := range telemetry.Compactions {
		turnCost[compaction.SessionID] += compaction.Cost
	}
	for _, session := range telemetry.Sessions {
		root := rootOf(session.ID)
		if root == "" {
			root = session.ID
		}
		tree := builder.tree(root)
		if session.ID != "" {
			tree.sessions[session.ID] = true
		}
		cost := session.Cost
		if cost <= 0 {
			cost = turnCost[session.ID]
		}
		tree.cost += cost
	}
	for _, turn := range telemetry.Turns {
		builder.agent(nameOrUnknown(turn.Agent)).addTurn(turn, true, c.Measurement.MaxTurnSampleMS)
		builder.provider(nameOrUnknown(turn.Provider)).addTurn(turn, true, c.Measurement.MaxTurnSampleMS)
		root := rootOf(turn.SessionID)
		if root == "" {
			root = nameOrUnknown(turn.SessionID)
		}
		builder.tree(root).addTurn(turn, false, c.Measurement.MaxTurnSampleMS)
		builder.observations = append(builder.observations, turnObservations(turn)...)
		for _, call := range turn.ToolCalls {
			tool := builder.tool(nameOrUnknown(call.Name))
			tool.calls++
			if call.DurationMS > 0 {
				tool.totalMS += call.DurationMS
				tool.samples++
				if call.DurationMS > tool.maxMS {
					tool.maxMS = call.DurationMS
				}
			}
			if strings.EqualFold(strings.TrimSpace(call.Status), "error") {
				tool.errors++
				tool.observations = append(tool.observations, Observation{
					Error: call.Error, ErrorType: call.ErrorType, Tool: call.Name, Agent: turn.Agent,
				})
			}
		}
	}
	for _, compaction := range telemetry.Compactions {
		builder.agent(nameOrUnknown(compaction.Agent)).addCompaction(compaction, true)
		builder.provider(nameOrUnknown(compaction.Provider)).addCompaction(compaction, true)
		root := rootOf(compaction.SessionID)
		if root == "" {
			root = nameOrUnknown(compaction.SessionID)
		}
		builder.tree(root).addCompaction(compaction, false)
		builder.observations = append(builder.observations, compactionObservations(compaction)...)
	}
	return builder.finish()
}

type dimensionsBuilder struct {
	contract     *Contract
	agents       map[string]*dimensionAgg
	providers    map[string]*dimensionAgg
	trees        map[string]*dimensionAgg
	tools        map[string]*toolAgg
	observations []Observation
}

func (b *dimensionsBuilder) agent(name string) *dimensionAgg {
	return lookupDimension(b.agents, name)
}
func (b *dimensionsBuilder) provider(name string) *dimensionAgg {
	return lookupDimension(b.providers, name)
}
func (b *dimensionsBuilder) tree(name string) *dimensionAgg {
	return lookupDimension(b.trees, name)
}
func (b *dimensionsBuilder) tool(name string) *toolAgg {
	entry := b.tools[name]
	if entry == nil {
		entry = &toolAgg{name: name}
		b.tools[name] = entry
	}
	return entry
}

func lookupDimension(values map[string]*dimensionAgg, name string) *dimensionAgg {
	entry := values[name]
	if entry == nil {
		entry = newDimension(name)
		values[name] = entry
	}
	return entry
}

func (b *dimensionsBuilder) finish() TelemetryDimensions {
	out := TelemetryDimensions{Permissions: PermissionTelemetry{ByAgent: map[string]int{}, ByTool: map[string]int{}}}
	for _, entry := range b.agents {
		out.Agents = append(out.Agents, entry.finish(b.contract))
	}
	for _, entry := range b.providers {
		out.Providers = append(out.Providers, entry.finish(b.contract))
	}
	for _, entry := range b.trees {
		out.Trees = append(out.Trees, entry.finish(b.contract))
	}
	for _, entry := range b.tools {
		out.Tools = append(out.Tools, entry.finish(b.contract))
	}
	sortDimensions(out.Agents)
	sortDimensions(out.Providers)
	sortDimensions(out.Trees)
	sort.SliceStable(out.Tools, func(i, j int) bool {
		if out.Tools[j].Calls != out.Tools[i].Calls {
			return out.Tools[j].Calls < out.Tools[i].Calls
		}
		return out.Tools[i].Name < out.Tools[j].Name
	})
	for _, observation := range b.observations {
		classification := b.contract.Classify(observation)
		if classification.Category != "permission_denied" {
			continue
		}
		out.Permissions.Denied++
		if agent := strings.TrimSpace(observation.Agent); agent != "" {
			out.Permissions.ByAgent[agent]++
		}
		if tool := strings.TrimSpace(observation.Tool); tool != "" {
			out.Permissions.ByTool[tool]++
		}
	}
	return out
}

func sortDimensions(values []DimensionTelemetry) {
	sort.Slice(values, func(i, j int) bool { return values[i].Name < values[j].Name })
}

func nameOrUnknown(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return "unknown"
}
