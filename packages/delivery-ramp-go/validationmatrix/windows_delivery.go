package validationmatrix

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const WindowsDeliveryKind = "windows-delivery-v1"

// WindowsDelivery is emitted by the executing owner on the required workflow
// cell. It is deliberately absent from MatrixSelection and from launch traces.
// Package hashes refer to desktopupdate.WindowsPackage.Digest after measurement
// of the publisher, installed files and signed installer. Task witnesses never
// carry saved text, paths or screen contents.
type WindowsDelivery struct {
	WorkflowSHA256     string      `json:"workflow_sha256"`
	InstalledPackage   string      `json:"installed_package"`
	PredecessorPackage string      `json:"predecessor_package"`
	RecoveredPackage   string      `json:"recovered_package"`
	ReplacedPackage    string      `json:"replaced_package"`
	SavedTask          string      `json:"saved_task"`
	ReopenedTask       string      `json:"reopened_task"`
	RecoveredTask      string      `json:"recovered_task"`
	ReplacedTask       string      `json:"replaced_task"`
	PreservedTask      string      `json:"preserved_task"`
	WorkArea           DesktopRect `json:"work_area"`
	Window             DesktopRect `json:"window"`
	InstalledAt        time.Time   `json:"installed_at"`
	SavedAt            time.Time   `json:"saved_at"`
	ReopenedAt         time.Time   `json:"reopened_at"`
	InterruptedAt      time.Time   `json:"interrupted_at"`
	RecoveredAt        time.Time   `json:"recovered_at"`
	ReplacedAt         time.Time   `json:"replaced_at"`
	UninstalledAt      time.Time   `json:"uninstalled_at"`
	// Count observed removals, including the installer-created uninstaller.
	RemovedFiles int64 `json:"removed_files"`
}

// DesktopRect uses the same logical desktop coordinates for the window
// and its monitor's usable work area. Secondary screens can be negative.
type DesktopRect struct {
	Left   int32 `json:"left"`
	Top    int32 `json:"top"`
	Right  int32 `json:"right"`
	Bottom int32 `json:"bottom"`
}

func (w DesktopRect) inside(area DesktopRect) bool {
	return w.Left < w.Right && w.Top < w.Bottom && area.Left <= w.Left && area.Top <= w.Top && area.Right >= w.Right && area.Bottom >= w.Bottom
}

func (w *WindowsDelivery) check(start, end time.Time) error {
	if w == nil || !validSHA256(w.WorkflowSHA256) || !validSHA256(w.InstalledPackage) || !validSHA256(w.PredecessorPackage) ||
		w.RecoveredPackage != w.PredecessorPackage || w.ReplacedPackage != w.InstalledPackage || w.RemovedFiles <= 1 {
		return errors.New("missing installation, recovery, replacement or removal measurement")
	}
	if !validSHA256(w.SavedTask) || w.SavedTask != w.ReopenedTask || w.SavedTask != w.RecoveredTask ||
		w.SavedTask != w.ReplacedTask || w.SavedTask != w.PreservedTask {
		return errors.New("saved work did not survive every tested transition")
	}
	if !w.Window.inside(w.WorkArea) {
		return errors.New("application window outside the measured work area")
	}
	if start.IsZero() || w.InstalledAt.Before(start) || w.UninstalledAt.After(end) {
		return errors.New("delivery observations outside the measured run")
	}
	last := w.InstalledAt
	for _, at := range []time.Time{w.SavedAt, w.ReopenedAt, w.InterruptedAt, w.RecoveredAt, w.ReplacedAt, w.UninstalledAt} {
		if !at.After(last) {
			return errors.New("delivery observations missing or out of order")
		}
		last = at
	}
	return nil
}

func cloneExecution(value ExecutionIdentity) ExecutionIdentity {
	if value.Windows != nil {
		copy := *value.Windows
		value.Windows = &copy
	}
	return value
}

