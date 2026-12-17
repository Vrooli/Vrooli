package flows

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func semanticCalibrationFixture() (AgentWorld, *AgentInferenceEvidence, SemanticCalibrationTerminal) {
	selected, unselected := true, false
	world := AgentWorld{
		Goal:      "Open the tab that shows countdown timers.",
		StepKinds: []string{"click", "key"},
		Semantics: &strategy.SemanticSnapshot{
			Source: "uiautomator_dump", ObservedAt: time.Now().UTC(), FreshnessMS: 18,
			Elements: []strategy.SemanticElement{
				{Text: "Alarm", Clickable: true, Enabled: true},
				{Text: "Clock", Clickable: true, Enabled: true, Selected: &selected},
				{Text: "Timer", Clickable: true, Enabled: true, Selected: &unselected},
				{Text: "Stopwatch", Clickable: true, Enabled: true},
				{Text: "Private note", Clickable: true, Enabled: true, TextRedacted: true},
			},
		},
	}
	confidence := 0.82
	inference := &AgentInferenceEvidence{
		Role: SemanticOptionRole, Outcome: "selected", Provider: "ollaya", Model: "winnow:e4b", ProviderCallsMade: 1,
		CandidateOptionID: "control_002", SelectedOptionID: "control_002", CandidateConfidence: &confidence, AcceptanceThreshold: 0.75,
		LatencyMS: 85, GatewayDecideMS: 81, DeadlineClass: "warm_model", DeadlineMS: 2500,
		CostProvenance: "USAGE_PROVENANCE_UNKNOWN",
	}
	terminal := SemanticCalibrationTerminal{Kind: "selected_control", Expected: "Timer", Observed: "Timer"}
	return world, inference, terminal
}

func newSemanticCalibrationFixture(t *testing.T) (SemanticCalibrationRecord, AgentWorld, *AgentInferenceEvidence, SemanticCalibrationTerminal) {
	t.Helper()
	world, inference, terminal := semanticCalibrationFixture()
	record, err := NewSemanticCalibrationRecord(world, "0.4.0", "emu-03", "api36-emulator", "run-private-1", CalibrationGoalOnly, "", terminal, "local", inference)
	if err != nil {
		t.Fatalf("capture complete calibration record: %v", err)
	}
	return record, world, inference, terminal
}

func TestSemanticCalibrationCaptureUsesExactControllerOptionsAndTerminal(t *testing.T) {
	record, world, _, _ := newSemanticCalibrationFixture(t)
	set := buildSemanticOptionChoiceSet(world)
	if len(record.Options) != len(set.Options) || len(record.Options) != 7 {
		t.Fatalf("captured option count %d differs from exact controller set %d: %#v", len(record.Options), len(set.Options), record.Options)
	}
	if record.ExpectedOptionID != "control_002" || record.CandidateOptionID != record.ExpectedOptionID || record.Terminal.Expected != record.Terminal.Observed {
		t.Fatalf("capture lost exact typed target: %#v", record)
	}
	if record.Options[1].Description != "Clock (currently selected)" || record.Options[2].Description != "Timer (not currently selected)" {
		t.Fatalf("known per-option state missing: %#v", record.Options)
	}
	if record.SnapshotElements != len(world.Semantics.Elements) || record.SnapshotTruncated || record.SnapshotSource != "uiautomator_dump" {
		t.Fatalf("snapshot provenance incomplete: %#v", record)
	}
	if record.InputProvenance != "gateway_not_reported" || record.OutputProvenance != "gateway_not_reported" || record.CostProvenance != "USAGE_PROVENANCE_UNKNOWN" || record.CostMicros != nil {
		t.Fatalf("missing provider token/cost fields must be explicitly unknown: %#v", record)
	}
	if err := SemanticCalibrationRecordValid(record); err != nil {
		t.Fatalf("valid record rejected: %v", err)
	}
}

func TestSemanticCalibrationRetainsMismatchedTypedReadbackForAbstentionAccounting(t *testing.T) {
	world, inference, terminal := semanticCalibrationFixture()
	terminal.Observed = "Clock"
	record, err := NewSemanticCalibrationRecord(world, "0.5.0", "emu-clock-choice", "api36-emulator", "run-mismatch", CalibrationGoalOnly, "", terminal, "local", inference)
	if err != nil {
		t.Fatal(err)
	}
	if record.TerminalVerified || record.Terminal.Expected != "Timer" || record.Terminal.Observed != "Clock" {
		t.Fatalf("mismatched typed readback must remain explicit and unverified: %#v", record)
	}
	if err := SemanticCalibrationRecordValid(record); err != nil {
		t.Fatalf("consistent failed terminal evidence must remain a valid calibration row: %v", err)
	}
}

