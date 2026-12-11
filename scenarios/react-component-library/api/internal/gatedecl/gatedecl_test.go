package gatedecl

import "testing"

func TestDeclarationsParseWithUniqueIDs(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no gates declared")
	}
	for _, declaration := range all {
		if declaration.Tier == "" || len(declaration.AppliesTo) == 0 {
			t.Errorf("gate %q declares no tier or no applicability: %+v", declaration.ID, declaration)
		}
	}
}

func TestReplaceInstallsAndRestoresDeclarations(t *testing.T) {
	before, err := All()
	if err != nil {
		t.Fatal(err)
	}
	restore := Replace([]byte(`[{"id":"only","tier":"asset-quality","appliesTo":["component"]}]`))
	replaced, err := All()
	if err != nil || len(replaced) != 1 || replaced[0].ID != "only" {
		t.Fatalf("replaced declarations = %+v, %v", replaced, err)
	}
	restore()
	after, err := All()
	if err != nil || len(after) != len(before) {
		t.Fatalf("restored %d declarations, want %d (%v)", len(after), len(before), err)
	}
	restoreBad := Replace([]byte(`[{"id":"twice"},{"id":"twice"}]`))
	defer restoreBad()
	if _, err := All(); err == nil {
		t.Fatal("a duplicate gate id must be an error, not a shorter list")
	}
}
