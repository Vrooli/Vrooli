package nutrients

import "testing"

func TestRegistryLookupAndAllExposeStableNutrientDefinitions(t *testing.T) {
	want := map[string]struct {
		name, unit, fdc string
	}{
		"protein":            {"Protein", "g", "1003"},
		"energy_kcal":        {"Energy", "kcal", "1008"},
		"folate":             {"Folate", "ug", "1176"},
		"folate_equivalents": {"Folate equivalents", "ug", "1190"},
		"vitamin_a":          {"Vitamin A", "ug", "1106"},
		"iodine":             {"Iodine", "ug", "1100"},
		"phosphorus":         {"Phosphorus", "mg", "1091"},
		"zinc":               {"Zinc", "mg", "1095"},
		"selenium":           {"Selenium", "ug", "1103"},
		"copper":             {"Copper", "mg", "1098"},
		"manganese":          {"Manganese", "mg", "1101"},
		"vitamin_e":          {"Vitamin E", "mg", "1109"},
		"vitamin_k":          {"Vitamin K", "ug", "1185"},
		"thiamin":            {"Thiamin", "mg", "1165"},
		"riboflavin":         {"Riboflavin", "mg", "1166"},
		"niacin_equivalents": {"Niacin equivalents", "mg", "1169"},
		"vitamin_b6":         {"Vitamin B6", "mg", "1175"},
		"choline":            {"Choline", "mg", "1180"},
		"omega3_epa":         {"Omega-3 EPA", "g", "1278"},
		"omega3_ala":         {"Omega-3 ALA", "g", "1404"},
		"omega6_la":          {"Omega-6 linoleic acid", "g", "1269"},
	}
	for id, expected := range want {
		got, ok := Lookup(id)
		if !ok || got.ID != id || got.Name != expected.name || got.CanonicalUnit != expected.unit {
			t.Fatalf("Lookup(%q) = %#v, %v", id, got, ok)
		}
		if expected.fdc != "" && got.ProviderCodes["fdc"] != expected.fdc {
			t.Fatalf("Lookup(%q) FDC code = %q, want %q", id, got.ProviderCodes["fdc"], expected.fdc)
		}
	}
	if _, ok := Lookup("not_a_nutrient"); ok {
		t.Fatal("unknown nutrient unexpectedly resolved")
	}

	all := All()
	if len(all) != 34 {
		t.Fatalf("All returned %d definitions, want 34", len(all))
	}
	seen := make(map[string]bool, len(all))
	for _, item := range all {
		if item.ID == "" || item.Name == "" || item.CanonicalUnit == "" {
			t.Fatalf("incomplete nutrient definition: %#v", item)
		}
		if seen[item.ID] {
			t.Fatalf("duplicate nutrient ID %q", item.ID)
		}
		seen[item.ID] = true
		if got, ok := Lookup(item.ID); !ok || got.Name != item.Name || got.CanonicalUnit != item.CanonicalUnit {
			t.Fatalf("All entry %q does not round-trip through Lookup: %#v, %v", item.ID, got, ok)
		}
	}
}
