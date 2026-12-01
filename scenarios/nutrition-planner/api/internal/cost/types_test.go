package cost

import (
	"testing"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/money"
)

func mustDecimal(t *testing.T, value string) decimalx.Decimal {
	t.Helper()
	d, err := decimalx.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestValidateObservationRejectsOutOfRangeCurrencyExponent(t *testing.T) {
	for _, exponent := range []int{-1, 10} {
		observation := Observation{
			WorkspaceID: "workspace", ItemID: "item", PackageAmount: decimalx.KnownInt(1), PackageUnit: "count",
			Price:      money.Money{Minor: 100, Currency: "USD", Exponent: exponent, Known: true},
			ObservedAt: time.Now(), Source: "test",
		}
		if err := ValidateObservation(observation); err == nil {
			t.Fatalf("ValidateObservation accepted currency exponent %d", exponent)
		}
	}
}

func TestCalculateSeparatesAllocatedAndCheckoutCost(t *testing.T) {
	price, err := money.New(400, "USD", 2)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Calculate(Requirement{ItemID: "tofu", Amount: mustDecimal(t, "800"), Unit: "g"}, Stock{Amount: mustDecimal(t, "200"), Unit: "g"}, []Package{{ItemID: "tofu", Amount: mustDecimal(t, "400"), Unit: "g", Price: price}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Missing.String() != "600" || result.PackagesToBuy.String() != "2" || result.CheckoutMinorCost.String() != "800" || result.AllocatedMinorCost.String() != "800" {
		t.Fatalf("result=%#v", result)
	}
}

func TestCalculateKeepsUnknownStockUnknown(t *testing.T) {
	price, _ := money.New(200, "USD", 2)
	result, err := Calculate(Requirement{ItemID: "sauce", Amount: mustDecimal(t, "80"), Unit: "g"}, Stock{Amount: decimalx.Unknown, Unit: "g"}, []Package{{ItemID: "sauce", Amount: mustDecimal(t, "200"), Unit: "g", Price: price}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Missing.IsUnknown() || !result.CheckoutMinorCost.IsUnknown() || result.AllocatedMinorCost.String() != "80" {
		t.Fatalf("unknown stock was fabricated: %#v", result)
	}
}

func TestCalculateManyRetainsKnownAllocationWhenStockIsUnknown(t *testing.T) {
	price, _ := money.New(200, "USD", 2)
	result, err := CalculateMany([]Requirement{{ItemID: "rice", Amount: mustDecimal(t, "500"), Unit: "g"}, {ItemID: "sauce", Amount: mustDecimal(t, "80"), Unit: "g"}}, map[string]Stock{"rice": {Amount: mustDecimal(t, "500"), Unit: "g"}, "sauce": {Amount: decimalx.Unknown, Unit: "g"}}, map[string][]Package{
		"rice":  {{ItemID: "rice", Amount: mustDecimal(t, "500"), Unit: "g", Price: price}},
		"sauce": {{ItemID: "sauce", Amount: mustDecimal(t, "200"), Unit: "g", Price: price}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || result.AllocatedMinorCost.String() != "280" || result.CheckoutMinorCost.String() != "0" || len(result.Unknown) != 1 || result.Unknown[0] != "sauce" {
		t.Fatalf("result=%#v", result)
	}
}

func TestCalculateManyKeepsMissingPricesOutOfTotals(t *testing.T) {
	known, _ := money.New(200, "USD", 2)
	result, err := CalculateMany([]Requirement{{ItemID: "rice", Amount: mustDecimal(t, "500"), Unit: "g"}, {ItemID: "unknown", Amount: mustDecimal(t, "1"), Unit: "count"}}, map[string]Stock{"rice": {Amount: mustDecimal(t, "0"), Unit: "g"}}, map[string][]Package{"rice": {{ItemID: "rice", Amount: mustDecimal(t, "500"), Unit: "g", Price: known}}, "unknown": nil})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || result.CheckoutMinorCost.String() != "200" || len(result.Unknown) != 1 || result.Unknown[0] != "unknown" {
		t.Fatalf("result=%#v", result)
	}
}

func TestCalculateDoesNotRenderUnknownPriceAsZero(t *testing.T) {
	result, err := Calculate(Requirement{ItemID: "beans", Amount: mustDecimal(t, "1"), Unit: "count"}, Stock{Amount: mustDecimal(t, "0"), Unit: "count"}, []Package{{ItemID: "beans", Amount: mustDecimal(t, "1"), Unit: "count", Price: money.Unknown("USD", 2)}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.AllocatedMinorCost.IsUnknown() || !result.CheckoutMinorCost.IsUnknown() || result.PriceKnown {
		t.Fatalf("unknown price was rendered as known: %#v", result)
	}
}

func TestCalculateStockShortageWithoutPriceOffer(t *testing.T) {
	requirement := Requirement{ItemID: "tofu", Amount: decimalx.KnownInt(800), Unit: "g"}
	for _, example := range []struct {
		stock   int64
		missing string
	}{{100, "700"}, {800, "0"}, {900, "0"}} {
		result, err := Calculate(requirement, Stock{Amount: decimalx.KnownInt(example.stock), Unit: "g"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Missing.String() != example.missing || !result.CheckoutMinorCost.IsUnknown() {
			t.Fatalf("stock %d: expected shortage %s with unknown checkout cost, got %+v", example.stock, example.missing, result)
		}
	}
}
