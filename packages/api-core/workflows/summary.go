package workflows

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
)

// DesktopValidationContext contains only the execution coordinates proven
// by the desktop provider. Browser endpoints and local storage stay private.
type DesktopValidationContext struct {
	ContextID        string `json:"context_id"`
	ScenarioName     string `json:"scenario_name"`
	ArtifactDigest   string `json:"artifact_digest"`
	TargetID         string `json:"target_id"`
	WorkflowID       string `json:"workflow_id"`
	ProfileID        string `json:"profile_id"`
	IsolationLeaseID string `json:"isolation_lease_id"`
}

// WorkflowSummary is the Workflow Health receipt shared with desktop
// consumers. Only a successful summary without diagnostics is eligible as
// redacted evidence. The source workflow and full timeline are private.
type WorkflowSummary struct {
	RunID       string                    `json:"run_id"`
	AssetID     string                    `json:"asset_id"`
	AssetPath   string                    `json:"asset_path"`
	ExecutionID string                    `json:"execution_id,omitempty"`
	Status      string                    `json:"status"`
	Success     bool                      `json:"success"`
	Error       string                    `json:"error,omitempty"`
	StartedAt   time.Time                 `json:"started_at"`
	CompletedAt time.Time                 `json:"completed_at"`
	DurationMs  int64                     `json:"duration_ms"`
	Summary     TimelineCounts            `json:"summary"`
	Desktop     *DesktopValidationContext `json:"desktop,omitempty"`
}

type TimelineCounts struct {
	Entries          int    `json:"entries"`
	Logs             int    `json:"logs"`
	PassedAssertions uint32 `json:"passed_assertions,omitempty"`
}

// SummaryBytes fixes the exact projection covered by a provider checksum.
func (s WorkflowSummary) SummaryBytes() ([]byte, error) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// RunArtifact names the same owner-controlled directory for write and
// verification, without granting the consumer arbitrary path selection.
func RunArtifact(scenarioDir, runID, assetID string) storage.ArtifactRef {
	return storage.ArtifactRef{
		Owner: "workflow-health", Domain: "run-artifacts", Class: storage.ClassState,
		Segments: []string{summarySegment(filepath.Base(scenarioDir)), "runs", summarySegment(runID), summarySegment(assetID)},
	}
}

func summarySegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
