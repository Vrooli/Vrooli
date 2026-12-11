package harnesscontract

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Telemetry is normalized harness output, independent of the harness's storage
// format. A reader maps a concrete store (OpenCode's session database, a JSONL
// export, a test fixture) into these records; every measurement and calibration
// answer is computed from them, so the model cannot drift from the store.
type Telemetry struct {
	Sessions    []SessionRecord    `json:"sessions,omitempty"`
	Turns       []TurnRecord       `json:"turns,omitempty"`
	Compactions []CompactionRecord `json:"compactions,omitempty"`
}

// SessionRecord is one session's durable totals. It is the coarse view a
// dashboard needs before per-turn detail is available.
type SessionRecord struct {
	ID          string    `json:"id"`
	ParentID    string    `json:"parent_id,omitempty"`
	Agent       string    `json:"agent,omitempty"`
	Model       string    `json:"model,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	Cost        float64   `json:"cost,omitempty"`
	Usage       Usage     `json:"usage"`
	Compactions int       `json:"compactions,omitempty"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
}

// ToolCallRecord is one tool invocation observed in a transcript. Error is the
// tool's own message, not a synthesized classification.
type ToolCallRecord struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	ErrorType  string `json:"error_type,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// TurnPhases is the measured latency breakdown of one assistant turn. The
// phases are disjoint and ordered, so they add up to the turn duration (modulo
// clock granularity): the provider takes the turn to its first token, the model
// streams the response or tool call, tools execute (possibly in parallel), and
// the harness settles the turn.
//
// The breakdown is deliberately explicit instead of one latency number. "The
// turn was slow" is not actionable; "first token took 4.2s and tool handoff
// took 11s" names the layer to change.
type TurnPhases struct {
	FirstTokenMS int64 `json:"first_token_ms"`
	GenerationMS int64 `json:"generation_ms"`
	ToolMS       int64 `json:"tool_ms"`
	SettlementMS int64 `json:"settlement_ms"`
}

// LatencyBreakdown is the average of each turn phase over the measured samples.
type LatencyBreakdown struct {
	Samples      int   `json:"samples"`
	FirstTokenMS int64 `json:"first_token_ms"`
	GenerationMS int64 `json:"generation_ms"`
	ToolMS       int64 `json:"tool_ms"`
	SettlementMS int64 `json:"settlement_ms"`
}

// TurnRecord is one assistant turn: what the model emitted and what it cost.
type TurnRecord struct {
	SessionID       string           `json:"session_id,omitempty"`
	Agent           string           `json:"agent,omitempty"`
	Model           string           `json:"model,omitempty"`
	Provider        string           `json:"provider,omitempty"`
	FinishReason    string           `json:"finish_reason,omitempty"`
	Error           string           `json:"error,omitempty"`
	ErrorType       string           `json:"error_type,omitempty"`
	HasText         bool             `json:"has_text,omitempty"`
	HasToolCalls    bool             `json:"has_tool_calls,omitempty"`
	ToolCalls       []ToolCallRecord `json:"tool_calls,omitempty"`
	Usage           Usage            `json:"usage"`
	ReasoningTokens int              `json:"reasoning_tokens,omitempty"`
	Cost            float64          `json:"cost,omitempty"`
	DurationMS      int64            `json:"duration_ms,omitempty"`
	Phases          *TurnPhases      `json:"phases,omitempty"`
	At              time.Time        `json:"at,omitempty"`
}

// Empty reports whether the turn produced neither visible text nor a tool call.
// Reasoning alone is not a user-visible result.
func (t TurnRecord) Empty() bool {
	return !t.HasText && !t.HasToolCalls
}

// EmptyCompletion reports an empty turn that is not explained by an error. An
// errored turn with no content is a provider failure, not a model that stopped
// without answering; counting it as an empty completion blames the wrong layer.
func (t TurnRecord) EmptyCompletion() bool {
	if !t.Empty() {
		return false
	}
	if strings.TrimSpace(t.Error) != "" {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(t.FinishReason), "error")
}

// CompactionRecord is one context reduction. Failed and cancelled compactions
// are kept because a failing reducer silently degrades the next turn.
type CompactionRecord struct {
	SessionID string    `json:"session_id,omitempty"`
	Agent     string    `json:"agent,omitempty"`
	Model     string    `json:"model,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Status    string    `json:"status,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Error     string    `json:"error,omitempty"`
	ErrorType string    `json:"error_type,omitempty"`
	Usage     Usage     `json:"usage"`
	Cost      float64   `json:"cost,omitempty"`
	At        time.Time `json:"at,omitempty"`
}