// Bind one normal workflow cell and its executing machine to the complete
// measurement. Public matrix readback can recover this projection, while the
// release ledger retains only its producer-owned checksum and coordinates.
func windowsDelivery(v ReleaseVerdict) (*WindowsDelivery, *commonv1.EvidenceRef, error) {
	var proof *WindowsDelivery
	var ref *commonv1.EvidenceRef
	for i, exec := range v.Executions {
		w := exec.Windows
		if w == nil {
			continue
		}
		c := v.DesktopCandidate
		if proof != nil || c == nil || c.Format != "nsis" || c.InstallationScope == "" || c.InstallationScope != exec.InstallationScope ||
			v.RunID != exec.RunID || v.ArtifactDigest != exec.ArtifactDigest || i >= len(v.Matrix.GetCells()) {
			return nil, nil, errors.New("ambiguous or unrelated Windows delivery measurement")
		}
		cell := v.Matrix.GetCells()[i]
		if !cell.GetRequired() || cell.GetEnvironmentProfile() != domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL ||
			cell.GetDisposition() != domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS || cell.GetCompletedAt() == nil || v.Matrix.GetCreatedAt() == nil {
			return nil, nil, errors.New("Windows delivery requires the completed normal workflow")
		}
		if err := w.check(v.Matrix.GetCreatedAt().AsTime(), cell.GetCompletedAt().AsTime()); err != nil {
			return nil, nil, err
		}
		if cell.GetCompletedAt().AsTime().After(v.CompletedAt) {
			return nil, nil, errors.New("cell completed after the matrix")
		}
		var observation *domainv1.WorkflowObservation
		for _, item := range cell.GetEvidence() {
			if item.GetKind() == domainv1.LayeredEvidence_KIND_BAS_WORKFLOW && item.GetSha256() == w.WorkflowSHA256 &&
				matchesObservation(v.Matrix, cell, item.GetWorkflow()) {
				if observation != nil {
					return nil, nil, errors.New("ambiguous workflow measurement")
				}
				observation = item.GetWorkflow()
			}
		}
		if observation == nil {
			return nil, nil, errors.New("delivery requires the measured workflow reference")
		}
		wire, err := proto.MarshalOptions{Deterministic: true}.Marshal(observation)
		if err != nil {
			return nil, nil, err
		}
		payload, err := json.Marshal(struct {
			Run, Matrix, Cell, Scenario, Profile, Commit string
			Candidate                                    DesktopCandidate
			Workflow                                     []byte
			Execution                                    ExecutionIdentity
		}{v.RunID, v.MatrixID, cell.GetCellId(), v.ScenarioName, v.ProfileID, v.GitCommit, *c, wire, exec})
		if err != nil {
			return nil, nil, err
		}
		proof = w
		ref = &commonv1.EvidenceRef{
			Producer: "scenario-to-desktop", ArtifactId: v.RunID + ":" + cell.GetCellId() + ":delivery", Kind: WindowsDeliveryKind,
			Checksum: fmt.Sprintf("sha256:%x", sha256.Sum256(payload)), SizeBytes: int64(len(payload)), CreatedAt: timestamppb.New(w.UninstalledAt),
		}
	}
	return proof, ref, nil
}

// CheckWindowsDelivery requires both a current ledger observation and the
// producer's acknowledged terminal matrix. Rebuild the original verdict from
// measured cells, never from free-form detail or externally supplied counts.
func CheckWindowsDelivery(run *MatrixRun, expected *commonv1.TargetVerdict) (*WindowsDelivery, error) {
	if run == nil || run.Matrix == nil || run.RunID != expected.GetRunId() || run.RunID != run.Matrix.GetRunId() ||
		run.State != RunCompleted || !run.ReleaseReport.Required || run.ReleaseReport.Pending || run.ReleaseReport.Error != "" ||
		run.ReleaseReport.ObservationState != RunCompleted || run.ReleaseReport.ReportedAt.IsZero() || run.CompletedAt.IsZero() ||
		len(run.Cells) == 0 || len(run.Cells) != len(run.Matrix.GetCells()) || !run.Gate.GetPassed() {
		return nil, errors.New("no acknowledged terminal Windows matrix")
	}
	for i, record := range run.Cells {
		if record == nil || record.Cell == nil || !proto.Equal(record.Cell, run.Matrix.GetCells()[i]) {
			return nil, errors.New("stored matrix cells differ from measured records")
		}
	}
	gate := observedGate(run, run.State)
	if !gate.GetPassed() || !proto.Equal(gate, run.Gate) {
		return nil, errors.New("Windows release gate no longer passes")
	}
	v := releaseVerdict(run, gate)
	reporter := DeploymentReporter{producer: "scenario-to-desktop", ramp: "scenario-to-desktop", platform: "desktop"}
	observed, err := reporter.targetVerdict(v)
	if err != nil || !proto.Equal(observed, expected) {
		return nil, errors.New("Windows delivery readback differs from the ledger")
	}
	proof, _, err := windowsDelivery(v)
	if err != nil || proof == nil || strings.TrimSpace(v.ScenarioName) == "" {
		return nil, errors.New("missing installed Windows delivery observations")
	}
	copy := *proof
	return &copy, nil
}
