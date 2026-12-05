package nutrition

import (
	"testing"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
)

func TestSupplementOverlapsKeepsPinsAndIndividualEntries(t *testing.T) {
	original := catalog.Revision{ID: "label-a", Revision: 1, ConceptID: "mix", ProductName: "Blue Mix", Name: "Label A"}
	revised := catalog.Revision{ID: "label-b", Revision: 1, ConceptID: "mix", ProductName: "Blue Mix", Name: "Label B"}
	differentProduct := catalog.Revision{ID: "other-product", Revision: 1, ConceptID: "mix", ProductName: "Red Mix"}
	differentConcept := catalog.Revision{ID: "other-concept", Revision: 1, ConceptID: "second", ProductName: "Blue Mix"}
	generic := catalog.Revision{ID: "generic", Revision: 1, ConceptID: "mix", Name: "Blue Mix"}
	fact := func(revision catalog.Revision, label string, quantity int64) contributor {
		return contributor{product: newCoverageProduct(revision, label, decimalx.KnownInt(quantity), "serving")}
	}
	meals := []contributor{fact(original, "dinner", 1), fact(generic, "lunch", 2), fact(original, "snack", 3)}
	supplements := []contributor{
		fact(revised, "scheduled", 4), fact(original, "recorded", 5),
		fact(differentProduct, "different product", 6), fact(differentConcept, "different concept", 7),
		fact(generic, "exact-match generic", 8),
	}
	overlaps := supplementOverlaps(meals, supplements)
	if len(overlaps) != 2 {
		t.Fatalf("overlaps = %+v", overlaps)
	}
	branded := overlaps[0]
	if len(branded.MealEntries) != 2 || len(branded.SupplementEntries) != 2 {
		t.Fatalf("branded overlap = %+v", branded)
	}
	if result := branded.SupplementEntries[0]; result.ProductRevisionID != "catalog:label-b:1" || result.ProductLabel != "Label B" || result.Quantity != "4" {
		t.Fatalf("pinned scheduled entry = %+v", result)
	}
	if result := branded.MealEntries[1]; result.ProductRevisionID != "catalog:label-a:1" || result.Label != "snack" || result.Quantity != "3" {
		t.Fatalf("pinned snack entry = %+v", result)
	}
	if group := overlaps[1]; len(group.MealEntries) != 1 || len(group.SupplementEntries) != 1 || group.SupplementEntries[0].ProductRevisionID != "catalog:generic:1" {
		t.Fatalf("exact pin overlap = %+v", group)
	}
}
