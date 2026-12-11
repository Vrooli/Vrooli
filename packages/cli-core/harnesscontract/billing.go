package harnesscontract

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// PriceCatalog is the reviewed per-model price list a reconciliation uses. It
// is separate from the contract because prices belong to the provider, not to
// the harness, and they change on a different cadence.
type PriceCatalog struct {
	SchemaVersion string           `json:"schema_version"`
	Currency      string           `json:"currency"`
	Models        map[string]Price `json:"models"`
}

// LoadPriceCatalog reads a price catalog and validates its entries.
func LoadPriceCatalog(path string) (*PriceCatalog, error) {
	catalog, err := loadStrictJSON[PriceCatalog](path, "price catalog")
	if err != nil {
		return nil, err
	}
	if err := catalog.Validate(); err != nil {
		return nil, fmt.Errorf("invalid price catalog %s: %w", path, err)
	}
	return catalog, nil
}

// Validate rejects a catalog that cannot produce a meaningful quote: an empty
// model id or a negative price is a data defect, not a zero bill.
func (p *PriceCatalog) Validate() error {
	for model, price := range p.Models {
		if strings.TrimSpace(model) == "" {
			return fmt.Errorf("price catalog contains an empty model id")
		}
		if price.InputPerMillion < 0 || price.OutputPerMillion < 0 ||
			price.CachedInputPerMillion < 0 || price.CacheWritePerMillion < 0 {
			return fmt.Errorf("model %q has a negative price", model)
		}
	}
	return nil
}

// PriceFor finds a price by exact identity, then by the bare model id. A catalog
// may key either `provider/model` or `model`; both resolve to the same entry.
func (p *PriceCatalog) PriceFor(model, provider string) (Price, bool) {
	if p == nil {
		return Price{}, false
	}
	if price, ok := p.Models[model]; ok {
		return price, true
	}
	bare := model
	if provider = strings.TrimSpace(provider); provider != "" {
		bare = strings.TrimPrefix(bare, provider+"/")
	}
	if price, ok := p.Models[bare]; ok {
		return price, true
	}
	return Price{}, false
}

// ModelReconciliation compares one model's measured bill with the quote its
// measured usage produces under the catalog.
type ModelReconciliation struct {
	Model        string  `json:"model"`
	Turns        int     `json:"turns"`
	Usage        Usage   `json:"usage"`
	MeasuredCost float64 `json:"measured_cost"`
	QuotedCost   float64 `json:"quoted_cost"`
	Delta        float64 `json:"delta"`
	DeltaPercent float64 `json:"delta_percent"`
	Priced       bool    `json:"priced"`
}

// Reconciliation is the billing audit. Delta is the priced measured cost minus
// the quote, so a positive delta means the catalog understates the comparable
// bill. MeasuredCost covers every model, including unpriced ones, while the
// pass/fail verdict uses only the priced subset.
type Reconciliation struct {
	Currency             string                `json:"currency"`
	TolerancePercent     float64               `json:"tolerance_percent"`
	Models               []ModelReconciliation `json:"models"`
	MeasuredCost         float64               `json:"measured_cost"`
	PricedMeasuredCost   float64               `json:"priced_measured_cost"`
	UnpricedMeasuredCost float64               `json:"unpriced_measured_cost"`
	QuotedCost           float64               `json:"quoted_cost"`
	Delta                float64               `json:"delta"`
	DeltaPercent         float64               `json:"delta_percent"`
	Priced               int                   `json:"priced"`
	Unpriced             int                   `json:"unpriced"`
	Pass                 bool                  `json:"pass"`
}

// Reconcile compares measured session cost with the catalog quote. A model with
// no price is reported as unpriced rather than treated as a zero bill, and an
// unpriced model never makes the reconciliation fail: the catalog is incomplete,
// not the harness.
func (c *Contract) Reconcile(report TelemetryReport, catalog PriceCatalog, tolerancePercent float64) Reconciliation {
	result := Reconciliation{
		Currency:         strings.TrimSpace(catalog.Currency),
		TolerancePercent: tolerancePercent,
		Pass:             true,
	}
	for _, model := range report.Models {
		if model.Turns == 0 && model.Cost == 0 {
			continue
		}
		result.MeasuredCost += model.Cost
		price, ok := catalog.PriceFor(model.Model, model.Provider)
		entry := ModelReconciliation{
			Model: model.Model, Turns: model.Turns, Usage: model.Usage, MeasuredCost: model.Cost,
		}
		if !ok || model.Turns == 0 {
			// A model with cost but no turns is an unattributed session bill; it
			// is reported as unpriced rather than silently dropped.
			result.Unpriced++
			result.UnpricedMeasuredCost += model.Cost
			result.Models = append(result.Models, entry)
			continue
		}
		entry.Priced = true
		entry.QuotedCost = c.Behavior.QuoteCost(price, model.Usage).Total
		entry.Delta = entry.MeasuredCost - entry.QuotedCost
		if entry.MeasuredCost != 0 {
			entry.DeltaPercent = entry.Delta / entry.MeasuredCost * 100
		}
		result.Priced++
		result.PricedMeasuredCost += entry.MeasuredCost
		result.QuotedCost += entry.QuotedCost
		if math.Abs(entry.DeltaPercent) > tolerancePercent {
			result.Pass = false
		}
		result.Models = append(result.Models, entry)
	}
	result.Delta = result.PricedMeasuredCost - result.QuotedCost
	if result.PricedMeasuredCost != 0 {
		result.DeltaPercent = result.Delta / result.PricedMeasuredCost * 100
	}
	sort.Slice(result.Models, func(i, j int) bool { return result.Models[i].Model < result.Models[j].Model })
	return result
}