// TotalInputTokens is every input token an accounting system prices: uncached
// input, cache reads and cache writes. A provider may report only some of them.
func (u Usage) TotalInputTokens() int {
	return u.InputTokens + u.CachedInputTokens + u.CacheWriteTokens
}

// CacheReadShare is the fraction of input tokens served from a cache.
func (u Usage) CacheReadShare() float64 {
	total := u.TotalInputTokens()
	if total <= 0 {
		return 0
	}
	return float64(u.CachedInputTokens) / float64(total)
}

// ModelTelemetry is the measured behaviour of one model identity.
type ModelTelemetry struct {
	Model              string            `json:"model"`
	Provider           string            `json:"provider,omitempty"`
	Agents             []string          `json:"agents,omitempty"`
	Sessions           int               `json:"sessions"`
	Turns              int               `json:"turns"`
	EmptyTurns         int               `json:"empty_turns"`
	ToolCalls          int               `json:"tool_calls"`
	ToolErrors         int               `json:"tool_errors"`
	Compactions        int               `json:"compactions"`
	CompactionFailures int               `json:"compaction_failures"`
	Usage              Usage             `json:"usage"`
	Cost               float64           `json:"cost"`
	TurnCost           float64           `json:"turn_cost"`
	TurnMS             int64             `json:"turn_ms,omitempty"`
	MaxTurnMS          int64             `json:"max_turn_ms,omitempty"`
	AvgTurnMS          int64             `json:"avg_turn_ms,omitempty"`
	LatencySamples     int               `json:"latency_samples,omitempty"`
	OutlierTurns       int               `json:"outlier_turns,omitempty"`
	CacheObserved      bool              `json:"cache_observed"`
	CacheReadShare     float64           `json:"cache_read_share"`
	Phases             LatencyBreakdown  `json:"phases,omitempty"`
	Errors             []CategorySummary `json:"errors,omitempty"`
	Judged             bool              `json:"judged"`

	// phaseTotals is the running sum behind Phases. It is not serialized: the
	// report exposes averages, while totals are only needed while aggregating.
	phaseTotals phaseAggregate
}

// phaseAggregate accumulates raw phase durations so all averages are computed
// once, after every sample is known.
type phaseAggregate struct {
	Samples      int
	FirstTokenMS int64
	GenerationMS int64
	ToolMS       int64
	SettlementMS int64
}

func (a *phaseAggregate) add(phases *TurnPhases) {
	if phases == nil {
		return
	}
	a.Samples++
	a.FirstTokenMS += phases.FirstTokenMS
	a.GenerationMS += phases.GenerationMS
	a.ToolMS += phases.ToolMS
	a.SettlementMS += phases.SettlementMS
}

func (a phaseAggregate) breakdown() LatencyBreakdown {
	if a.Samples <= 0 {
		return LatencyBreakdown{}
	}
	n := int64(a.Samples)
	return LatencyBreakdown{
		Samples:      a.Samples,
		FirstTokenMS: a.FirstTokenMS / n,
		GenerationMS: a.GenerationMS / n,
		ToolMS:       a.ToolMS / n,
		SettlementMS: a.SettlementMS / n,
	}
}

// CalibrationFinding is one measured deviation from a contract threshold.
type CalibrationFinding struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Owner    string `json:"owner"`
	Model    string `json:"model"`
	Message  string `json:"message"`
}

// UnmappedValue is a raw harness value the contract vocabulary does not
// declare. It is measured rather than discarded: an unmapped value is how the
// model silently drifts from what the harness actually emits.
type UnmappedValue struct {
	Kind    string   `json:"kind"`
	Value   string   `json:"value"`
	Count   int      `json:"count"`
	Samples []string `json:"samples,omitempty"`
}

