package eligibility

import "testing"

func TestRequiredRulesCannotBeOverriddenByPreferences(t *testing.T) {
	profile := Profile{Revision: 3, ExcludedGroups: []string{"soy"}, Allergies: []string{"peanut"}, Appliances: []string{"oven"}}
	decision := Evaluate(profile, Candidate{Revision: 7, Groups: []string{"soy"}, AllergenEvidence: map[string]EvidenceState{"peanut": DeclaredAbsent}, Methods: []Method{{ID: "m1", PreparationMode: PreparationCooking, RequiredAppliances: []string{"stove"}, RequiredDeviceFunctions: []string{"cooktop"}}}})
	if decision.Status != Ineligible || len(decision.Reasons) < 2 {
		t.Fatalf("decision %#v", decision)
	}
	if decision.ProfileRevision != 3 || decision.RecipeRevision != 7 || decision.EvaluatorVersion != EvaluatorVersion {
		t.Fatalf("missing traceability %#v", decision)
	}
}

func TestAllergenKeyFormattingAndAliasesUseCanonicalEvidence(t *testing.T) {
	for input, want := range map[string]string{
		" Soy ": "soy", "SOYA": "soy", "Peanut": "peanuts", "PEANUTS": "peanuts",
		"Tree Nuts": "tree_nuts", "tree-nut": "tree_nuts", "Shell Fish": "shellfish", "egg": "eggs",
	} {
		if got := CanonicalAllergenKey(input); got != want {
			t.Errorf("CanonicalAllergenKey(%q) = %q, want %q", input, got, want)
		}
	}
	decision := Evaluate(Profile{Allergies: []string{" Peanut ", "peanuts"}}, Candidate{
		AllergenEvidence: map[string]EvidenceState{"peanut": DeclaredAbsent, "peanuts": DeclaredAbsent},
		Methods:          []Method{{ID: "assemble", PreparationMode: PreparationAssembly}},
	})
	if decision.Status != Eligible || len(decision.Reasons) != 0 {
		t.Fatalf("equivalent aliases should resolve to one supported evidence key: %+v", decision)
	}
}

func TestConflictingAliasEvidenceRemainsUnresolved(t *testing.T) {
	decision := Evaluate(Profile{Allergies: []string{"peanuts"}}, Candidate{
		AllergenEvidence: map[string]EvidenceState{"peanut": DeclaredAbsent, "peanuts": DeclaredPresent},
		Methods:          []Method{{ID: "assemble", PreparationMode: PreparationAssembly}},
	})
	if decision.Status != NeedsInformation || len(decision.Reasons) != 1 || decision.Reasons[0].Code != "allergen_evidence_unknown" {
		t.Fatalf("conflicting normalized evidence must not choose a favorable claim: %+v", decision)
	}
}

// [REQ:ELIG-002]
func TestMissingEvidenceIsNotAbsence(t *testing.T) {
	ready := []Method{{ID: "ready", PreparationMode: PreparationReadyToEat}}
	decision := Evaluate(Profile{Allergies: []string{"soy"}}, Candidate{AllergenEvidence: map[string]EvidenceState{}, Methods: ready})
	if decision.Status != NeedsInformation {
		t.Fatalf("decision %#v", decision)
	}
	decision = Evaluate(Profile{Allergies: []string{"soy"}}, Candidate{AllergenEvidence: map[string]EvidenceState{"soy": DeclaredAbsent}, Methods: ready})
	if decision.Status != Eligible {
		t.Fatalf("absence should be decisive: %#v", decision)
	}
	decision = Evaluate(Profile{Allergies: []string{"soy"}}, Candidate{AllergenEvidence: map[string]EvidenceState{"soy": "check-label"}, Methods: ready})
	if decision.Status != NeedsInformation || len(decision.Reasons) != 1 || decision.Reasons[0].Code != "allergen_evidence_unknown" {
		t.Fatalf("unrecognized evidence must remain unresolved: %#v", decision)
	}
}

func TestEachCompleteMethodIsAssessedAsAnAlternative(t *testing.T) {
	profile := Profile{Revision: 8, Appliances: []string{"oven"}, DeviceFunctions: []string{"oven"}}
	decision := Evaluate(profile, Candidate{Revision: 13, Methods: []Method{
		{ID: "stovetop", Name: "Stovetop", PreparationMode: PreparationCooking, RequiredAppliances: []string{"stove"}, RequiredDeviceFunctions: []string{"cooktop"}},
		{ID: "roast", Name: "Roast", PreparationMode: PreparationCooking, RequiredAppliances: []string{"oven"}, RequiredDeviceFunctions: []string{"oven"}},
	}})
	if decision.Status != Eligible || len(decision.ViableMethodIDs) != 1 || decision.ViableMethodIDs[0] != "roast" {
		t.Fatalf("alternatives were combined or lost: %#v", decision)
	}
	if len(decision.Methods) != 2 || decision.Methods[0].Status != Ineligible || decision.Methods[1].Status != Eligible {
		t.Fatalf("per-method status not reported: %#v", decision.Methods)
	}
	if decision.ProfileRevision != 8 || decision.RecipeRevision != 13 {
		t.Fatalf("revisions not traceable: %#v", decision)
	}
}