func TestSemanticCalibrationMetadataIsExplicitAndMatchesProductionStateShape(t *testing.T) {
	metadata := SemanticCalibrationMetadata{SuiteVersion: "0.5.0", TaskID: "emu-clock-choice", Target: "api36-emulator", Representation: CalibrationGoalOnly}
	if err := ValidateSemanticCalibrationMetadata(metadata); err != nil {
		t.Fatalf("production goal-only metadata rejected: %v", err)
	}
	metadata.ScreenContext = "Clock tab"
	if err := ValidateSemanticCalibrationMetadata(metadata); err == nil {
		t.Fatal("live goal-only capture must not claim an unprovided screen context")
	}
	metadata.ScreenContext = ""
	metadata.Representation = CalibrationScreenAndGoal
	if err := ValidateSemanticCalibrationMetadata(metadata); err == nil {
		t.Fatal("live capture must report the actual production goal-only representation")
	}
}

func TestSemanticCalibrationRequiresCompleteFreshLocalDecisionAndTypedReadback(t *testing.T) {
	world, inference, terminal := semanticCalibrationFixture()
	tests := []struct {
		name string
		edit func(*AgentWorld, *AgentInferenceEvidence, *SemanticCalibrationTerminal)
	}{
		{"truncated snapshot", func(w *AgentWorld, _ *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {
			w.Semantics.Truncated = true
		}},
		{"stale snapshot", func(w *AgentWorld, _ *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {
			w.Semantics.FreshnessMS = 501
		}},
		{"missing source", func(w *AgentWorld, _ *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {
			w.Semantics.Source = ""
		}},
		{"no provider call", func(_ *AgentWorld, e *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {
			e.ProviderCallsMade = 0
		}},
		{"nonlocal", func(_ *AgentWorld, _ *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {}},
		{"terminal not typed", func(_ *AgentWorld, _ *AgentInferenceEvidence, p *SemanticCalibrationTerminal) {
			p.Kind = "text_contains"
		}},
		{"not offered", func(w *AgentWorld, _ *AgentInferenceEvidence, p *SemanticCalibrationTerminal) {
			p.Expected, p.Observed = "World clock", "World clock"
		}},
		{"redacted only", func(w *AgentWorld, _ *AgentInferenceEvidence, _ *SemanticCalibrationTerminal) {
			w.Semantics.Elements = []strategy.SemanticElement{{Text: "Hidden", Clickable: true, Enabled: true, TextRedacted: true}}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w, e, p := world, *inference, terminal
			evidence := &e
			tc.edit(&w, evidence, &p)
			locality := "local"
			if tc.name == "nonlocal" {
				locality = "hosted"
			}
			if _, err := NewSemanticCalibrationRecord(w, "0.4.0", "emu-03", "api36-emulator", "run-1", CalibrationGoalOnly, "", p, locality, evidence); err == nil {
				t.Fatal("incomplete/ineligible calibration row was accepted")
			}
		})
	}
}

func TestSemanticCalibrationRepresentationsKeepOptionsIdentical(t *testing.T) {
	world, inference, terminal := semanticCalibrationFixture()
	goalOnly, err := NewSemanticCalibrationRecord(world, "0.4.0", "emu-03", "api36-emulator", "run-1", CalibrationGoalOnly, "", terminal, "local", inference)
	if err != nil {
		t.Fatal(err)
	}
	screenAndGoal, err := NewSemanticCalibrationRecord(world, "0.4.0", "emu-03", "api36-emulator", "run-1", CalibrationScreenAndGoal, "Clock", terminal, "local", inference)
	if err != nil {
		t.Fatal(err)
	}
	if goalOnly.OptionSetSHA256 != screenAndGoal.OptionSetSHA256 || goalOnly.State == screenAndGoal.State {
		t.Fatalf("state representation comparison changed options or did not change state: goal=%#v screen=%#v", goalOnly, screenAndGoal)
	}
}

func TestSemanticCalibrationWriterUsesPrivateExclusiveFiles(t *testing.T) {
	record, _, _, _ := newSemanticCalibrationFixture(t)
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "row.json")
	if err := WriteSemanticCalibrationRecord(path, record); err != nil {
		t.Fatalf("write private record: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("record mode = %o, want 600", info.Mode().Perm())
	}
	if err := WriteSemanticCalibrationRecord(path, record); err == nil {
		t.Fatal("existing calibration record was overwritten")
	}
	publicDir := filepath.Join(t.TempDir(), "public")
	if err := os.Mkdir(publicDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := WriteSemanticCalibrationRecord(filepath.Join(publicDir, "row.json"), record); err == nil {
		t.Fatal("group/other-readable directory accepted")
	}
}