// TelemetryReport is the answer a dashboard or Agent Manager reads: what
// happened, which layer failed, and whether observed behaviour matches the
// contract's stated assumptions.
type TelemetryReport struct {
	Sessions          int                  `json:"sessions"`
	Turns             int                  `json:"turns"`
	Compactions       int                  `json:"compactions"`
	Models            []ModelTelemetry     `json:"models"`
	Totals            ModelTelemetry       `json:"totals"`
	Errors            ErrorSummary         `json:"errors"`
	Unmapped          []UnmappedValue      `json:"unmapped,omitempty"`
	ExcludedSynthetic int                  `json:"excluded_synthetic,omitempty"`
	Agents            []DimensionTelemetry `json:"agents,omitempty"`
	Providers         []DimensionTelemetry `json:"providers,omitempty"`
	Trees             []DimensionTelemetry `json:"trees,omitempty"`
	Tools             []ToolTelemetry      `json:"tools,omitempty"`
	Permissions       PermissionTelemetry  `json:"permissions"`
	Calibration       []CalibrationFinding `json:"calibration,omitempty"`
	Pass              bool                 `json:"pass"`
}

// SummarizeTelemetry aggregates normalized records and calibrates the contract's
// behavioural assumptions against what the harness actually observed.
//
// Aggregation is deliberately additive and deterministic: totals come from
// turns and compactions (the priced events), sessions contribute identity and
// counts only. That prevents a session total and its turns being counted twice.
func (c *Contract) SummarizeTelemetry(telemetry Telemetry) TelemetryReport {
	a := newTelemetryAggregate(c, len(telemetry.Turns))
	for _, session := range telemetry.Sessions {
		a.addSession(session)
	}
	for _, turn := range telemetry.Turns {
		a.addTurn(turn)
	}
	for _, compaction := range telemetry.Compactions {
		a.addCompaction(compaction)
	}
	a.applyCompactionFallback(telemetry.Sessions)
	a.applyBilling(telemetry.Sessions)
	return a.report(telemetry)
}

// telemetryAggregate holds the running state of one aggregation. Keeping it in
// a type makes each rule small and makes the double-count guards explicit.
type telemetryAggregate struct {
	contract          *Contract
	models            map[string]*ModelTelemetry
	agents            map[string]map[string]bool
	sessionsSeen      map[string]map[string]bool
	observations      map[string][]Observation
	allObservations   []Observation
	turnCostBySession map[string]float64
	looseCostByModel  map[string]float64
	sessionIDs        map[string]bool
	allSessions       map[string]bool
	sliceCompactions  map[string]int
	unmapped          map[string]*UnmappedValue
}

func newTelemetryAggregate(contract *Contract, turns int) *telemetryAggregate {
	return &telemetryAggregate{
		contract:          contract,
		models:            map[string]*ModelTelemetry{},
		agents:            map[string]map[string]bool{},
		sessionsSeen:      map[string]map[string]bool{},
		observations:      map[string][]Observation{},
		allObservations:   make([]Observation, 0, turns),
		turnCostBySession: map[string]float64{},
		looseCostByModel:  map[string]float64{},
		sessionIDs:        map[string]bool{},
		allSessions:       map[string]bool{},
		sliceCompactions:  map[string]int{},
		unmapped:          map[string]*UnmappedValue{},
	}
}

func (a *telemetryAggregate) modelFor(model, provider string) (string, *ModelTelemetry) {
	key := telemetryModelKey(model, provider)
	entry, ok := a.models[key]
	if !ok {
		entry = &ModelTelemetry{Model: key, Provider: strings.TrimSpace(provider)}
		a.models[key] = entry
		a.agents[key] = map[string]bool{}
		a.sessionsSeen[key] = map[string]bool{}
	}
	return key, entry
}

func (a *telemetryAggregate) addAgent(key, agent string) {
	if agent = strings.TrimSpace(agent); agent != "" {
		a.agents[key][agent] = true
	}
}

// observe records one failure in both the model view and the global view.
func (a *telemetryAggregate) observe(key string, observation Observation) {
	a.observations[key] = append(a.observations[key], observation)
	a.allObservations = append(a.allObservations, observation)
}

func (a *telemetryAggregate) recordUnmapped(kind, value, sample string) {
	key := kind + "\x00" + normalizeObservedValue(value)
	entry, ok := a.unmapped[key]
	if !ok {
		entry = &UnmappedValue{Kind: kind, Value: value}
		a.unmapped[key] = entry
	}
	entry.Count++
	sample = truncate(strings.Join(strings.Fields(sample), " "), 160)
	if sample == "" || len(entry.Samples) >= maxSamplesPerCategory {
		return
	}
	for _, existing := range entry.Samples {
		if existing == sample {
			return
		}
	}
	entry.Samples = append(entry.Samples, sample)
}

