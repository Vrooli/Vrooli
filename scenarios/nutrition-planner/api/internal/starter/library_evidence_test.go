package starter

import "testing"

import "nutrition-planner/internal/catalog"

func TestIodizedSaltIodineKeepsSeparateSourceAndGenericSaltUnknown(t *testing.T) {
	foods, err := foodRevisions("nooch-test")
	if err != nil {
		t.Fatal(err)
	}
	var genericIodine bool
	for _, nutrient := range foods["salt"].Nutrients {
		if nutrient.NutrientID == "iodine" {
			genericIodine = true
		}
	}
	if genericIodine {
		t.Fatal("generic table salt must keep iodine unknown")
	}

	const iodineSource = "https://www.ars.usda.gov/ARSUserFiles/80400535/Data/Iodine/IODINE_DATABASE_RELEASE_4_PER_100G.pdf"
	var found bool
	for _, nutrient := range foods["iodized-salt"].Nutrients {
		if nutrient.NutrientID != "iodine" {
			continue
		}
		found = true
		if nutrient.Amount.String() != "5213" || nutrient.Unit != "ug" || nutrient.Basis.String() != "100" || nutrient.BasisUnit != "g" || nutrient.Evidence != catalog.EvidenceEstimate || nutrient.SourceRef != iodineSource {
			t.Fatalf("iodized salt iodine should retain the Release 4 estimate per 100 g and its own source: %+v", nutrient)
		}
	}
	if !found {
		t.Fatal("iodized salt is missing reported iodine evidence")
	}
}

func TestRawLentilsUseUSDAEvidenceAndKeepUnreportedNutrientsUnknown(t *testing.T) {
	foods, err := foodRevisions("nooch-test")
	if err != nil {
		t.Fatal(err)
	}
	lentils, ok := foods["lentils-dry"]
	if !ok || lentils.Name != "Lentils, raw" || lentils.SourceRef != "https://fdc.nal.usda.gov/food-details/172420/nutrients" {
		t.Fatalf("raw lentils should identify USDA FDC 172420: %+v", lentils)
	}
	want := map[string]string{"energy_kcal": "352", "protein": "24.63", "carbohydrate": "63.35", "fiber": "10.7", "iron": "6.51", "folate_equivalents": "479", "choline": "96.4"}
	for id, amount := range want {
		found := false
		for _, value := range lentils.Nutrients {
			if value.NutrientID == id {
				found = value.Amount.String() == amount && value.Evidence == catalog.EvidenceSource && value.SourceRef == lentils.SourceRef
			}
		}
		if !found {
			t.Fatalf("raw lentils nutrient %s should have USDA value %s", id, amount)
		}
	}
	for _, id := range []string{"vitamin_d", "vitamin_c", "iodine", "omega3_ala", "niacin_equivalents"} {
		for _, value := range lentils.Nutrients {
			if value.NutrientID == id {
				t.Fatalf("raw lentils unreported nutrient %s must remain unknown, got %+v", id, value)
			}
		}
	}
	for _, value := range lentils.Nutrients {
		if value.NutrientID == "vitamin_b12" && (value.Amount.String() != "0" || value.Evidence != catalog.EvidenceSource) {
			t.Fatalf("raw lentils USDA-reported B12 zero must stay an evidenced zero: %+v", value)
		}
	}
}

func TestRawBananasUseUSDAEvidenceAndKeepUnreportedNutrientsUnknown(t *testing.T) {
	foods, err := foodRevisions("nooch-test")
	if err != nil {
		t.Fatal(err)
	}
	banana, ok := foods["banana"]
	if !ok || banana.Name != "Bananas, raw" || banana.SourceRef != "https://fdc.nal.usda.gov/food-details/173944/nutrients" {
		t.Fatalf("banana should identify USDA FDC 173944: %+v", banana)
	}
	want := map[string]string{"energy_kcal": "89", "protein": "1.09", "vitamin_c": "8.7", "folate_equivalents": "20", "omega3_ala": "0.027"}
	for id, amount := range want {
		found := false
		for _, value := range banana.Nutrients {
			if value.NutrientID == id {
				found = value.Amount.String() == amount && value.Evidence == catalog.EvidenceSource && value.SourceRef == banana.SourceRef
			}
		}
		if !found {
			t.Fatalf("banana nutrient %s should have USDA value %s", id, amount)
		}
	}
	for _, id := range []string{"iodine", "niacin_equivalents"} {
		for _, value := range banana.Nutrients {
			if value.NutrientID == id {
				t.Fatalf("banana unreported nutrient %s must remain unknown, got %+v", id, value)
			}
		}
	}
	for _, value := range banana.Nutrients {
		if (value.NutrientID == "vitamin_b12" || value.NutrientID == "vitamin_d") && (value.Amount.String() != "0" || value.Evidence != catalog.EvidenceSource) {
			t.Fatalf("banana USDA-reported %s zero should remain evidenced: %+v", value.NutrientID, value)
		}
	}
}
