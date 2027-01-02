package nodebootstrap

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// BootstrapReport is the durable, non-secret local record of the most recent
// `vrooli node join` execution. It lets `vrooli node status` report what the
// last bootstrap attempt actually did (including exact failure step/detail)
// instead of forcing the operator to re-read console markers.
//
// Pairing codes, credential passphrases, and other secrets are never recorded.
const BootstrapReportVersion = 1

const (
	BootstrapOutcomeRunning = "running"
	BootstrapOutcomeSuccess = "success"
	BootstrapOutcomeFailed  = "failed"

	BootstrapStepOK   = "ok"
	BootstrapStepSkip = "skip"
	BootstrapStepFail = "fail"
)

// BootstrapStepRecord is one executed, skipped, or failed bootstrap step.
type BootstrapStepRecord struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// BootstrapReport is written atomically after every bootstrap step so a crash
// or interrupted run still leaves the last observed state queryable.
type BootstrapReport struct {
	Version         int                   `json:"version"`
	StartedAt       string                `json:"started_at"`
	FinishedAt      string                `json:"finished_at,omitempty"`
	Outcome         string                `json:"outcome"`
	ExitCode        int                   `json:"exit_code,omitempty"`
	FailureStep     string                `json:"failure_step,omitempty"`
	FailureDetail   string                `json:"failure_detail,omitempty"`
	NodeName        string                `json:"node_name,omitempty"`
	NodeID          string                `json:"node_id,omitempty"`
	ControlPlaneURL string                `json:"control_plane_url,omitempty"`
	SetupProfile    string                `json:"setup_profile,omitempty"`
	Revision        string                `json:"revision,omitempty"`
	SourceIdentity  string                `json:"source_identity,omitempty"`
	Steps           []BootstrapStepRecord `json:"steps,omitempty"`
}

// BootstrapReportPath returns the canonical report location inside the agent
// state directory.
func BootstrapReportPath(stateDir string) string {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return ""
	}
	return filepath.Join(stateDir, "bootstrap-report.json")
}

// ReadBootstrapReport reads the last node-join report. A missing file is not
// an error; corrupt or unsupported files are errors so local faults surface.
func ReadBootstrapReport(stateDir string) (BootstrapReport, bool, error) {
	path := BootstrapReportPath(stateDir)
	if path == "" {
		return BootstrapReport{}, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return BootstrapReport{}, false, nil
		}
		return BootstrapReport{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	var report BootstrapReport
	if err := json.Unmarshal(data, &report); err != nil {
		return BootstrapReport{}, false, fmt.Errorf("decode %s: %w", path, err)
	}
	if report.Version != BootstrapReportVersion {
		return BootstrapReport{}, false, fmt.Errorf("decode %s: unsupported bootstrap report version %d (expected %d)", path, report.Version, BootstrapReportVersion)
	}
	return report, true, nil
}

func (e *Engine) beginReport() {
	started := e.rt.Now().UTC().Format(time.RFC3339)
	e.report = BootstrapReport{
		Version:         BootstrapReportVersion,
		StartedAt:       started,
		Outcome:         BootstrapOutcomeRunning,
		NodeName:        e.opts.NodeName,
		ControlPlaneURL: e.opts.ControlPlaneURL,
		SetupProfile:    e.opts.SetupProfile,
	}
	e.reportActive = true
}

func (e *Engine) syncReportFields() {
	e.report.NodeID = e.nodeID
	e.report.Revision = e.revisionSHA
	e.report.SourceIdentity = e.setupIdentity
	if e.opts.SetupProfile != "" {
		e.report.SetupProfile = e.opts.SetupProfile
	}
}

func (e *Engine) recordStepReport(id, status, detail string, durationMS int64) {
	if !e.reportActive {
		return
	}
	record := BootstrapStepRecord{ID: id, Status: status, Detail: detail}
	if durationMS > 0 {
		record.DurationMS = durationMS
	}
	e.report.Steps = append(e.report.Steps, record)
	e.persistReport()
}

func (e *Engine) markReportFailed(code int, step, detail string) {
	if !e.reportActive {
		return
	}
	e.report.Outcome = BootstrapOutcomeFailed
	e.report.ExitCode = code
	e.report.FailureStep = step
	e.report.FailureDetail = detail
	e.persistReport()
}

func (e *Engine) finishReport(outcome string) {
	if !e.reportActive {
		return
	}
	e.report.Outcome = outcome
	e.report.FinishedAt = e.rt.Now().UTC().Format(time.RFC3339)
	e.persistReport()
}

// persistReport writes the report only once the state directory exists. The
// preflight control-plane check must fail without creating local node state.
func (e *Engine) persistReport() {
	if !e.reportActive {
		return
	}
	path := BootstrapReportPath(e.stateDir)
	if path == "" {
		return
	}
	if info, err := os.Stat(e.stateDir); err != nil || !info.IsDir() {
		return
	}
	e.syncReportFields()
	encoded, err := json.MarshalIndent(e.report, "", "  ")
	if err != nil {
		e.logf("    warning: could not encode bootstrap report: %v", err)
		return
	}
	if err := writeFile(path, string(encoded)+"\n", 0o600); err != nil {
		e.logf("    warning: could not save bootstrap report at %s: %v", path, err)
	}
}