func (a *telemetryAggregate) addSession(session SessionRecord) {
	key, entry := a.modelFor(session.Model, session.Provider)
	a.addAgent(key, session.Agent)
	if session.ID == "" {
		return
	}
	a.sessionIDs[session.ID] = true
	a.allSessions[session.ID] = true
	if !a.sessionsSeen[key][session.ID] {
		a.sessionsSeen[key][session.ID] = true
		entry.Sessions++
	}
}

// addPriced adds one priced event to a model. A cost whose session is known is
// accumulated for the session bill; an orphan cost stays on the model directly.
func (a *telemetryAggregate) addPriced(entry *ModelTelemetry, key, sessionID string, usage Usage, cost float64) {
	entry.Usage = addUsage(entry.Usage, usage)
	entry.TurnCost += cost
	if a.sessionIDs[sessionID] {
		a.turnCostBySession[sessionID] += cost
	} else {
		a.looseCostByModel[key] += cost
	}
	if usage.CachedInputTokens > 0 || usage.CacheWriteTokens > 0 {
		entry.CacheObserved = true
	}
}

func (a *telemetryAggregate) addTurn(turn TurnRecord) {
	key, entry := a.modelFor(turn.Model, turn.Provider)
	a.addAgent(key, turn.Agent)
	if turn.SessionID != "" {
		a.allSessions[turn.SessionID] = true
	}
	entry.Turns++
	entry.phaseTotals.add(turn.Phases)
	if turn.DurationMS > 0 {
		// A session may stay open for hours; that is not model latency. Bound
		// the sample and count the rest so the average stays honest.
		if limit := a.contract.Measurement.MaxTurnSampleMS; limit > 0 && turn.DurationMS > limit {
			entry.OutlierTurns++
		} else {
			entry.TurnMS += turn.DurationMS
			entry.LatencySamples++
			if turn.DurationMS > entry.MaxTurnMS {
				entry.MaxTurnMS = turn.DurationMS
			}
		}
	}
	if _, ok := a.contract.ObservedState(ObservedFinishReason, turn.FinishReason); !ok {
		a.recordUnmapped(ObservedFinishReason, turn.FinishReason, observationLabel(Observation{Error: turn.Error, FinishReason: turn.FinishReason}))
	}
	a.addPriced(entry, key, turn.SessionID, turn.Usage, turn.Cost)
	if turn.EmptyCompletion() {
		entry.EmptyTurns++
	}
	for _, call := range turn.ToolCalls {
		entry.ToolCalls++
		if _, ok := a.contract.ObservedState(ObservedToolStatus, call.Status); !ok {
			a.recordUnmapped(ObservedToolStatus, call.Status, call.Name+" "+call.Error)
		}
		if strings.EqualFold(strings.TrimSpace(call.Status), "error") {
			entry.ToolErrors++
		}
	}
	for _, observation := range turnObservations(turn) {
		a.observe(key, observation)
	}
}

func (a *telemetryAggregate) addCompaction(compaction CompactionRecord) {
	key, entry := a.modelFor(compaction.Model, compaction.Provider)
	a.addAgent(key, compaction.Agent)
	entry.Compactions++
	a.sliceCompactions[compaction.SessionID]++
	if _, ok := a.contract.ObservedState(ObservedCompactionStatus, compaction.Status); !ok {
		a.recordUnmapped(ObservedCompactionStatus, compaction.Status, observationLabel(Observation{Error: compaction.Error}))
	}
	a.addPriced(entry, key, compaction.SessionID, compaction.Usage, compaction.Cost)
	if strings.EqualFold(strings.TrimSpace(compaction.Status), "failed") {
		entry.CompactionFailures++
	}
	for _, observation := range compactionObservations(compaction) {
		a.observe(key, observation)
	}
}

// turnObservations is the single definition of the failure shapes one assistant
// turn contributes. The aggregator and the dimension views must agree on it.
func turnObservations(turn TurnRecord) []Observation {
	var observations []Observation
	if turn.EmptyCompletion() {
		observations = append(observations, Observation{Empty: true, HasToolCalls: turn.HasToolCalls, Agent: turn.Agent})
	}
	if strings.TrimSpace(turn.FinishReason) == "error" {
		observations = append(observations, Observation{Error: turn.Error, ErrorType: turn.ErrorType, FinishReason: "error", Agent: turn.Agent})
	}
	for _, call := range turn.ToolCalls {
		if !strings.EqualFold(strings.TrimSpace(call.Status), "error") {
			continue
		}
		observations = append(observations, Observation{Error: call.Error, ErrorType: call.ErrorType, Tool: call.Name, Agent: turn.Agent})
	}
	return observations
}

