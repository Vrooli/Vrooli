package gatedecl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDifferentialGateIsAbsent(t *testing.T) {
	declarations, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, declaration := range declarations {
		if declaration.ID == "rtl" || declaration.ID == "reduced-motion" {
			t.Errorf("retired differential gate %q remains declared", declaration.ID)
		}
	}
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"scenarios/react-component-library/catalog/calibration/rtl/fixture.json",
		"scenarios/react-component-library/catalog/calibration/reduced-motion/fixture.json",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("retired differential calibration %s still exists (stat error: %v)", path, err)
		}
	}
}

func TestDescriptionsMatchDeclaredRules(t *testing.T) {
	var declarations []struct {
		ID          string `json:"id"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(Raw(), &declarations); err != nil {
		t.Fatal(err)
	}

	byID := make(map[string]string, len(declarations))
	for _, declaration := range declarations {
		byID[declaration.ID] = declaration.Description
	}
	seenRules := make(map[string]bool, len(ruleRecords))
	for _, rule := range ruleRecords {
		if rule.gateID == "" || rule.ruleID == "" || rule.text == "" || seenRules[rule.ruleID] {
			t.Errorf("invalid or duplicate gate rule record: %+v", rule)
		}
		seenRules[rule.ruleID] = true
	}
	derived := descriptionsFromRules()
	for gateID, description := range derived {
		if got := byID[gateID]; got != description {
			t.Errorf("gate %q description = %q, want rule-derived description %q", gateID, got, description)
		}
	}
	for _, removedID := range []string{"unit", "interaction", "accessibility", "responsive", "visual", "performance", "console-clean", "story_rendered"} {
		if _, exists := byID[removedID]; exists {
			t.Errorf("removed gate %q must remain absent", removedID)
		}
	}
	if _, exists := byID["rendered"]; !exists {
		t.Fatal("merged rendered gate is missing")
	}
}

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
