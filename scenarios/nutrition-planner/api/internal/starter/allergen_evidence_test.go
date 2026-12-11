package starter

import (
	"testing"

	"nutrition-planner/internal/recipe"
)

// [REQ:ELIG-002] Unmapped starter foods cannot produce declared-absent claims.
func TestStarterAllergenEvidenceFailsClosedForUnmappedIngredients(t *testing.T) {
	evidence := starterAllergenEvidence([]recipe.Ingredient{{ID: "future-food-id"}})
	if len(evidence) != 0 {
		t.Fatalf("unmapped food must not generate absence claims: %v", evidence)
	}
}

// [REQ:ELIG-002] Ambiguous food identities leave affected allergens unknown.
func TestStarterAllergenEvidenceKeepsAmbiguousFoodUnknown(t *testing.T) {
	evidence := starterAllergenEvidence([]recipe.Ingredient{{ID: "miso"}})
	if evidence["soy"] != "declared-present" {
		t.Fatalf("miso should declare soy present: %v", evidence)
	}
	for _, key := range []string{"gluten", "wheat"} {
		if _, ok := evidence[key]; ok {
			t.Fatalf("generic miso must leave %s unresolved: %v", key, evidence)
		}
	}
	if evidence["peanut"] != "declared-absent-within-scope" {
		t.Fatalf("known absent ingredient-scope allergen should remain explicit: %v", evidence)
	}
}