func compactionObservations(compaction CompactionRecord) []Observation {
	switch strings.ToLower(strings.TrimSpace(compaction.Status)) {
	case "failed":
		return []Observation{{Error: compaction.Error, ErrorType: compaction.ErrorType, Agent: compaction.Agent}}
	case "cancelled", "canceled":
		return []Observation{{Cancelled: true, Agent: compaction.Agent}}
	default:
		return nil
	}
}

// applyCompactionFallback uses a coarse session count only when the session has
// no detailed compaction rows, so the aggregate and the event stream cannot
// double count.
func (a *telemetryAggregate) applyCompactionFallback(sessions []SessionRecord) {
	applied := map[string]bool{}
	for _, session := range sessions {
		if session.Compactions == 0 || a.sliceCompactions[session.ID] > 0 || applied[session.ID] {
			continue
		}
		applied[session.ID] = true
		_, entry := a.modelFor(session.Model, session.Provider)
		entry.Compactions += session.Compactions
	}
}

// applyBilling uses the session total when present because a provider may leave
// per-message cost at zero while still charging at the session level. It falls
// back to the priced turns in that session, and keeps orphan turn cost on the
// model so no price disappears.
func (a *telemetryAggregate) applyBilling(sessions []SessionRecord) {
	billed := map[string]bool{}
	for _, session := range sessions {
		if session.ID != "" {
			if billed[session.ID] {
				continue
			}
			billed[session.ID] = true
		}
		cost := session.Cost
		if cost <= 0 {
			cost = a.turnCostBySession[session.ID]
		}
		_, entry := a.modelFor(session.Model, session.Provider)
		entry.Cost += cost
	}
	for key, cost := range a.looseCostByModel {
		if entry, ok := a.models[key]; ok {
			entry.Cost += cost
		}
	}
}

func (a *telemetryAggregate) report(telemetry Telemetry) TelemetryReport {
	report := TelemetryReport{
		Sessions:    len(a.allSessions),
		Turns:       len(telemetry.Turns),
		Compactions: len(telemetry.Compactions),
		Errors:      a.contract.Summarize(a.allObservations),
		Pass:        true,
	}
	keys := make([]string, 0, len(a.models))
	for key := range a.models {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry := a.models[key]
		agents := make([]string, 0, len(a.agents[key]))
		for agent := range a.agents[key] {
			agents = append(agents, agent)
		}
		sort.Strings(agents)
		entry.Agents = agents
		entry.CacheReadShare = entry.Usage.CacheReadShare()
		entry.Phases = entry.phaseTotals.breakdown()
		if entry.LatencySamples > 0 {
			entry.AvgTurnMS = entry.TurnMS / int64(entry.LatencySamples)
		}
		if summary := a.contract.Summarize(a.observations[key]); len(summary.Categories) > 0 {
			entry.Errors = summary.Categories
		}
		entry.Judged = a.contract.judged(*entry)
		report.Calibration = append(report.Calibration, a.contract.calibrate(*entry)...)
		report.Totals = mergeTotals(report.Totals, *entry)
		report.Models = append(report.Models, *entry)
	}
	report.Totals.CacheReadShare = report.Totals.Usage.CacheReadShare()
	report.Totals.CacheObserved = report.Totals.Usage.CachedInputTokens > 0 || report.Totals.Usage.CacheWriteTokens > 0
	report.Totals.Phases = report.Totals.phaseTotals.breakdown()
	if report.Totals.LatencySamples > 0 {
		report.Totals.AvgTurnMS = report.Totals.TurnMS / int64(report.Totals.LatencySamples)
	}
	report.Compactions = report.Totals.Compactions
	for _, kind := range []string{ObservedFinishReason, ObservedToolStatus, ObservedCompactionStatus} {
		entries := make([]UnmappedValue, 0)
		for _, entry := range a.unmapped {
			if entry.Kind == kind {
				entries = append(entries, *entry)
			}
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Value < entries[j].Value })
		report.Unmapped = append(report.Unmapped, entries...)
	}
	observedValues := len(telemetry.Turns) + report.Totals.ToolCalls + len(telemetry.Compactions)
	if finding := a.contract.judgeUnmapped(report, observedValues); finding != nil {
		report.Calibration = append(report.Calibration, *finding)
	}
	if finding := a.contract.judgeCompactions(report.Totals); finding != nil {
		report.Calibration = append(report.Calibration, *finding)
	}
	dimensions := a.contract.Dimensions(telemetry)
	report.Agents, report.Providers, report.Trees = dimensions.Agents, dimensions.Providers, dimensions.Trees
	report.Tools, report.Permissions = dimensions.Tools, dimensions.Permissions
	for _, finding := range report.Calibration {
		if finding.Severity == SeverityError {
			report.Pass = false
		}
	}
	return report
}

