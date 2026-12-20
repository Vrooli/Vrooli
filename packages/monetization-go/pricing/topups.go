package pricing

import (
	"sort"
	"strings"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// AmountRange bounds a customer-chosen top-up in minor currency units.
type AmountRange struct {
	MinCents     int64 `json:"min_cents"`
	MaxCents     int64 `json:"max_cents"`
	StepCents    int64 `json:"step_cents"`
	DefaultCents int64 `json:"default_cents"`
}

// Accepts reports whether cents is within the range and on a step.
func (r AmountRange) Accepts(cents int64) bool {
	return r.StepCents > 0 && cents >= r.MinCents && cents <= r.MaxCents && (cents-r.MinCents)%r.StepCents == 0
}

// TopUpOption is one purchasable credit top-up: a fixed pack, or a
// customer-chosen amount when Variable is set.
type TopUpOption struct {
	PriceID  string `json:"price_id"`
	Name     string `json:"name"`
	Currency string `json:"currency"` // upper-case ISO 4217
	// Cents is the fixed price, or the suggested amount for a variable option.
	Cents    int64        `json:"cents"`
	Variable *AmountRange `json:"variable,omitempty"`
	// DisplayCreditsPerCent converts a paid amount into displayed credits.
	DisplayCreditsPerCent float64 `json:"display_credits_per_cent"`
	CreditLabel           string  `json:"credit_label"`
	TestMode              bool    `json:"test_mode,omitempty"`
}

// TopUpOptions projects the display-enabled credit top-ups an app may sell:
// the variable option first, then fixed packs by ascending amount. Entries
// with an unusable price, currency or range are left out rather than shown.
func TopUpOptions(pricing *shared.PricingOverview) []TopUpOption {
	options := []TopUpOption{}
	bundle := pricing.GetBundle()
	if bundle.GetCreditsPerUsd() <= 0 {
		return options
	}
	multiplier := bundle.GetDisplayCreditsMultiplier()
	if multiplier <= 0 {
		multiplier = 1
	}
	label := strings.TrimSpace(bundle.GetDisplayCreditsLabel())
	if label == "" {
		label = "credits"
	}
	perCent := float64(bundle.GetCreditsPerUsd()) / 100 * multiplier
	for _, p := range pricing.GetCreditTopups() {
		if !p.GetDisplayEnabled() || p.GetKind() != shared.PlanKind_PLAN_KIND_CREDITS_TOPUP || strings.TrimSpace(p.GetPlanName()) == "" || strings.TrimSpace(p.GetStripePriceId()) == "" {
			continue
		}
		currency := strings.ToUpper(strings.TrimSpace(p.GetCurrency()))
		if len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			continue
		}
		option := TopUpOption{PriceID: p.GetStripePriceId(), Name: p.GetPlanName(), Currency: currency, Cents: p.GetAmountCents(), DisplayCreditsPerCent: perCent, CreditLabel: label, TestMode: bundle.GetEnvironment() == "test"}
		if p.GetIsVariableAmount() {
			r := p.GetVariableAmount()
			if r == nil {
				continue
			}
			bounds := AmountRange{MinCents: r.GetMinCents(), MaxCents: r.GetMaxCents(), StepCents: r.GetStepCents(), DefaultCents: r.GetDefaultCents()}
			if bounds.MinCents <= 0 || bounds.MaxCents < bounds.MinCents || !bounds.Accepts(bounds.DefaultCents) {
				continue
			}
			option.Variable, option.Cents = &bounds, bounds.DefaultCents
		} else if option.Cents <= 0 {
			continue
		}
		options = append(options, option)
	}
	sort.SliceStable(options, func(i, j int) bool {
		if (options[i].Variable != nil) != (options[j].Variable != nil) {
			return options[i].Variable != nil
		}
		return options[i].Cents < options[j].Cents
	})
	return options
}
