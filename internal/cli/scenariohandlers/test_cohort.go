package scenariohandlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CohortRun is the deliberately narrow result needed to join canonical
// per-scenario Test Genie experience runs into one receipt.
type CohortRun struct {
	Scenario string   `json:"scenario"`
	Status   string   `json:"status"` // pass, fail, not_evaluated, error, cancelled
	RunID    string   `json:"runId,omitempty"`
	BuildID  string   `json:"buildId"` // empty when Test Genie exposes no exact build identity
	Evidence []string `json:"evidenceRefs,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// ExperienceCohortReceipt is the stable, versioned combined result emitted by
// `vrooli scenario test --cohort`. A cohort passes only when every requested
// canonical experience phase was evaluated and passed.
type ExperienceCohortReceipt struct {
	SchemaVersion     int             `json:"schemaVersion"`
	Phase             string          `json:"phase"`
	Status            string          `json:"status"`                      // passed, failed, partial, cancelled
	PersistenceStatus string          `json:"persistenceStatus,omitempty"` // stored or failed
	PersistenceError  string          `json:"persistenceError,omitempty"`
	StoredReceipt     json.RawMessage `json:"storedReceipt,omitempty"`
	Requested         []string        `json:"requestedScenarios"`
	Runs              []CohortRun     `json:"runs"`
}

type experienceRunner func(context.Context, string) (CohortRun, error)

func runExperienceCohort(ctx context.Context, targets []string, run experienceRunner) ExperienceCohortReceipt {
	r := ExperienceCohortReceipt{SchemaVersion: 1, Phase: "experience", Status: "passed", Requested: append([]string(nil), targets...)}
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			r.Status = "cancelled"
			r.Runs = append(r.Runs, CohortRun{Scenario: target, Status: "cancelled", Error: "cohort cancelled before scenario execution"})
			continue
		}
		result, err := run(ctx, target)
		result.Scenario = target
		if err != nil {
			result.Error = err.Error()
			if ctx.Err() != nil {
				result.Status = "cancelled"
			} else {
				result.Status = "error"
			}
		}
		if result.Status == "" {
			result.Status = "not_evaluated"
		}
		r.Runs = append(r.Runs, result)
		if result.Status != "pass" {
			r.Status = "failed"
		}
	}
	if len(r.Runs) < len(targets) {
		r.Status = "partial"
	}
	if ctx.Err() != nil {
		r.Status = "cancelled"
	}
	return r
}

func parseCohortResponse(scenario string, output []byte) (CohortRun, error) {
	var raw struct {
		Success     bool           `json:"success"`
		Verdict     string         `json:"verdict"`
		Status      string         `json:"status"`
		ExecutionID string         `json:"executionId"`
		RunID       string         `json:"runId"`
		Metadata    map[string]any `json:"metadata"`
		Links       map[string]any `json:"links"`
		Phases      []struct {
			Name     string   `json:"name"`
			Status   string   `json:"status"`
			Evidence []string `json:"evidenceRefs"`
			LogPath  string   `json:"logPath"`
		} `json:"phases"`
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return CohortRun{Scenario: scenario, Status: "error"}, fmt.Errorf("decode Test Genie result for %s: %w", scenario, err)
	}
	status := strings.ToLower(strings.TrimSpace(raw.Verdict))
	if status == "" {
		status = strings.ToLower(strings.TrimSpace(raw.Status))
	}
	if status == "passed" || status == "pass" {
		status = "pass"
	}
	if status == "not-evaluated" || status == "not evaluated" {
		status = "not_evaluated"
	}
	if status == "failed" {
		status = "fail"
	}
	result := CohortRun{Scenario: scenario, Status: status, RunID: raw.RunID, BuildID: safeBuildID(stringValue(raw.Metadata["buildId"]))}
	if result.RunID == "" {
		result.RunID = raw.ExecutionID
	}
	for _, phase := range raw.Phases {
		if phase.Name == "experience" {
			result.Evidence = append(result.Evidence, phase.Evidence...)
			if phase.LogPath != "" {
				result.Evidence = append(result.Evidence, phase.LogPath)
			}
		}
	}
	if len(result.Evidence) == 0 {
		if v, ok := raw.Links["evidence"].(string); ok && v != "" {
			result.Evidence = append(result.Evidence, v)
		}
	}
	if result.Status == "" {
		result.Status = "not_evaluated"
	}
	if result.Status == "pass" && !raw.Success {
		result.Status = "fail"
	}
	if result.Status != "pass" && result.Status != "fail" && result.Status != "not_evaluated" {
		return result, errors.New("Test Genie returned an unrecognized suite verdict")
	}
	return result, nil
}

func stringValue(v any) string { s, _ := v.(string); return s }

func safeBuildID(value string) string {
	if value == "" || len(value) > 256 || value != strings.TrimSpace(value) {
		return ""
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._:+-", r) {
			continue
		}
		return ""
	}
	return value
}
