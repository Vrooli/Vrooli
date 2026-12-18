package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestPrepareSemanticCalibrationCaptureFailsBeforeActionWithoutPrivateDestination(t *testing.T) {
	metadata := internalflows.SemanticCalibrationMetadata{
		SuiteVersion: "0.5.0", TaskID: "emu-clock-choice", Target: "api36-emulator", Representation: internalflows.CalibrationGoalOnly,
	}
	ctx := internalflows.WithSemanticCalibrationMetadata(context.Background(), metadata)
	t.Setenv(semanticCalibrationDirectoryEnv, "")
	if _, _, requested, err := prepareSemanticCalibrationCapture(ctx, "Timer"); !requested || err == nil {
		t.Fatalf("capture request without a private destination must fail preflight: requested=%t err=%v", requested, err)
	}
	if _, _, requested, err := prepareSemanticCalibrationCapture(context.Background(), "Timer"); requested || err != nil {
		t.Fatalf("ordinary agent request should not enable calibration: requested=%t err=%v", requested, err)
	}
}

func TestPrepareAndWriteSemanticCalibrationCaptureUsesPrivateLocalFile(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "calibration")
	t.Setenv(semanticCalibrationDirectoryEnv, directory)
	metadata := internalflows.SemanticCalibrationMetadata{
		SuiteVersion: "0.5.0", TaskID: "emu-clock-choice", Target: "api36-emulator", Representation: internalflows.CalibrationGoalOnly,
	}
	ctx := internalflows.WithSemanticCalibrationMetadata(context.Background(), metadata)
	prepared, gotMetadata, requested, err := prepareSemanticCalibrationCapture(ctx, "Timer")
	if err != nil || !requested || prepared != directory || gotMetadata.TaskID != metadata.TaskID {
		t.Fatalf("capture preflight failed: directory=%q metadata=%#v requested=%t err=%v", prepared, gotMetadata, requested, err)
	}
	confidence := 0.991
	world := &internalflows.AgentWorld{
		Goal: "Show the countdown timer control.", StepKinds: []string{"semantic-target", "key"},
		Semantics: &strategy.SemanticSnapshot{
			Source: "uiautomator_dump", ObservedAt: time.Now().UTC(), FreshnessMS: 4,
			Elements: []strategy.SemanticElement{
				{Text: "Clock", Clickable: true, Enabled: true, Selected: boolPointer(false)},
				{Text: "Timer", Clickable: true, Enabled: true, Selected: boolPointer(true)},
			},
		},
	}
	calls := []internalflows.AgentInferenceEvidence{{
		Role: internalflows.SemanticOptionRole, Outcome: "selected", OptionIDs: []string{"control_000", "control_001", "press_back", "press_home", "no_suitable_control"},
		CandidateOptionID: "control_001", SelectedOptionID: "control_001", CandidateConfidence: &confidence, AcceptanceThreshold: 0.75,
		Provider: "ollaya", Model: "winnow:e4b", ProviderCallsMade: 1, LatencyMS: 55, GatewayCallAttempted: true,
		CalibrationWorld: world, CalibrationRepresentation: internalflows.CalibrationGoalOnly,
	}}
	apiEvidence, err := json.Marshal(calls[0])
	if err != nil || strings.Contains(string(apiEvidence), "Timer") || strings.Contains(string(apiEvidence), "Clock") {
		t.Fatalf("private snapshot labels leaked into ordinary inference JSON: %s (err=%v)", apiEvidence, err)
	}
	paths, err := writeSemanticCalibrationCaptures(prepared, gotMetadata, "agent-run-1", "Timer", "Timer", calls)
	if err != nil || paths != 1 {
		t.Fatalf("private capture result: files=%d err=%v", paths, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one private record: entries=%d err=%v", len(entries), err)
	}
	info, err := entries[0].Info()
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("record permissions=%v err=%v, want 0600", info.Mode().Perm(), err)
	}
	contents, err := os.ReadFile(filepath.Join(directory, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var record internalflows.SemanticCalibrationRecord
	if err := json.Unmarshal(contents, &record); err != nil {
		t.Fatal(err)
	}
	if record.TaskID != metadata.TaskID || record.Target != metadata.Target || record.ExpectedOptionID != "control_001" || !record.TerminalVerified || record.Terminal.Observed != "Timer" || record.Provider != "ollaya" || record.Model != "winnow:e4b" {
		t.Fatalf("capture dropped exact task/model/terminal evidence: %#v", record)
	}
	if len(record.Options) != len(calls[0].OptionIDs) || record.Options[1].ID != "control_001" || record.Options[1].Description == "" {
		t.Fatalf("captured options do not match the controller choice set: %#v", record.Options)
	}
}

func TestSemanticCalibrationCaptureRetainsFailedTypedTerminal(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "calibration")
	metadata := internalflows.SemanticCalibrationMetadata{
		SuiteVersion: "0.5.0", TaskID: "emu-clock-choice", Target: "api36-emulator", Representation: internalflows.CalibrationGoalOnly,
	}
	confidence := 0.7
	world := &internalflows.AgentWorld{
		Goal: "Show the countdown timer control.", StepKinds: []string{"semantic-target"},
		Semantics: &strategy.SemanticSnapshot{Source: "uiautomator_dump", ObservedAt: time.Now().UTC(), FreshnessMS: 1, Elements: []strategy.SemanticElement{
			{Text: "Clock", Clickable: true, Enabled: true, Selected: boolPointer(true)},
			{Text: "Timer", Clickable: true, Enabled: true, Selected: boolPointer(false)},
		}},
	}
	calls := []internalflows.AgentInferenceEvidence{{
		Role: internalflows.SemanticOptionRole, Outcome: "selected", OptionIDs: []string{"control_000", "control_001", "no_suitable_control"}, CandidateOptionID: "control_001", SelectedOptionID: "control_001",
		CandidateConfidence: &confidence, AcceptanceThreshold: 0.75, Provider: "ollaya", Model: "winnow:e4b", ProviderCallsMade: 1,
		CalibrationWorld: world, CalibrationRepresentation: internalflows.CalibrationGoalOnly,
	}}
	written, err := writeSemanticCalibrationCaptures(directory, metadata, "agent-run-2", "Timer", "", calls)
	if err != nil || written != 1 {
		t.Fatalf("typed mismatch should be retained, not dropped: written=%d err=%v", written, err)
	}
	contents, err := os.ReadFile(filepath.Join(directory, "0.5.0-emu-clock-choice-00.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record internalflows.SemanticCalibrationRecord
	if err := json.Unmarshal(contents, &record); err != nil {
		t.Fatal(err)
	}
	if record.Terminal.Expected != "Timer" || record.Terminal.Observed != "unobserved" || record.TerminalVerified {
		t.Fatalf("mismatched readback was not preserved: %#v", record.Terminal)
	}
}

func TestSemanticCalibrationCaptureRejectsMultipleDecisionsForOneTask(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "calibration")
	metadata := internalflows.SemanticCalibrationMetadata{
		SuiteVersion: "0.5.0", TaskID: "emu-clock-choice", Target: "api36-emulator", Representation: internalflows.CalibrationGoalOnly,
	}
	world := &internalflows.AgentWorld{Goal: "Choose the countdown view", Semantics: &strategy.SemanticSnapshot{
		Source: "uiautomator_dump", ObservedAt: time.Now().UTC(), FreshnessMS: 1,
		Elements: []strategy.SemanticElement{{Text: "Clock", Clickable: true, Enabled: true, Selected: boolPointer(true)}, {Text: "Timer", Clickable: true, Enabled: true, Selected: boolPointer(false)}},
	}}
	first := internalflows.AgentInferenceEvidence{Role: internalflows.SemanticOptionRole, Provider: "ollaya", Model: "winnow:e4b", ProviderCallsMade: 1, CalibrationWorld: world, CalibrationRepresentation: internalflows.CalibrationGoalOnly}
	written, err := writeSemanticCalibrationCaptures(directory, metadata, "agent-run-3", "Timer", "Timer", []internalflows.AgentInferenceEvidence{first, first})
	if !errors.Is(err, errSemanticCalibrationMultipleDecisions) || written != 0 {
		t.Fatalf("multiple decisions should be excluded as one task sample: written=%d err=%v", written, err)
	}
	if _, err := os.Stat(filepath.Join(directory, "0.5.0-emu-clock-choice-00.json")); !os.IsNotExist(err) {
		t.Fatalf("ambiguous task generated a calibration record: stat err=%v", err)
	}
}
