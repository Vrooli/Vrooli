package memberflow

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestLiveFrictionTaxonomy(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	taxonomies, err := LoadAllTaxonomies(repoRoot)
	if err != nil {
		t.Fatalf("load live taxonomies: %v", err)
	}
	if _, ok := taxonomies["bug-report"]; ok {
		t.Fatal("retired bug-report taxonomy is still registered")
	}
	friction, ok := taxonomies["friction-report"]
	if !ok {
		t.Fatal("friction-report taxonomy is not registered")
	}
	if friction.SchemaVersion != 1 || friction.OwnerTeam == "" || friction.PoRPath == "" {
		t.Fatalf("invalid friction taxonomy metadata: %+v", friction)
	}
	if len(friction.EvidenceRules) == 0 || len(friction.ActionSelect) == 0 ||
		len(friction.Schemas) == 0 || len(friction.HonestyFlags) == 0 {
		t.Fatal("friction taxonomy is missing evidence rules, actions, schemas, or honesty flags")
	}
	if !slices.Contains(friction.SignalTypeIDs(), "unknown") {
		t.Fatal("friction taxonomy has no unknown signal type")
	}
}
