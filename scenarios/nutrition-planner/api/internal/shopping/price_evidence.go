package shopping

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
)

type RecipePortion struct {
	Recipe   recipe.Recipe
	Portions string
}

type PriceCurrency struct {
	Code     string
	Exponent int
}

type RecipePriceEvidence struct {
	SubtotalMinor decimalx.Decimal
	// Currencies includes usable observations even when the subtotal is unknown.
	Currencies []PriceCurrency
	Digest     string
}

// AllocatedCost formats the complete ingredient estimate for the requested yield.
func (e RecipePriceEvidence) AllocatedCost() string {
	if len(e.Currencies) != 1 {
		return "unknown"
	}
	return formatPriceMinor(e.SubtotalMinor, e.Currencies[0])
}

// PriceRecipePortions returns evidence in request order, using one workspace
// observation read for the batch. A subtotal requires every derived ingredient
// to have a compatible price in the same currency and exponent.
func PriceRecipePortions(ctx context.Context, workspaceID string, requests []RecipePortion, repo cost.Repository, now time.Time) ([]RecipePriceEvidence, error) {
	byItem := make(map[string][]cost.Observation)
	if repo != nil && len(requests) > 0 {
		observations, err := repo.List(ctx, workspaceID, "")
		if err != nil {
			return nil, err
		}
		for _, observation := range observations {
			byItem[observation.ItemID] = append(byItem[observation.ItemID], observation)
		}
	}
	result := make([]RecipePriceEvidence, 0, len(requests))
	for _, request := range requests {
		evidence, err := priceRecipePortion(request, byItem, now)
		if err != nil {
			return nil, err
		}
		result = append(result, evidence)
	}
	return result, nil
}

type portionPriceInput struct {
	ItemID, Unit string
	Amount       decimalx.Decimal
	Offers       []cost.Package
}

func priceRecipePortion(request RecipePortion, byItem map[string][]cost.Observation, now time.Time) (RecipePriceEvidence, error) {
	item := request.Recipe
	occurrence := planning.Occurrence{RecipeID: item.ID, RecipeRevision: item.Revision, Quantity: request.Portions}
	lines := Derive(planning.Draft{Occurrences: []planning.Occurrence{occurrence}}, []recipe.Recipe{item}, nil)
	inputs := make([]portionPriceInput, 0, len(lines))
	currencies := make(map[PriceCurrency]struct{})
	subtotal := decimalx.KnownInt(0)
	priced := 0
	for _, line := range lines {
		input := portionPriceInput{ItemID: line.ItemID, Unit: line.Unit, Amount: line.Amount}
		positive, err := decimalx.Compare(line.Amount, decimalx.KnownInt(0))
		if err == nil && positive > 0 && line.ItemID != "" && line.Unit != "" {
			offers, seen := currentPriceOffers(line.Unit, byItem[line.ItemID], now)
			input.Offers = offers
			maps.Copy(currencies, seen)
			if len(seen) == 1 {
				calculated, err := cost.Calculate(cost.Requirement{ItemID: line.ItemID, Amount: line.Amount, Unit: line.Unit}, cost.Stock{Amount: decimalx.Unknown}, offers)
				if err != nil {
					return RecipePriceEvidence{}, err
				}
				if calculated.PriceKnown && !calculated.AllocatedMinorCost.IsUnknown() {
					subtotal, _ = decimalx.Add(subtotal, calculated.AllocatedMinorCost)
					priced++
				}
			}
		}
		inputs = append(inputs, input)
	}
	if len(lines) == 0 || priced != len(lines) || len(currencies) != 1 {
		subtotal = decimalx.Unknown
	}
	digest, err := json.Marshal(inputs)
	if err != nil {
		return RecipePriceEvidence{}, err
	}
	sum := sha256.Sum256(digest)
	return RecipePriceEvidence{
		SubtotalMinor: subtotal,
		Currencies: slices.SortedFunc(maps.Keys(currencies), func(a, b PriceCurrency) int {
			if order := cmp.Compare(a.Code, b.Code); order != 0 {
				return order
			}
			return cmp.Compare(a.Exponent, b.Exponent)
		}),
		Digest: hex.EncodeToString(sum[:]),
	}, nil
}

func currentPriceOffers(unit string, observations []cost.Observation, now time.Time) ([]cost.Package, map[PriceCurrency]struct{}) {
	var offers []cost.Package
	currencies := make(map[PriceCurrency]struct{})
	for _, offer := range observations {
		if !offer.Available || offer.MembershipRequired || offer.CouponRequired || offer.MinimumBuy != "" || offer.PackageUnit != unit || now.Before(offer.ObservedAt) || now.Sub(offer.ObservedAt) > 30*24*time.Hour || (!offer.ValidThrough.IsZero() && now.After(offer.ValidThrough)) {
			continue
		}
		currencies[PriceCurrency{Code: offer.Price.Currency, Exponent: offer.Price.Exponent}] = struct{}{}
		offers = append(offers, cost.Package{ID: offer.ID, ItemID: offer.ItemID, Amount: offer.PackageAmount, Unit: offer.PackageUnit, Price: offer.Price, Observed: offer.ObservedAt.UTC().Format(time.RFC3339Nano)})
	}
	return offers, currencies
}