func TestDeviceFunctionsAreExplicitAndIndependentFromDeviceNames(t *testing.T) {
	method := Method{ID: "slow-cook", PreparationMode: PreparationCooking, RequiredAppliances: []string{"slow_cooker"}, RequiredDeviceFunctions: []string{"slow_cook"}}
	profile := Profile{Appliances: []string{"slow_cooker"}, DeviceFunctions: []string{"pressure_cook"}}
	decision := Evaluate(profile, Candidate{Methods: []Method{method}})
	if decision.Status != Ineligible || len(decision.ViableMethodIDs) != 0 {
		t.Fatalf("a device name or category was treated as its enabled function: %#v", decision)
	}
	profile.DeviceFunctions = []string{"pressure_cook", "slow_cook"}
	decision = Evaluate(profile, Candidate{Methods: []Method{method}})
	if decision.Status != Eligible || len(decision.ViableMethodIDs) != 1 || decision.ViableMethodIDs[0] != "slow-cook" {
		t.Fatalf("explicit device function did not satisfy method: %#v", decision)
	}
}

func TestZeroApplianceProfilesRequireExplicitAssemblyOrReadyToEatMode(t *testing.T) {
	profile := Profile{Cookware: []string{"saucepan"}, Tools: []string{"chef_knife"}}
	cases := []struct {
		name   string
		method Method
		want   Status
	}{
		{"cooking is not inferred as appliance-free", Method{ID: "cook", PreparationMode: PreparationCooking, RequiredDeviceFunctions: []string{"cooktop"}}, Ineligible},
		{"explicit assembly uses selected tools", Method{ID: "assembly", PreparationMode: PreparationAssembly, RequiredTools: []string{"chef_knife"}}, Eligible},
		{"explicit ready-to-eat needs no appliance", Method{ID: "ready", PreparationMode: PreparationReadyToEat}, Eligible},
		{"unspecified mode is not ready-to-eat", Method{ID: "unknown"}, NeedsInformation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(profile, Candidate{Methods: []Method{tc.method}})
			if got.Status != tc.want {
				t.Fatalf("status=%s want=%s decision=%#v", got.Status, tc.want, got)
			}
		})
	}
}

func TestMethodsRequireEveryCapabilityAndRecipeNeedsAMethod(t *testing.T) {
	profile := Profile{Appliances: []string{"oven"}, Cookware: []string{"baking_sheet"}, DeviceFunctions: []string{"oven"}}
	decision := Evaluate(profile, Candidate{Methods: []Method{
		{ID: "partial", PreparationMode: PreparationCooking, RequiredAppliances: []string{"oven"}, RequiredCookware: []string{"casserole_dish"}, RequiredDeviceFunctions: []string{"oven"}},
	}})
	if decision.Status != Ineligible || len(decision.ViableMethodIDs) != 0 {
		t.Fatalf("method qualified without every requirement: %#v", decision)
	}
	decision = Evaluate(profile, Candidate{})
	if decision.Status != NeedsInformation || len(decision.Methods) != 0 {
		t.Fatalf("methodless legacy recipe was treated as a complete method: %#v", decision)
	}
}

func TestLegacySetupEquipmentIDsMatchTheirCanonicalIDs(t *testing.T) {
	for _, pair := range [][2]string{{"stock_pot", "stockpot"}, {"sheet_pan", "baking_sheet"}} {
		if !sameEquipmentID(pair[0], pair[1]) {
			t.Errorf("legacy ID %q should match canonical ID %q", pair[0], pair[1])
		}
	}
	profile := Profile{
		Appliances: []string{"pressure_cooker"},
		Cookware:   []string{"baking_sheet"},
		Tools:      []string{"kitchen_scale"},
	}
	candidate := Candidate{Methods: []Method{{
		ID: "legacy-sheet-pan", PreparationMode: PreparationCooking,
		RequiredAppliances: []string{"pressure_cooker"},
		RequiredCookware:   []string{"sheet_pan"},
		RequiredTools:      []string{"kitchen_scale"},
	}}}
	decision := Evaluate(profile, candidate)
	if decision.Status != Eligible || len(decision.ViableMethodIDs) != 1 {
		t.Fatalf("legacy sheet-pan requirement did not match canonical profile capability: %#v", decision)
	}
	if sameEquipmentID("stockpot", "pressure_cooker") {
		t.Fatal("distinct equipment IDs were treated as aliases")
	}
}

func TestCookingMethodCanFitAnEnabledPhysicalDeviceFunction(t *testing.T) {
	candidate := Candidate{Methods: []Method{
		{ID: "pressure-cook", PreparationMode: PreparationCooking, RequiredDeviceFunctions: []string{"pressure_cook"}},
		{ID: "oven", PreparationMode: PreparationCooking, RequiredAppliances: []string{"oven"}},
	}}
	decision := Evaluate(Profile{DeviceFunctions: []string{"pressure_cook"}}, candidate)
	if decision.Status != Eligible || len(decision.ViableMethodIDs) != 1 || decision.ViableMethodIDs[0] != "pressure-cook" {
		t.Fatalf("expected the enabled physical device function alone to fit: %#v", decision)
	}
}
