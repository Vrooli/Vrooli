package harnesscontract

import "math"

// ContextInput is the state of one planned model turn.
type ContextInput struct {
	WindowTokens  int `json:"window_tokens"`
	SystemTokens  int `json:"system_tokens"`
	ToolCount     int `json:"tool_count"`
	MessageTokens int `json:"message_tokens"`
	OutputTokens  int `json:"output_tokens"`
}

// ContextPlan is the answer higher layers plan against: whether the next turn
// fits, when compaction must happen, and what it costs.
type ContextPlan struct {
	WindowTokens       int     `json:"window_tokens"`
	UsableTokens       int     `json:"usable_tokens"`
	UsedTokens         int     `json:"used_tokens"`
	ReservedOutput     int     `json:"reserved_output_tokens"`
	ToolSchemaTokens   int     `json:"tool_schema_tokens"`
	Utilization        float64 `json:"utilization"`
	TriggerTokens      int     `json:"trigger_tokens"`
	TargetTokens       int     `json:"target_tokens"`
	NeedsCompaction    bool    `json:"needs_compaction"`
	TokensToDrop       int     `json:"tokens_to_drop"`
	CompactionOverhead int     `json:"compaction_overhead_tokens"`
	CompressionMethod  string  `json:"compression_method,omitempty"`
	Fits               bool    `json:"fits"`
}

// Price is the provider's per-million-token price for one model. A zero cache
// price falls back to the behavior model's declared multiplier.
type Price struct {
	InputPerMillion       float64 `json:"input_per_million"`
	OutputPerMillion      float64 `json:"output_per_million"`
	CachedInputPerMillion float64 `json:"cached_input_per_million,omitempty"`
	CacheWritePerMillion  float64 `json:"cache_write_per_million,omitempty"`
}

// Usage is one request's measured token counts.
//
// The three input counts are disjoint: InputTokens is input that was neither
// read from nor written to a cache. OpenCode stores them this way (input,
// cache.read, cache.write), and pricing them additively is the only model that
// reproduces a measured bill. A caller that has a provider's prompt_tokens
// (which includes cached tokens) must subtract the cache counts before building
// a Usage.
type Usage struct {
	InputTokens       int `json:"input_tokens"`
	CachedInputTokens int `json:"cached_input_tokens"`
	CacheWriteTokens  int `json:"cache_write_tokens,omitempty"`
	OutputTokens      int `json:"output_tokens"`
	ReasoningTokens   int `json:"reasoning_tokens,omitempty"`
}

// CostQuote separates the priced components so a caller can attribute a bill.
// Baseline is what the same request would cost with no caching at all.
type CostQuote struct {
	InputCost       float64 `json:"input_cost"`
	CachedInputCost float64 `json:"cached_input_cost"`
	CacheWriteCost  float64 `json:"cache_write_cost"`
	OutputCost      float64 `json:"output_cost"`
	Total           float64 `json:"total"`
	Baseline        float64 `json:"baseline"`
	Savings         float64 `json:"savings"`
	SavingsPercent  float64 `json:"savings_percent"`
}

// PlanContext computes the context budget. The tool-schema cost is included
// because it is carried in every request; ignoring it is how a local model
// silently overflows after one turn.
func (b Behavior) PlanContext(input ContextInput) ContextPlan {
	context := b.Context
	if input.WindowTokens <= 0 {
		return ContextPlan{}
	}
	toolTokens := input.ToolCount * context.DefaultToolSchemaTokens
	reserved := int(math.Ceil(float64(input.WindowTokens) * context.ReserveOutputRatio))
	if input.OutputTokens > reserved {
		reserved = input.OutputTokens
	}
	usable := input.WindowTokens - reserved
	used := input.SystemTokens + input.MessageTokens + toolTokens
	trigger := int(math.Floor(float64(usable) * context.CompactionTriggerRatio))
	target := int(math.Floor(float64(usable) * context.CompactionTargetRatio))
	plan := ContextPlan{
		WindowTokens:     input.WindowTokens,
		UsableTokens:     usable,
		UsedTokens:       used,
		ReservedOutput:   reserved,
		ToolSchemaTokens: toolTokens,
		TriggerTokens:    trigger,
		TargetTokens:     target,
		Fits:             used <= usable,
	}
	if usable > 0 {
		plan.Utilization = float64(used) / float64(usable)
	}
	plan.CompressionMethod = b.Compression.Technique
	if used > trigger {
		plan.NeedsCompaction = true
		plan.TokensToDrop = used - target
		if plan.TokensToDrop < 0 {
			plan.TokensToDrop = 0
		}
		plan.CompactionOverhead = int(math.Ceil(float64(used) * context.CompactionOverheadRatio))
	}
	return plan
}

// QuoteCost prices one usage against one price. The three input buckets are
// disjoint, so every bucket is priced directly; a cache write is billed at the
// declared write multiplier, which is why ignoring it understates a first turn.
func (b Behavior) QuoteCost(price Price, usage Usage) CostQuote {
	uncached := atLeast(usage.InputTokens, 0)
	cached := atLeast(usage.CachedInputTokens, 0)
	written := atLeast(usage.CacheWriteTokens, 0)
	cachedPrice := price.CachedInputPerMillion
	if cachedPrice <= 0 {
		cachedPrice = price.InputPerMillion * b.Pricing.CacheReadMultiplier
	}
	writePrice := price.CacheWritePerMillion
	if writePrice <= 0 {
		writePrice = price.InputPerMillion * b.Pricing.CacheWriteMultiplier
	}
	quote := CostQuote{
		InputCost:       perMillion(uncached, price.InputPerMillion),
		CachedInputCost: perMillion(cached, cachedPrice),
		CacheWriteCost:  perMillion(written, writePrice),
		OutputCost:      perMillion(usage.OutputTokens, price.OutputPerMillion),
	}
	quote.Total = quote.InputCost + quote.CachedInputCost + quote.CacheWriteCost + quote.OutputCost
	quote.Baseline = perMillion(uncached+cached+written, price.InputPerMillion) + quote.OutputCost
	quote.Savings = quote.Baseline - quote.Total
	if quote.Baseline > 0 {
		quote.SavingsPercent = quote.Savings / quote.Baseline * 100
	}
	return quote
}

func atLeast(value, floor int) int {
	if value < floor {
		return floor
	}
	return value
}

func perMillion(tokens int, price float64) float64 {
	return float64(tokens) / 1_000_000 * price
}
