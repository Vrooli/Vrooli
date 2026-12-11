package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

func TestPresetExpansionKeepsRestrictionsSeparate(t *testing.T) {
	rules := ExpandPreset("vegan")
	for _, want := range []string{"animal_products", "milk", "eggs", "meat", "fish", "shellfish"} {
		found := false
		for _, got := range rules {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing rule %q in %#v", want, rules)
		}
	}
	if got, want := ExpandPreset("unknown"), ExpandPreset("vegan"); !slices.Equal(got, want) {
		t.Fatalf("unknown preset should fall back to the vegan default: got %#v, want %#v", got, want)
	}
}

func TestDraftIsSeparateUntilApply(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	s := NewService(NewSQLiteRepository(db, schedule.System()))
	ctx := context.Background()
	if _, err = s.SaveDraft(ctx, "w1", `{"step":3,"preset":"vegan","mealSlots":["breakfast"]}`, nil); err != nil {
		t.Fatal(err)
	}
	p, err := s.Get(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if p.DraftJSON == "" || p.Preset != DefaultPreset {
		t.Fatalf("draft mutated active profile: %#v", p)
	}
	expected := p.Revision
	stale := expected - 1
	if _, err := s.Apply(ctx, ApplyInput{WorkspaceID: "w1", ExpectedRevision: &stale, CompleteSetup: true}); !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("stale setup apply: %v", err)
	}
	current, err := s.Get(ctx, "w1")
	if err != nil || current.DraftJSON != p.DraftJSON {
		t.Fatalf("stale apply changed draft: %#v, %v", current, err)
	}
	p, err = s.Apply(ctx, ApplyInput{WorkspaceID: "w1", ExpectedRevision: &expected, CompleteSetup: true, Preset: "vegan", Allergies: []string{"peanut"}, Appliances: []string{"stove"}, Cookware: []string{"saucepan"}, Tools: []string{"chef_knife"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Preset != "vegan" || len(p.ActiveRules) == 0 || len(p.Allergies) != 1 {
		t.Fatalf("apply %#v", p)
	}
	p, err = s.Get(ctx, "w1")
	if err != nil || len(p.Appliances) != 1 || p.Appliances[0] != "stove" || len(p.Cookware) != 1 || p.Cookware[0] != "saucepan" || len(p.Tools) != 1 || p.Tools[0] != "chef_knife" {
		t.Fatalf("equipment selections did not round-trip: %#v, %v", p, err)
	}
	var setup struct {
		Completed bool     `json:"setupCompleted"`
		MealSlots []string `json:"mealSlots"`
	}
	if err := json.Unmarshal([]byte(p.DraftJSON), &setup); err != nil || !setup.Completed || len(setup.MealSlots) != 1 || setup.MealSlots[0] != "breakfast" {
		t.Fatalf("completed setup did not preserve meal slots: %#v, %v", setup, err)
	}
	p, err = s.Apply(ctx, ApplyInput{WorkspaceID: "w1", Preset: p.Preset, Appliances: p.Appliances, Cookware: []string{}, Tools: []string{}})
	if err != nil || len(p.Cookware) != 0 || len(p.Tools) != 0 {
		t.Fatalf("empty equipment selections should save: %#v, %v", p, err)
	}
}

func TestGetMissingProfileReturnsDomainErrorAndApplyCreatesFirstProfile(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System())
	ctx := context.Background()

	if _, err := repo.Get(ctx, "empty-workspace"); err == nil {
		t.Fatal("Get should report an absent profile")
	} else {
		var missing ErrNotFound
		if !errors.As(err, &missing) || missing.WorkspaceID != "empty-workspace" {
			t.Fatalf("Get error = %T %v, want profile.ErrNotFound for workspace", err, err)
		}
	}

	created, err := repo.Apply(ctx, ApplyInput{WorkspaceID: "empty-workspace", CostWeight: .34, EffortWeight: .33, VarietyWeight: .33})
	if err != nil {
		t.Fatalf("Apply should initialize the first profile after domain not-found: %v", err)
	}
	loaded, err := repo.Get(ctx, "empty-workspace")
	if err != nil || loaded.Revision != created.Revision || loaded.Preset != DefaultPreset || !slices.Equal(loaded.ActiveRules, ExpandPreset("vegan")) {
		t.Fatalf("first profile did not round-trip: created=%#v loaded=%#v err=%v", created, loaded, err)
	}
}

func TestProposeNeutralRankingKeepsLegacyDefaultAndPreservesExplicitChoice(t *testing.T) {
	implicit, err := Propose(Profile{}, ApplyInput{})
	if err != nil || implicit.CostWeight != .34 || implicit.EffortWeight != .33 || implicit.VarietyWeight != .33 {
		t.Fatalf("omitted weights should use the established default: %+v (%v)", implicit, err)
	}
	implicit.Revision = 1
	neutral, err := Propose(implicit, ApplyInput{UseNeutralRanking: true})
	if err != nil || neutral.CostWeight != 0 || neutral.EffortWeight != 0 || neutral.VarietyWeight != 0 {
		t.Fatalf("an explicit neutral edit should save zero weights: %+v (%v)", neutral, err)
	}
	kept, err := Propose(neutral, ApplyInput{Allergies: []string{"soy"}})
	if err != nil || kept.CostWeight != 0 || kept.EffortWeight != 0 || kept.VarietyWeight != 0 {
		t.Fatalf("a legacy food rule edit should retain neutral weights: %+v (%v)", kept, err)
	}
}

func TestSQLiteRepositoryAddsOptionalColumnsToExistingProfiles(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacySchema := `CREATE TABLE profiles (
		workspace_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, preset TEXT NOT NULL,
		preset_version INTEGER NOT NULL, active_rules_json TEXT NOT NULL,
		excluded_groups_json TEXT NOT NULL, allergies_json TEXT NOT NULL,
		appliances_json TEXT NOT NULL, cost_weight TEXT NOT NULL,
		effort_weight TEXT NOT NULL, variety_weight TEXT NOT NULL,
		draft_json TEXT NOT NULL, updated_at TEXT NOT NULL
	)`
	if _, err = db.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO profiles(workspace_id,revision,preset,preset_version,active_rules_json,excluded_groups_json,allergies_json,appliances_json,cost_weight,effort_weight,variety_weight,draft_json,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, "w1", 1, "vegan", 1, `[]`, `[]`, `[]`, `["stove"]`, "0.2", "0.4", "0.4", "", "2026-10-09T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System())
	saved, err := repo.Apply(context.Background(), ApplyInput{WorkspaceID: "w1", Preset: "vegan", Appliances: []string{"stove"}, Cookware: []string{"saucepan"}, Tools: []string{"chef_knife"}, CostWeight: .2, EffortWeight: .4, VarietyWeight: .4})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.Get(context.Background(), "w1")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 2 || loaded.Revision != 2 || len(loaded.Appliances) != 1 || loaded.Appliances[0] != "stove" || len(loaded.Cookware) != 1 || loaded.Cookware[0] != "saucepan" || len(loaded.Tools) != 1 || loaded.Tools[0] != "chef_knife" {
		t.Fatalf("legacy profile data was not preserved and extended: saved=%#v loaded=%#v", saved, loaded)
	}
	if len(loaded.KitchenDevices) != 0 {
		t.Fatalf("legacy profile should have no inferred physical devices: %#v", loaded.KitchenDevices)
	}
	if loaded.TemporaryPriorities != nil {
		t.Fatalf("legacy profile should have no temporary priorities: %#v", loaded.TemporaryPriorities)
	}
}

func TestSQLiteRepositoryGetPreservesIdenticalJSONLists(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO profiles(workspace_id,revision,preset,preset_version,active_rules_json,excluded_groups_json,allergies_json,appliances_json,cookware_json,tools_json,kitchen_devices_json,cost_weight,effort_weight,variety_weight,draft_json,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		"w1", 1, "everything", 1, `["shared"]`, `["shared"]`, `["peanut"]`, `["stove"]`, `["pan"]`, `["knife"]`, `[]`, "0.34", "0.33", "0.33", "", "2026-11-24T00:00:00Z"); err != nil {
		t.Fatal(err)
	}

	repo := NewSQLiteRepository(db, schedule.System())
	loaded, err := repo.Get(context.Background(), "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.ActiveRules) != 1 || loaded.ActiveRules[0] != "shared" || len(loaded.ExcludedGroups) != 1 || loaded.ExcludedGroups[0] != "shared" {
		t.Fatalf("identical JSON list columns must decode independently: active=%#v excluded=%#v", loaded.ActiveRules, loaded.ExcludedGroups)
	}
}

func TestKitchenDevicesRoundTripSeparatelyFromEquipmentSelections(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.System())
	ctx := context.Background()
	base, err := repo.Apply(ctx, ApplyInput{WorkspaceID: "w1", Preset: "everything", Appliances: []string{"stove"}, Cookware: []string{"saucepan"}, Tools: []string{"spatula"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []KitchenDevice{
		{ID: "device-range-main", Type: "range", Count: 1, Capacity: "5 burners", Capabilities: []string{"cooktop", "oven"}},
		{ID: "device-multicooker-main", Type: "multicooker", Count: 1, Capacity: "6 qt", Capabilities: []string{"pressure_cook"}},
	}
	if _, err = repo.Apply(ctx, ApplyInput{WorkspaceID: "w1", Preset: base.Preset, ExcludedGroups: base.ExcludedGroups, Allergies: base.Allergies, Appliances: base.Appliances, Cookware: base.Cookware, Tools: base.Tools, KitchenDevices: want, CostWeight: base.CostWeight, EffortWeight: base.EffortWeight, VarietyWeight: base.VarietyWeight}); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.Get(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.KitchenDevices) != 2 || loaded.KitchenDevices[0].ID != want[0].ID || loaded.KitchenDevices[0].Type != "range" || loaded.KitchenDevices[0].Count != 1 || loaded.KitchenDevices[0].Capacity != "5 burners" || len(loaded.KitchenDevices[0].Capabilities) != 2 || loaded.KitchenDevices[1].ID != want[1].ID || loaded.KitchenDevices[1].Capabilities[0] != "pressure_cook" {
		t.Fatalf("physical devices did not round-trip distinctly: %#v", loaded.KitchenDevices)
	}
	if loaded.Revision != base.Revision+1 || len(loaded.Appliances) != 1 || loaded.Appliances[0] != "stove" || len(loaded.Cookware) != 1 || loaded.Cookware[0] != "saucepan" || len(loaded.Tools) != 1 || loaded.Tools[0] != "spatula" {
		t.Fatalf("device save changed category selections or revision: %#v", loaded)
	}
	empty, err := repo.Apply(ctx, ApplyInput{WorkspaceID: "w1", Preset: base.Preset, ExcludedGroups: base.ExcludedGroups, Allergies: base.Allergies, Appliances: base.Appliances, Cookware: base.Cookware, Tools: base.Tools, KitchenDevices: []KitchenDevice{}, CostWeight: base.CostWeight, EffortWeight: base.EffortWeight, VarietyWeight: base.VarietyWeight})
	if err != nil || empty.KitchenDevices == nil || len(empty.KitchenDevices) != 0 {
		t.Fatalf("empty device list should be retained: %#v, %v", empty.KitchenDevices, err)
	}
}

func TestKitchenDeviceValidationRequiresIdentityTypeCapacityAndPositiveCount(t *testing.T) {
	valid := KitchenDevice{ID: "fridge-1", Type: "refrigerator", Count: 1, Capacity: "full-size"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid kitchen device rejected: %v", err)
	}
	for name, device := range map[string]KitchenDevice{
		"missing identity":   {Type: valid.Type, Count: valid.Count, Capacity: valid.Capacity},
		"missing type":       {ID: valid.ID, Count: valid.Count, Capacity: valid.Capacity},
		"non-positive count": {ID: valid.ID, Type: valid.Type, Count: 0, Capacity: valid.Capacity},
		"missing capacity":   {ID: valid.ID, Type: valid.Type, Count: valid.Count},
	} {
		t.Run(name, func(t *testing.T) {
			if err := device.Validate(); err == nil {
				t.Fatal("invalid kitchen device was accepted")
			}
		})
	}
}

func TestProfileNotFoundNamesWorkspace(t *testing.T) {
	if got, want := (ErrNotFound{WorkspaceID: "home"}).Error(), `profile for workspace "home" not found`; got != want {
		t.Fatalf("not-found message=%q want=%q", got, want)
	}
}
