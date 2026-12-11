package harnesscontract

import (
	"math"
	"testing"
)

func TestPlanContextIncludesToolSchemasAndCompactsAtTheTrigger(t *testing.T) {
	contract, _ := Load("")
	plan := contract.Behavior.PlanContext(ContextInput{
		WindowTokens:  20000,
		SystemTokens:  8000,
		ToolCount:     10,
		MessageTokens: 9000,
		OutputTokens:  1000,
	})
	if plan.ToolSchemaTokens != 3500 {
		t.Fatalf("tool schema tokens = %d", plan.ToolSchemaTokens)
	}
	if plan.UsedTokens != 20500 {
		t.Fatalf("used = %d", plan.UsedTokens)
	}
	if plan.Fits {
		t.Fatal("expected the plan not to fit")
	}
	if !plan.NeedsCompaction {
		t.Fatal("expected compaction")
	}
	if plan.TokensToDrop <= 0 {
		t.Fatalf("tokens to drop = %d", plan.TokensToDrop)
	}
	if plan.CompressionMethod != contract.Behavior.Compression.Technique {
		t.Fatalf("compression method = %q", plan.CompressionMethod)
	}
}

func TestPlanContextSmallPromptFits(t *testing.T) {
	contract, _ := Load("")
	plan := contract.Behavior.PlanContext(ContextInput{WindowTokens: 128000, SystemTokens: 4000, ToolCount: 8, MessageTokens: 20000, OutputTokens: 4000})
	if !plan.Fits || plan.NeedsCompaction {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if math.Abs(plan.Utilization-0.2463) > 0.002 {
		t.Fatalf("utilization = %f", plan.Utilization)
	}
}

func TestQuoteCostAttributesCacheSavings(t *testing.T) {
	contract, _ := Load("")
	price := Price{InputPerMillion: 3, OutputPerMillion: 15}
	// 200k uncached + 800k cache reads is the same 1M-token prompt the
	// telemetry model stores; the buckets are disjoint.
	quote := contract.Behavior.QuoteCost(price, Usage{InputTokens: 200_000, CachedInputTokens: 800_000, OutputTokens: 100_000})
	if math.Abs(quote.InputCost-0.6) > 1e-9 {
		t.Fatalf("input cost = %f", quote.InputCost)
	}
	if math.Abs(quote.CachedInputCost-0.24) > 1e-9 {
		t.Fatalf("cached input cost = %f", quote.CachedInputCost)
	}
	if math.Abs(quote.OutputCost-1.5) > 1e-9 {
		t.Fatalf("output cost = %f", quote.OutputCost)
	}
	if math.Abs(quote.Savings-2.16) > 0.001 {
		t.Fatalf("savings = %f", quote.Savings)
	}
}

func TestQuoteCostPricesCacheWrites(t *testing.T) {
	contract, _ := Load("")
	price := Price{InputPerMillion: 3, OutputPerMillion: 15}
	quote := contract.Behavior.QuoteCost(price, Usage{CacheWriteTokens: 1_000_000})
	// A cache write costs the input price times the declared write multiplier.
	wantWrite := 3 * contract.Behavior.Pricing.CacheWriteMultiplier
	if math.Abs(quote.CacheWriteCost-wantWrite) > 1e-9 {
		t.Fatalf("cache write cost = %f, want %f", quote.CacheWriteCost, wantWrite)
	}
	if math.Abs(quote.Baseline-3) > 1e-9 {
		t.Fatalf("baseline = %f", quote.Baseline)
	}
	if quote.Savings >= 0 {
		t.Fatalf("a cache write above the input price must reduce savings, got %f", quote.Savings)
	}
}
