package nutrition

import (
	"fmt"
	"testing"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
)

// [REQ:NUT-001] Mirrors FIX-02 with independently specified per-100 g values.
func TestFIX02CompleteRecipeArithmeticAndPortionScaling(t *testing.T) {
	type ingredient struct{ grams, protein, energy string }
	fixture := []ingredient{{"400", "12", "100"}, {"300", "3", "130"}, {"200", "11", "120"}, {"40", "5", "200"}, {"200", "1", "25"}}
	for _, portion := range []struct{ servings, protein, energy string }{{"2", "83", "1160"}, {"1", "41.5", "580"}, {"1.5", "62.25", "870"}} {
		proteinParts, energyParts := []Contribution{}, []Contribution{}
		for i, item := range fixture {
			scale := map[string]string{"2": "1", "1": "0.5", "1.5": "0.75"}[portion.servings]
			grams, err := decimalx.Mul(mustTestDecimal(t, item.grams), mustTestDecimal(t, scale))
			if err != nil {
				t.Fatal(err)
			}
			revision := catalog.Revision{ID: fmt.Sprintf("fix02-%d", i), Revision: 1, WorkspaceID: "fixture", ConceptID: fmt.Sprintf("fix02-%d", i), Name: "FIX-02 ingredient", ServingQuantity: mustTestDecimal(t, "100"), ServingUnit: "g", Nutrients: []catalog.NutrientValue{
				{NutrientID: "protein", Amount: mustTestDecimal(t, item.protein), Unit: "g", Basis: mustTestDecimal(t, "100"), BasisUnit: "g", Evidence: catalog.EvidenceSource, SourceRef: "FIX-02"},
				{NutrientID: "energy", Amount: mustTestDecimal(t, item.energy), Unit: "kcal", Basis: mustTestDecimal(t, "100"), BasisUnit: "g", Evidence: catalog.EvidenceSource, SourceRef: "FIX-02"},
			}}
			contributions, err := ContributionsFromCatalog(revision, grams, "g")
			if err != nil {
				t.Fatal(err)
			}
			proteinParts = append(proteinParts, contributions...)
			energyParts = append(energyParts, contributions...)
		}
		protein, err := Aggregate("protein", proteinParts)
		if err != nil {
			t.Fatal(err)
		}
		energy, err := Aggregate("energy", energyParts)
		if err != nil {
			t.Fatal(err)
		}
		if protein.Known.String() != portion.protein || energy.Known.String() != portion.energy || !protein.Complete || !energy.Complete {
			t.Fatalf("FIX-02 at %s servings: protein=%s energy=%s complete=(%v,%v)", portion.servings, protein.Known, energy.Known, protein.Complete, energy.Complete)
		}
	}
}

func mustTestDecimal(t *testing.T, value string) decimalx.Decimal {
	t.Helper()
	parsed, err := decimalx.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestCatalogContributionsPreservePinnedEvidenceAndScale(t *testing.T) {
	serving, _ := decimalx.Parse("1")
	protein, _ := decimalx.Parse("41.5")
	quantity, _ := decimalx.Parse("2")
	revision := catalog.Revision{ID: "food-1", Revision: 3, WorkspaceID: "w1", ConceptID: "beans", Name: "Beans", ServingQuantity: serving, ServingUnit: "serving", Nutrients: []catalog.NutrientValue{{NutrientID: "protein", Amount: protein, Unit: "g", Basis: serving, BasisUnit: "serving", Evidence: catalog.EvidenceSource, SourceRef: "fdc:123"}}}
	contributions, err := ContributionsFromCatalog(revision, quantity, "serving")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Aggregate("protein", contributions)
	if err != nil || result.Known.String() != "83" || !result.Complete || len(result.EvidenceSources) != 1 {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}
