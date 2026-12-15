package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"react-component-library/internal/gatedecl"
	"testing"
)

// The declarations are compiled into this binary beside the runners, so the two
// sets must match exactly: a runner with no declaration never reaches the
// matrix, and a declaration with no runner is a gate that cannot run.
func TestEveryDeclaredGateIsRegisteredExactlyOnce(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "..", "..", "..", "catalog", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		GateTiers []struct {
			ID string `json:"id"`
		} `json:"gateTiers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	tiers := map[string]bool{}
	for _, tier := range config.GateTiers {
		if tier.ID == "" || tiers[tier.ID] {
			t.Fatalf("gate tier is empty or duplicated: %q", tier.ID)
		}
		tiers[tier.ID] = true
	}
	for _, expected := range []string{"release-integrity", "asset-quality", "consumer-use"} {
		if !tiers[expected] {
			t.Errorf("three-tier gate model is missing %q", expected)
		}
	}
	if len(tiers) != 3 {
		t.Fatalf("config declares %d tiers, want exactly three", len(tiers))
	}

	declarations, err := gatedecl.All()
	if err != nil {
		t.Fatal(err)
	}
	declared := make(map[string]bool, len(declarations))
	for _, gate := range declarations {
		declared[gate.ID] = true
		if !tiers[gate.Tier] {
			t.Errorf("gate %q has missing or unknown tier %q", gate.ID, gate.Tier)
		}
	}
	registered := Definitions()
	seen := make(map[string]bool, len(registered))
	for _, definition := range registered {
		if seen[definition.ID] {
			t.Fatalf("gate %q is registered more than once", definition.ID)
		}
		seen[definition.ID] = true
		if !declared[definition.ID] {
			t.Errorf("registered gate %q has no entry in %s (tier, appliesTo, blocking, description, runner)", definition.ID, gatedecl.RelativePath)
		}
	}
	for _, gate := range declarations {
		if !seen[gate.ID] {
			t.Errorf("declared gate %q is not registered", gate.ID)
		}
	}
}

func TestDifferentialGateIsAbsent(t *testing.T) {
	for _, id := range []string{"rtl", "reduced-motion"} {
		if _, ok := Lookup(id); ok {
			t.Errorf("retired differential gate %q remains registered", id)
		}
	}
	declarations, err := gatedecl.All()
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
		"scenarios/react-component-library/api/internal/gates/differential.go",
		"scenarios/react-component-library/catalog/calibration/rtl/fixture.json",
		"scenarios/react-component-library/catalog/calibration/reduced-motion/fixture.json",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("retired differential path %s still exists (stat error: %v)", path, err)
		}
	}
}

func TestFilterToScopeScopesTheAdvisoryFindingsToo(t *testing.T) {
	result := Result{
		Findings:              []Finding{{AssetID: "components.card", Code: "a"}, {AssetID: "components.other", Code: "b"}},
		InformationalFindings: []Finding{{AssetID: "components.card", Code: "c"}, {AssetID: "components.other", Code: "d"}, {Code: "e"}},
	}
	scoped := filterToScope(result, []string{"components.card"})
	if len(scoped.Findings) != 1 || scoped.Findings[0].Code != "a" || len(scoped.InformationalFindings) != 1 || scoped.InformationalFindings[0].Code != "c" {
		t.Fatalf("a scoped run reports only its asset's findings, blocking and advisory: %+v", scoped)
	}
	if everything := filterToScope(result, nil); len(everything.Findings) != 2 || len(everything.InformationalFindings) != 3 {
		t.Fatalf("an unscoped run keeps everything: %+v", everything)
	}
}
