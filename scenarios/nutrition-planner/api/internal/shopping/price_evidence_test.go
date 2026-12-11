package shopping

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/money"
	"nutrition-planner/internal/recipe"
)

type workspacePriceRead struct {
	testing      *testing.T
	observations []cost.Observation
	reads        int
	err          error
}

func (r *workspacePriceRead) Create(context.Context, cost.Observation) (cost.Observation, error) {
	r.testing.Fatal("price evidence attempted a write")
	return cost.Observation{}, nil
}

func (r *workspacePriceRead) List(_ context.Context, workspaceID, itemID string) ([]cost.Observation, error) {
	r.testing.Helper()
	if workspaceID != "w1" || itemID != "" {
		r.testing.Fatalf("unexpected price read of %q/%q", workspaceID, itemID)
	}
	r.reads++
	return r.observations, r.err
}

func TestPriceRecipePortionsUsesShoppingQuantityAndPackageSelection(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	item := pricedRecipe(recipe.Ingredient{ID: "rice", Amount: "100", Unit: "g"}, recipe.Ingredient{ID: "beans", Amount: "200", Unit: "g"})
	repo := &workspacePriceRead{testing: t, observations: []cost.Observation{
		priceObservation(t, now, "big", "rice", "USD", 2, 300, 600),
		priceObservation(t, now, "small", "rice", "USD", 2, 250, 400),
		priceObservation(t, now, "beans", "beans", "USD", 2, 150, 200),
	}}
	requests := []RecipePortion{{Recipe: item, Portions: "1"}, {Recipe: item, Portions: "3"}}
	evidence, err := PriceRecipePortions(context.Background(), "w1", requests, repo, now)
	if err != nil {
		t.Fatal(err)
	}
	if repo.reads != 1 || len(evidence) != 2 {
		t.Fatalf("read count=%d, evidence count=%d", repo.reads, len(evidence))
	}
	for i, want := range []string{"106.25", "318.75"} {
		if evidence[i].SubtotalMinor.String() != want || !reflect.DeepEqual(evidence[i].Currencies, []PriceCurrency{{Code: "USD", Exponent: 2}}) {
			t.Fatalf("evidence %d = %+v, want %s minor USD", i, evidence[i], want)
		}
	}
	for i, want := range []string{"1.0625 USD", "3.1875 USD"} {
		if got := evidence[i].AllocatedCost(); got != want {
			t.Errorf("formatted evidence %d = %q, want %q", i, got, want)
		}
	}
	if evidence[0].Digest == "" || evidence[0].Digest == evidence[1].Digest {
		t.Fatalf("digest did not track the portion: %+v", evidence)
	}
}

// [REQ:COST-003]
func TestPriceRecipePortionsKeepsIncompleteAndMixedSubtotalsUnknown(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	item := pricedRecipe(recipe.Ingredient{ID: "rice", Amount: "100", Unit: "g"}, recipe.Ingredient{ID: "beans", Amount: "200", Unit: "g"})
	usd := priceObservation(t, now, "rice-usd", "rice", "USD", 2, 0, 400)
	eur := priceObservation(t, now, "beans-eur", "beans", "EUR", 2, 150, 200)
	beansUSD := priceObservation(t, now, "beans-usd", "beans", "USD", 2, 0, 200)
	wrongUnit := beansUSD
	wrongUnit.PackageUnit = "each"
	otherExponent := beansUSD
	otherExponent.Price.Exponent = 3
	sameLineEUR := eur
	sameLineEUR.ItemID = "rice"
	for _, tt := range []struct {
		name         string
		observations []cost.Observation
		currencies   []PriceCurrency
		subtotal     string
	}{
		{"partial", []cost.Observation{usd}, []PriceCurrency{{"USD", 2}}, "unknown"},
		{"wrong unit", []cost.Observation{usd, wrongUnit}, []PriceCurrency{{"USD", 2}}, "unknown"},
		{"mixed ingredients", []cost.Observation{usd, eur}, []PriceCurrency{{"EUR", 2}, {"USD", 2}}, "unknown"},
		{"mixed offers", []cost.Observation{usd, sameLineEUR, beansUSD}, []PriceCurrency{{"EUR", 2}, {"USD", 2}}, "unknown"},
		{"mixed exponents", []cost.Observation{usd, otherExponent}, []PriceCurrency{{"USD", 2}, {"USD", 3}}, "unknown"},
		{"fully priced zero", []cost.Observation{usd, beansUSD}, []PriceCurrency{{"USD", 2}}, "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &workspacePriceRead{testing: t, observations: tt.observations}
			result, err := PriceRecipePortions(context.Background(), "w1", []RecipePortion{{Recipe: item, Portions: "1"}}, repo, now)
			if err != nil {
				t.Fatal(err)
			}
			if got := result[0]; got.SubtotalMinor.String() != tt.subtotal || !reflect.DeepEqual(got.Currencies, tt.currencies) {
				t.Fatalf("evidence=%+v, want subtotal %s and currencies %+v", got, tt.subtotal, tt.currencies)
			}
			if tt.subtotal == "unknown" && result[0].AllocatedCost() != "unknown" {
				t.Errorf("incomplete evidence produced a cost: %q", result[0].AllocatedCost())
			}
		})
	}
}

