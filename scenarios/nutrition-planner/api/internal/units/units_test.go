package units

import (
	"testing"

	"nutrition-planner/internal/decimalx"
)

func TestMassRoundTrip(t *testing.T) {
	g, err := Convert(2, "kg", "g")
	if err != nil || g != 2000 {
		t.Fatalf("%d %v", g, err)
	}
	kg, err := Convert(g, "g", "kg")
	if err != nil || kg != 2 {
		t.Fatalf("%d %v", kg, err)
	}
	if _, err := Convert(1, "g", "ml"); err == nil {
		t.Fatal("mass-volume conversion accepted")
	}
}

func TestConvertDecimalNormalizesAliasesAndPreservesExactAmounts(t *testing.T) {
	amount, err := decimalx.Parse("1.25")
	if err != nil {
		t.Fatal(err)
	}
	got := ConvertDecimal(amount, " KG ", "grams")
	if got.IsUnknown() || got.String() != "1250" {
		t.Fatalf("normalized kg-to-gram conversion = %s, want 1250", got.String())
	}
	unchanged := ConvertDecimal(amount, " KG ", "kg")
	if unchanged.IsUnknown() || unchanged.String() != amount.String() {
		t.Fatalf("equivalent-unit conversion changed amount: got %s, want %s", unchanged.String(), amount.String())
	}
	if got := ConvertDecimal(amount, "g", "ml"); !got.IsUnknown() {
		t.Fatalf("cross-dimension conversion = %s, want unknown", got.String())
	}
	if got := ConvertDecimal(amount, "mystery", "g"); !got.IsUnknown() {
		t.Fatalf("unsupported-unit conversion = %s, want unknown", got.String())
	}
}

func TestConvertRequiresSupportedUnitsAndExactIntegerPrecision(t *testing.T) {
	for _, tc := range []struct {
		name, from, to, wantError string
	}{
		{name: "unknown source", from: "mystery", to: "g", wantError: `unsupported unit "mystery"`},
		{name: "unknown destination", from: "g", to: "mystery", wantError: `unsupported unit "mystery"`},
		{name: "fractional precision", from: "mg", to: "g", wantError: "conversion requires fractional precision"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Convert(1, tc.from, tc.to)
			if err == nil || err.Error() != tc.wantError {
				t.Fatalf("Convert(1, %q, %q) error = %v, want %q", tc.from, tc.to, err, tc.wantError)
			}
		})
	}
}
