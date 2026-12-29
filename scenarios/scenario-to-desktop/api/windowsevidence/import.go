package windowsevidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	shared "github.com/vrooli/api-core/windowsevidence"

	"scenario-to-desktop-api/captures"
)

// SessionPrefix names captures owned by one imported Windows evidence run.
const SessionPrefix = "windows-evidence:"

var (
	// ErrScenarioMismatch means the requested scenario differs from the pack.
	ErrScenarioMismatch = errors.New("evidence pack belongs to another scenario")
	// ErrAlreadyImported means this run already has active capture records.
	ErrAlreadyImported = errors.New("windows evidence run was already imported")
)

// Importer verifies a pack and persists its recordings into the existing
// capture store plus one path-free journey summary for evidence operations.
type Importer struct {
	Captures *captures.Service
	Verifier Verifier
	Now      func() time.Time
}

// NewImporter wires the controller-side capture owner and default verifier.
func NewImporter(service *captures.Service) *Importer {
	return &Importer{Captures: service, Verifier: DefaultVerifier(), Now: time.Now}
}

// Import verifies dir, then copies recordings without removing the pack.
func (i *Importer) Import(ctx context.Context, dir, scenario string) (ImportResult, error) {
	if i == nil || i.Captures == nil {
		return ImportResult{}, fmt.Errorf("capture service is unavailable")
	}
	scenario = strings.TrimSpace(scenario)
	if !shared.ValidScenario(scenario) {
		return ImportResult{}, fmt.Errorf("scenario must be a lowercase identifier")
	}
	verification, err := i.Verifier.VerifyDir(ctx, dir)
	if err != nil {
		return ImportResult{}, err
	}
	if verification.Pack.Scenario != scenario {
		return ImportResult{}, fmt.Errorf("%w: pack=%s requested=%s", ErrScenarioMismatch, verification.Pack.Scenario, scenario)
	}
	session := SessionPrefix + verification.Pack.RunID
	existing, err := i.Captures.Store().List(scenario)
	if err != nil {
		return ImportResult{}, fmt.Errorf("list existing captures: %w", err)
	}
	for _, item := range existing {
		if item.SourceSession == session && item.VoidedAt == nil {
			return ImportResult{}, fmt.Errorf("%w: %s", ErrAlreadyImported, verification.Pack.RunID)
		}
	}

	imported := make([]ImportedRecording, 0, len(verification.Recordings))
	savedIDs := make([]string, 0, len(verification.Recordings)+1)
	rollback := func() {
		for _, id := range savedIDs {
			_ = i.Captures.DeleteCapture(scenario, id)
		}
	}
	for _, item := range verification.Recordings {
		capture, saveErr := i.Captures.SaveCaptureCopy(scenario, captures.CaptureRecording, session, item.SourcePath, item.Recording.Width, item.Recording.Height, item.Media.DurationMs)
		if saveErr != nil {
			rollback()
			return ImportResult{}, fmt.Errorf("persist recording %q: %w", item.Recording.ID, saveErr)
		}
		savedIDs = append(savedIDs, capture.ID)
		if capture.Checksum != item.Recording.SHA256 {
			rollback()
			return ImportResult{}, fmt.Errorf("persisted recording %q checksum differs from verified bytes", item.Recording.ID)
		}
		imported = append(imported, ImportedRecording{
			RecordingID: item.Recording.ID,
			Kind:        item.Recording.Kind,
			Release:     item.Recording.Release,
			CaptureID:   capture.ID,
			Checksum:    capture.Checksum,
			Bytes:       capture.FileSizeBytes,
			DurationMs:  capture.DurationMs,
			Width:       capture.Width,
			Height:      capture.Height,
			Phases:      item.Recording.Phases,
			Artifacts:   item.Recording.Artifacts,
		})
	}

	now := time.Now
	if i.Now != nil {
		now = i.Now
	}
	summary := ImportSummary{
		SchemaVersion:    SchemaVersion,
		RunID:            verification.Pack.RunID,
		Scenario:         verification.Pack.Scenario,
		SyntheticProfile: verification.Pack.SyntheticProfile,
		OS:               verification.Pack.OS,
		Target:           verification.Pack.Target,
		PackSHA256:       verification.PackSHA256,
		ImportedAt:       now().UTC().Format(time.RFC3339Nano),
		Authority:        ImportAuthority,
		ProofAuthority:   false,
		Recordings:       imported,
	}
	summaryPath, err := writeSummaryTemp(summary)
	if err != nil {
		rollback()
		return ImportResult{}, err
	}
	defer os.Remove(summaryPath)
	summaryCapture, err := i.Captures.SaveCaptureCopy(scenario, captures.CaptureWindowsEvidence, session, summaryPath, 0, 0, 0)
	if err != nil {
		rollback()
		return ImportResult{}, fmt.Errorf("persist evidence summary: %w", err)
	}
	savedIDs = append(savedIDs, summaryCapture.ID)
	return ImportResult{
		RunID:            verification.Pack.RunID,
		Scenario:         verification.Pack.Scenario,
		PackSHA256:       verification.PackSHA256,
		SummaryCaptureID: summaryCapture.ID,
		Authority:        ImportAuthority,
		ProofAuthority:   false,
		Recordings:       imported,
	}, nil
}

func writeSummaryTemp(summary ImportSummary) (string, error) {
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode evidence summary: %w", err)
	}
	file, err := os.CreateTemp("", "windows-evidence-summary-*.json")
	if err != nil {
		return "", fmt.Errorf("create evidence summary: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(append(data, '\n')); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write evidence summary: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close evidence summary: %w", err)
	}
	return path, nil
}