func TestPriceEvidenceDigestTracksOnlyRelevantCurrentObservations(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	item := pricedRecipe(recipe.Ingredient{ID: "rice", Amount: "100", Unit: "g"})
	current := priceObservation(t, now, "current", "rice", "USD", 2, 250, 400)
	current.ValidThrough = now.Add(time.Hour)
	coupon := priceObservation(t, now, "coupon", "rice", "EUR", 2, 1, 400)
	coupon.CouponRequired = true
	membership := coupon
	membership.CouponRequired = false
	membership.MembershipRequired = true
	minimumBuy := coupon
	minimumBuy.CouponRequired = false
	minimumBuy.MinimumBuy = "2"
	unavailable := coupon
	unavailable.CouponRequired = false
	unavailable.Available = false
	stale := coupon
	stale.CouponRequired = false
	stale.ObservedAt = now.Add(-31 * 24 * time.Hour)
	future := coupon
	future.CouponRequired = false
	future.ObservedAt = now.Add(3 * time.Hour)
	unrelated := priceObservation(t, now, "unrelated", "banana", "EUR", 2, 1, 400)
	repo := &workspacePriceRead{testing: t, observations: []cost.Observation{current}}
	read := func(at time.Time) RecipePriceEvidence {
		t.Helper()
		result, err := PriceRecipePortions(context.Background(), "w1", []RecipePortion{{Recipe: item, Portions: "1"}}, repo, at)
		if err != nil {
			t.Fatal(err)
		}
		return result[0]
	}
	first := read(now)
	repo.observations = append(repo.observations, coupon, membership, minimumBuy, unavailable, stale, future, unrelated)
	if same := read(now.Add(time.Hour)); same.Digest != first.Digest || same.SubtotalMinor.String() != "31.25" {
		t.Fatalf("irrelevant observations or clock movement altered evidence: %+v, previous %+v", same, first)
	}
	if expired := read(now.Add(time.Hour + time.Nanosecond)); expired.Digest == first.Digest || !expired.SubtotalMinor.IsUnknown() {
		t.Fatalf("expiry did not change evidence: %+v, previous %+v", expired, first)
	}
	repo.observations = append(repo.observations, priceObservation(t, now, "new-price", "rice", "USD", 2, 100, 400))
	if changed := read(now); changed.Digest == first.Digest || changed.SubtotalMinor.String() != "12.5" {
		t.Fatalf("new observation did not change evidence: %+v, previous %+v", changed, first)
	}
}

func TestPriceRecipePortionsPreservesUnknownDemandAndReadFailure(t *testing.T) {
	now := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	item := pricedRecipe(recipe.Ingredient{ID: "rice", Amount: "unknown", Unit: "g"})
	repo := &workspacePriceRead{testing: t, observations: []cost.Observation{priceObservation(t, now, "rice-price", "rice", "USD", 2, 100, 400)}}
	requests := []RecipePortion{{Recipe: item, Portions: "1"}, {Recipe: recipe.Recipe{}, Portions: "1"}}
	result, err := PriceRecipePortions(context.Background(), "w1", requests, repo, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, evidence := range result {
		if !evidence.SubtotalMinor.IsUnknown() || len(evidence.Currencies) != 0 || evidence.Digest == "" {
			t.Fatalf("unsupported demand has evidence %+v", evidence)
		}
	}
	repo.err = errors.New("read price observations")
	if _, err := PriceRecipePortions(context.Background(), "w1", requests, repo, now); !errors.Is(err, repo.err) {
		t.Fatalf("price read error=%v, want %v", err, repo.err)
	}
}

func pricedRecipe(ingredients ...recipe.Ingredient) recipe.Recipe {
	inputs := make([]string, 0, len(ingredients))
	for _, ingredient := range ingredients {
		inputs = append(inputs, ingredient.ID)
	}
	return recipe.Recipe{ID: "bowl", Revision: 1, CanonicalYield: "2", Ingredients: ingredients, Methods: []recipe.Method{{Steps: []recipe.MethodStep{{Inputs: inputs}}}}}
}

func priceObservation(t *testing.T, now time.Time, id, itemID, currency string, exponent int, minor, amount int64) cost.Observation {
	t.Helper()
	price, err := money.New(minor, currency, exponent)
	if err != nil {
		t.Fatal(err)
	}
	return cost.Observation{ID: id, ItemID: itemID, PackageAmount: decimalx.KnownInt(amount), PackageUnit: "g", Price: price, ObservedAt: now.Add(-time.Hour), Available: true}
}
