package harnesscontract

import (
	"math"
	"testing"
)

func TestReconcileComparesMeasuredAndQuotedCost(t *testing.T) {
	contract, _ := Load("")
	catalog := PriceCatalog{
		Currency: "USD",
		Models: map[string]Price{
			"opencode-go/deepseek": {InputPerMillion: 1, OutputPerMillion: 2},
			"gemma4:12b":           {InputPerMillion: 0, OutputPerMillion: 0},
		},
	}
	report := TelemetryReport{Models: []ModelTelemetry{
		{Model: "opencode-go/deepseek", Provider: "opencode-go", Turns: 1, Cost: 2, Usage: Usage{InputTokens: 1_000_000, OutputTokens: 500_000}},
		{Model: "ollama/gemma4:12b", Provider: "ollama", Turns: 1, Cost: 0, Usage: Usage{InputTokens: 1_000_000}},
	}}
	reconciliation := contract.Reconcile(report, catalog, 5)
	if reconciliation.Priced != 2 || reconciliation.Unpriced != 0 {
		t.Fatalf("priced = %d unpriced = %d", reconciliation.Priced, reconciliation.Unpriced)
	}
	// 1M input at $1 plus 500k output at $2 = $2, which matches the bill.
	if !reconciliation.Pass {
		t.Fatalf("reconciliation = %+v", reconciliation)
	}
	for _, model := range reconciliation.Models {
		if math.Abs(model.Delta) > 1e-9 {
			t.Fatalf("model %s delta = %f", model.Model, model.Delta)
		}
	}
}

func TestReconcileFailsOutsideToleranceAndSkipsUnpriced(t *testing.T) {
	contract, _ := Load("")
	catalog := PriceCatalog{
		Currency: "USD",
		Models:   map[string]Price{"priced": {InputPerMillion: 1, OutputPerMillion: 1}},
	}
	report := TelemetryReport{Models: []ModelTelemetry{
		{Model: "priced", Turns: 1, Cost: 4, Usage: Usage{InputTokens: 1_000_000}},
		{Model: "unpriced", Turns: 1, Cost: 9, Usage: Usage{InputTokens: 1_000_000}},
	}}
	reconciliation := contract.Reconcile(report, catalog, 10)
	if reconciliation.Pass {
		t.Fatalf("a 300%% delta must fail: %+v", reconciliation)
	}
	if reconciliation.Unpriced != 1 || reconciliation.Priced != 1 {
		t.Fatalf("priced = %d unpriced = %d", reconciliation.Priced, reconciliation.Unpriced)
	}
}

func TestReconcileReportsUnattributedSessionCost(t *testing.T) {
	contract, _ := Load("")
	reconciliation := contract.Reconcile(TelemetryReport{Models: []ModelTelemetry{
		{Model: "unknown", Turns: 0, Cost: 0.05},
	}}, PriceCatalog{}, 10)
	if reconciliation.Unpriced != 1 || reconciliation.UnpricedMeasuredCost != 0.05 {
		t.Fatalf("unattributed cost = %+v", reconciliation)
	}
	if !reconciliation.Pass {
		t.Fatal("an unpriced model must not fail the reconciliation")
	}
}

func TestPriceCatalogRejectsInvalidEntries(t *testing.T) {
	if err := (&PriceCatalog{Models: map[string]Price{"m": {InputPerMillion: -1}}}).Validate(); err == nil {
		t.Fatal("negative price must fail validation")
	}
	if err := (&PriceCatalog{Models: map[string]Price{"": {}}}).Validate(); err == nil {
		t.Fatal("empty model id must fail validation")
	}
}

func TestPriceCatalogAcceptsBareAndQualifiedKeys(t *testing.T) {
	catalog := PriceCatalog{Models: map[string]Price{"gemma4:12b": {InputPerMillion: 0}}}
	if _, ok := catalog.PriceFor("ollama/gemma4:12b", "ollama"); !ok {
		t.Fatal("bare model key must resolve from a qualified identity")
	}
	catalog.Models["opencode-go/deepseek"] = Price{InputPerMillion: 1}
	if _, ok := catalog.PriceFor("opencode-go/deepseek", "opencode-go"); !ok {
		t.Fatal("qualified key must resolve")
	}
}

func TestQuoteCostUsesCatalogCacheWritePrice(t *testing.T) {
	contract, _ := Load("")
	price := Price{InputPerMillion: 3, OutputPerMillion: 15, CacheWritePerMillion: 4}
	quote := contract.Behavior.QuoteCost(price, Usage{CacheWriteTokens: 1_000_000})
	if math.Abs(quote.CacheWriteCost-4) > 1e-9 {
		t.Fatalf("cache write cost = %f, want the catalog price", quote.CacheWriteCost)
	}
}