// calibrate judges one model against the contract thresholds. Each metric has
// its own sample floor: empty turns and cache reuse need enough turns, while
// compaction reliability needs enough compaction events. A new model is
// reported rather than failed on noise.
func (c *Contract) calibrate(model ModelTelemetry) []CalibrationFinding {
	if !model.Judged {
		return nil
	}
	measurement := c.Measurement
	var findings []CalibrationFinding
	add := func(severity, code, owner, message string) {
		findings = append(findings, CalibrationFinding{Severity: severity, Code: code, Owner: owner, Model: model.Model, Message: message})
	}

	if model.Turns >= measurement.MinTurns {
		if rate := ratio(model.EmptyTurns, model.Turns); rate > measurement.MaxEmptyCompletionRate {
			add(SeverityError, "empty_completion_rate", "model", fmt.Sprintf("%d empty turns out of %d (%.1f%%) exceeds the %.1f%% ceiling; the model is ending turns with neither content nor a tool call", model.EmptyTurns, model.Turns, rate*100, measurement.MaxEmptyCompletionRate*100))
		}
		if model.CacheObserved && model.CacheReadShare < measurement.MinCacheReadShare {
			add(SeverityWarning, "cache_efficiency", "provider", fmt.Sprintf("%.1f%% of input tokens were cache reads, below the %.1f%% floor; prompt caching is not being reused", model.CacheReadShare*100, measurement.MinCacheReadShare*100))
		}
		if measurement.MaxAvgTurnMS > 0 && model.LatencySamples > 0 && model.AvgTurnMS > measurement.MaxAvgTurnMS {
			add(SeverityWarning, "turn_latency", "harness", fmt.Sprintf("average turn is %dms, above the %dms ceiling; generation or prehook time is dominating", model.AvgTurnMS, measurement.MaxAvgTurnMS))
		}
		if model.Phases.Samples >= measurement.MinTurns {
			if ceiling := measurement.MaxAvgFirstTokenMS; ceiling > 0 && model.Phases.FirstTokenMS > ceiling {
				add(SeverityWarning, "first_token_latency", "provider", fmt.Sprintf("average first token takes %dms, above the %dms ceiling; provider prefill or queueing is dominating", model.Phases.FirstTokenMS, ceiling))
			}
			if ceiling := measurement.MaxAvgGenerationMS; ceiling > 0 && model.Phases.GenerationMS > ceiling {
				add(SeverityWarning, "generation_latency", "model", fmt.Sprintf("average generation takes %dms, above the %dms ceiling; output streaming is slow", model.Phases.GenerationMS, ceiling))
			}
			if ceiling := measurement.MaxAvgToolMS; ceiling > 0 && model.Phases.ToolMS > ceiling {
				add(SeverityWarning, "tool_latency", "harness", fmt.Sprintf("average tool execution takes %dms, above the %dms ceiling; tool calls are dominating the turn", model.Phases.ToolMS, ceiling))
			}
			if ceiling := measurement.MaxAvgSettlementMS; ceiling > 0 && model.Phases.SettlementMS > ceiling {
				add(SeverityWarning, "settlement_latency", "harness", fmt.Sprintf("average turn settlement takes %dms, above the %dms ceiling; post-tool harness work is dominating", model.Phases.SettlementMS, ceiling))
			}
		}
	}

	errorObservations := 0
	unclassified := 0
	for _, category := range model.Errors {
		errorObservations += category.Count
		if category.Category == c.ErrorTaxonomy.Default {
			unclassified += category.Count
		}
	}
	if rate := ratio(unclassified, errorObservations); errorObservations > 0 && rate > measurement.MaxUnclassifiedErrorRate {
		add(SeverityWarning, "unclassified_error_rate", "unknown", fmt.Sprintf("%d of %d errors (%.1f%%) fall through to %q; add signals to the taxonomy", unclassified, errorObservations, rate*100, c.ErrorTaxonomy.Default))
	}
	return findings
}

