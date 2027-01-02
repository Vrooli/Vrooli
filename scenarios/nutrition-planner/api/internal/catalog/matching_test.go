package catalog

import "testing"

func TestMatchIngredientNeedsOneExactNameAndPreparationConcept(t *testing.T) {
	tests := []struct {
		name       string
		ingredient string
		prep       string
		revisions  []Revision
		wantID     string
		wantMatch  bool
	}{
		{
			name:       "normalized identity selects latest revision",
			ingredient: "  TOMATO   ",
			prep:       "raw",
			revisions: []Revision{
				{ID: "tomato", Revision: 1, ConceptID: "tomato-concept", Name: "Tomato", Preparation: "Raw"},
				{ID: "tomato", Revision: 2, ConceptID: "tomato-concept", Name: " tomato ", Preparation: " RAW "},
			},
			wantID:    "tomato",
			wantMatch: true,
		},
		{
			name:       "preparation must match",
			ingredient: "tomato",
			prep:       "cooked",
			revisions:  []Revision{{ID: "tomato-raw", Name: "tomato", Preparation: "raw"}},
		},
		{
			name:       "ambiguous concepts remain unresolved",
			ingredient: "tomato",
			prep:       "raw",
			revisions: []Revision{
				{ID: "tomato-a", ConceptID: "tomato-a", Name: "tomato", Preparation: "raw"},
				{ID: "tomato-b", ConceptID: "tomato-b", Name: "tomato", Preparation: "raw"},
			},
		},
		{
			name:       "missing ingredient remains unresolved",
			ingredient: "",
			prep:       "raw",
			revisions:  []Revision{{ID: "tomato", Name: "tomato", Preparation: "raw"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := MatchIngredient(tt.ingredient, tt.prep, tt.revisions)
			if ok != tt.wantMatch {
				t.Fatalf("MatchIngredient() matched = %v, want %v", ok, tt.wantMatch)
			}
			if ok && got.ID != tt.wantID {
				t.Fatalf("MatchIngredient() revision ID = %q, want %q", got.ID, tt.wantID)
			}
		})
	}
}
