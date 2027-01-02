package catalog

import (
	"strings"
)

// MatchIngredient returns the latest revision when a normalized ingredient
// name and preparation identify exactly one food concept. Ambiguous and
// missing matches stay unresolved so callers never guess at nutrition data.
func MatchIngredient(name, preparation string, revisions []Revision) (Revision, bool) {
	name = normalizeIngredientIdentity(name)
	preparation = normalizeIngredientIdentity(preparation)
	if name == "" {
		return Revision{}, false
	}

	latestByConcept := make(map[string]Revision)
	for _, revision := range revisions {
		if normalizeIngredientIdentity(revision.Name) != name || normalizeIngredientIdentity(revision.Preparation) != preparation {
			continue
		}
		concept := revision.ConceptID
		if concept == "" {
			concept = revision.ID
		}
		prior, exists := latestByConcept[concept]
		if !exists || revision.Revision > prior.Revision {
			latestByConcept[concept] = revision
		}
	}
	if len(latestByConcept) != 1 {
		return Revision{}, false
	}
	for _, revision := range latestByConcept {
		return revision, true
	}
	return Revision{}, false
}

func normalizeIngredientIdentity(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}