// judgeCompactions evaluates context reduction as a harness function rather
// than a per-model property: a failing reducer is a harness defect even when the
// compacted sessions did not record a model identity.
func (c *Contract) judgeCompactions(total ModelTelemetry) *CalibrationFinding {
	if total.Compactions == 0 || total.Compactions < c.Measurement.MinCompactions {
		return nil
	}
	rate := ratio(total.CompactionFailures, total.Compactions)
	if rate <= c.Measurement.MaxCompactionFailureRate {
		return nil
	}
	return &CalibrationFinding{
		Severity: SeverityError,
		Code:     "compaction_failure_rate",
		Owner:    "harness",
		Model:    "all",
		Message:  fmt.Sprintf("%d of %d compactions failed (%.1f%%); context reduction is not reliable", total.CompactionFailures, total.Compactions, rate*100),
	}
}

// judgeUnmapped reports values outside the declared vocabulary. It is advisory:
// a new provider value does not make a harness unhealthy, but it does mean the
// model is incomplete and should learn the value before it is trusted.
func (c *Contract) judgeUnmapped(report TelemetryReport, observed int) *CalibrationFinding {
	if observed <= 0 || len(report.Unmapped) == 0 {
		return nil
	}
	unmappedCount := 0
	for _, entry := range report.Unmapped {
		unmappedCount += entry.Count
	}
	rate := ratio(unmappedCount, observed)
	if rate <= c.Measurement.MaxUnmappedValueRate {
		return nil
	}
	return &CalibrationFinding{
		Severity: SeverityWarning,
		Code:     "unmapped_observed_value",
		Owner:    "contract",
		Model:    "all",
		Message:  fmt.Sprintf("%d of %d observed values (%.1f%%) are outside the declared vocabulary; add them to observed_values", unmappedCount, observed, rate*100),
	}
}

// judged reports whether the turn-based metrics have enough events.
func (c *Contract) judged(model ModelTelemetry) bool {
	return model.Turns >= c.Measurement.MinTurns
}

func telemetryModelKey(model, provider string) string {
	qualified, _ := NormalizeModelID(model, provider)
	if qualified == "" {
		return "unknown"
	}
	return qualified
}

func addUsage(left, right Usage) Usage {
	left.InputTokens += right.InputTokens
	left.CachedInputTokens += right.CachedInputTokens
	left.CacheWriteTokens += right.CacheWriteTokens
	left.OutputTokens += right.OutputTokens
	left.ReasoningTokens += right.ReasoningTokens
	return left
}

func mergeTotals(total, model ModelTelemetry) ModelTelemetry {
	total.Sessions += model.Sessions
	total.Turns += model.Turns
	total.EmptyTurns += model.EmptyTurns
	total.ToolCalls += model.ToolCalls
	total.ToolErrors += model.ToolErrors
	total.Compactions += model.Compactions
	total.CompactionFailures += model.CompactionFailures
	total.Usage = addUsage(total.Usage, model.Usage)
	total.Cost += model.Cost
	total.TurnCost += model.TurnCost
	total.TurnMS += model.TurnMS
	total.LatencySamples += model.LatencySamples
	total.OutlierTurns += model.OutlierTurns
	total.phaseTotals.Samples += model.phaseTotals.Samples
	total.phaseTotals.FirstTokenMS += model.phaseTotals.FirstTokenMS
	total.phaseTotals.GenerationMS += model.phaseTotals.GenerationMS
	total.phaseTotals.ToolMS += model.phaseTotals.ToolMS
	total.phaseTotals.SettlementMS += model.phaseTotals.SettlementMS
	if model.MaxTurnMS > total.MaxTurnMS {
		total.MaxTurnMS = model.MaxTurnMS
	}
	total.CacheObserved = total.CacheObserved || model.CacheObserved
	return total
}

func ratio(part, whole int) float64 {
	if whole <= 0 {
		return 0
	}
	return float64(part) / float64(whole)
}
