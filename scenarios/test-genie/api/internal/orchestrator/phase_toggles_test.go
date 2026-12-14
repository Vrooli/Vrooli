package orchestrator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"test-genie/internal/shared"
)

func TestPhaseToggleStoreSaveAndLoadUsesStorageConfigRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_CONFIG_ROOT", root)

	store := newPhaseToggleStore()
	if store == nil {
		t.Fatal("newPhaseToggleStore() returned nil")
	}

	want := PhaseToggleConfig{
		Phases: map[string]PhaseToggle{
			"unit": {
				Disabled: true,
				Reason:   "maintenance window",
				Owner:    "platform",
			},
			"quality": {
				Disabled: false,
			},
		},
	}

	saved, err := store.Save(want)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if !saved.Phases["unit"].Disabled {
		t.Fatalf("saved unit toggle should be disabled")
	}
	if saved.Phases["unit"].AddedAt.IsZero() {
		t.Fatalf("saved unit toggle should record AddedAt")
	}
	if !saved.Phases["quality"].AddedAt.IsZero() {
		t.Fatalf("enabled quality toggle should not record AddedAt")
	}

	path := filepath.Join(root, "vrooli", phaseToggleScenarioID, phaseToggleFilename)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected toggle file at %s: %v", path, err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !loaded.Phases["unit"].Disabled {
		t.Fatalf("loaded unit toggle should be disabled")
	}
	if loaded.Phases["unit"].Reason != "maintenance window" {
		t.Fatalf("loaded unit reason = %q", loaded.Phases["unit"].Reason)
	}
	if loaded.Phases["unit"].Owner != "platform" {
		t.Fatalf("loaded unit owner = %q", loaded.Phases["unit"].Owner)
	}
	if loaded.Phases["unit"].AddedAt.IsZero() {
		t.Fatalf("loaded unit toggle should preserve AddedAt")
	}
}

func TestNormalizePhaseToggleConfigClearsAddedAtForEnabledPhases(t *testing.T) {
	now := time.Date(2026, 4, 14, 12, 0, 0, 0, time.UTC)
	cfg := PhaseToggleConfig{
		Phases: map[string]PhaseToggle{
			" Unit ": {
				Disabled: false,
				AddedAt:  now,
				Reason:   "  stale  ",
				Owner:    "  ops  ",
			},
		},
	}

	got := normalizePhaseToggleConfig(cfg, now)
	toggle, ok := got.Phases["unit"]
	if !ok {
		t.Fatalf("expected normalized unit phase")
	}
	if !toggle.AddedAt.IsZero() {
		t.Fatalf("enabled phase should clear AddedAt")
	}
	if toggle.Reason != "stale" {
		t.Fatalf("Reason = %q, want stale", toggle.Reason)
	}
	if toggle.Owner != "ops" {
		t.Fatalf("Owner = %q, want ops", toggle.Owner)
	}
}

func TestPhaseToggleReplacementPreservesDisableStart(t *testing.T) {
	t.Setenv("VROOLI_CONFIG_ROOT", t.TempDir())
	orchestrator := &SuiteOrchestrator{phaseToggles: newPhaseToggleStore()}
	started := time.Date(2026, 4, 14, 12, 0, 0, 0, time.UTC)
	for _, toggle := range []PhaseToggle{
		{Disabled: true, Reason: "initial reason", AddedAt: started},
		{Disabled: true, Reason: "revised reason"},
		{Disabled: true, Reason: "another revision", AddedAt: started.Add(time.Hour)},
	} {
		saved, err := orchestrator.SaveGlobalPhaseToggles(PhaseToggleConfig{Phases: map[string]PhaseToggle{" Unit ": toggle}})
		if got := saved.Phases["unit"]; err != nil || !got.AddedAt.Equal(started) || got.Reason != toggle.Reason {
			t.Fatalf("saved toggle = %+v, err = %v", got, err)
		}
	}
	if _, err := orchestrator.SaveGlobalPhaseToggles(PhaseToggleConfig{}); err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.SaveGlobalPhaseToggles(PhaseToggleConfig{Phases: map[string]PhaseToggle{"unit": {Disabled: true}}}); err != nil {
		t.Fatal(err)
	}
	loaded, err := orchestrator.GlobalPhaseToggles()
	if got := loaded.Phases["unit"]; err != nil || !got.Disabled || !got.AddedAt.After(started) {
		t.Fatalf("new disable interval = %+v, err = %v", got, err)
	}
}

func TestPhaseToggleCannotOmitRequiredPhaseFromComprehensiveGate(t *testing.T) {
	t.Setenv("VROOLI_CONFIG_ROOT", t.TempDir())
	t.Setenv("TEST_GENIE_SKIP_UNIT", "")
	root := t.TempDir()
	createScenarioLayout(t, root, "demo")
	orchestrator, err := NewSuiteOrchestrator(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := orchestrator.SaveGlobalPhaseToggles(PhaseToggleConfig{Phases: map[string]PhaseToggle{"unit": {Disabled: true}}}); err != nil {
		t.Fatal(err)
	}
	req := SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", RequireGateQuality: true}
	if _, err := orchestrator.PreviewExecution(req); !shared.IsValidationError(err) || !strings.Contains(err.Error(), "omits required phases: unit") {
		t.Fatalf("gate plan with omitted unit phase returned %v", err)
	}
	req.RequireGateQuality = false
	preview, err := orchestrator.PreviewExecution(req)
	if err != nil {
		t.Fatal(err)
	}
	if unit, ok := plannedPhase(preview.OmittedPhases, "unit"); !ok || len(unit.OmissionReasons) != 1 || unit.OmissionReasons[0] != "fleet_default_disabled" {
		t.Fatalf("ordinary preview lost the omission: %+v", preview.OmittedPhases)
	}
	req.RequireGateQuality = true
	req.Phases = []string{"unit"}
	if _, err := orchestrator.PreviewExecution(req); err != nil {
		t.Fatalf("scoped gate could not explicitly request unit: %v", err)
	}
}

func TestScenarioTestingConfigCannotOmitRequiredPhaseFromComprehensiveGate(t *testing.T) {
	t.Setenv("VROOLI_CONFIG_ROOT", t.TempDir())
	t.Setenv("TEST_GENIE_SKIP_UNIT", "")
	root := t.TempDir()
	dir := createScenarioLayout(t, root, "demo")
	config := filepath.Join(dir, ".vrooli", "testing.json")
	if err := os.WriteFile(config, []byte(`{"phases":{"unit":{"enabled":false}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	orchestrator, err := NewSuiteOrchestrator(root)
	if err != nil {
		t.Fatal(err)
	}
	req := SuiteExecutionRequest{ScenarioName: "demo", Preset: "comprehensive", RequireGateQuality: true}
	if _, err := orchestrator.PreviewExecution(req); !shared.IsValidationError(err) || !strings.Contains(err.Error(), "omits required phases: unit") {
		t.Fatalf("gate plan with scenario-disabled unit returned %v", err)
	}
	req.RequireGateQuality = false
	preview, err := orchestrator.PreviewExecution(req)
	if err != nil {
		t.Fatal(err)
	}
	if unit, ok := plannedPhase(preview.OmittedPhases, "unit"); !ok || len(unit.OmissionReasons) != 1 || unit.OmissionReasons[0] != "scenario_config_disabled" {
		t.Fatalf("ordinary preview lost the scenario omission: %+v", preview.OmittedPhases)
	}
}
