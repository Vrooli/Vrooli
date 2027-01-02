package validationmatrix

import (
	"context"
	"errors"
	"strings"
	"time"

	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
)

func blockGate(gate *domainv1.ReleaseGate, reason string) {
	gate.Passed = false
	gate.Disposition = domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED
	gate.Reason = stringPtr(reason)
}

// A late cancellation or loss of ownership cannot be overcome by a successful
// subset of required cells. Recompute from the original observation on retry.
func observedGate(run *MatrixRun, state RunState) *domainv1.ReleaseGate {
	gate := EvaluateReleaseGate(run.Matrix)
	if state == RunCancelled {
		blockGate(gate, "matrix run cancelled")
		return gate
	}
	if run.Selection.DesktopCandidate != nil && gate.GetPassed() {
		for _, record := range run.Cells {
			if !record.Cell.GetRequired() {
				continue
			}
			switch {
			case record.Identity.ArtifactDigest != run.Selection.ArtifactDigest:
				blockGate(gate, "execution did not verify the selected artifact digest")
			case record.Identity.InstallationScope != run.Selection.DesktopCandidate.InstallationScope:
				blockGate(gate, "execution did not verify the selected installation scope")
			case record.TargetKind == TargetBridge && (record.Identity.NodeID != strings.TrimPrefix(record.Cell.GetTargetId(), "bridge:") || record.Identity.JobID == ""):
				blockGate(gate, "execution did not verify the selected Bridge node and job")
			}
			if !gate.GetPassed() {
				break
			}
		}
	}
	if run.Selection.DesktopCandidate != nil && gate.GetPassed() {
		if _, _, err := windowsDelivery(releaseVerdict(run, gate)); err != nil {
			blockGate(gate, err.Error())
		}
	}
	if state != RunCompleted && gate.GetPassed() {
		blockGate(gate, "matrix run failed before completion")
	}
	return gate
}

func (s *Service) finish(run *MatrixRun) error {
	syncMatrixCells(run)
	run.CompletedAt = s.now().UTC()
	run.UpdatedAt = run.CompletedAt
	run.Gate = observedGate(run, run.State)
	if run.State == RunCompleted && !run.Gate.GetPassed() {
		run.State = RunFailed
	}
	shouldReport := run.Selection.DeploymentProfileID != "" || run.Selection.DeploymentGitCommit != ""
	if dynamic, ok := s.reporter.(interface {
		SupportsRunIdentity() bool
		HasConfiguredIdentity() bool
	}); ok && dynamic.SupportsRunIdentity() {
		shouldReport = shouldReport || dynamic.HasConfiguredIdentity()
	} else if s.reporter != nil {
		shouldReport = true
	}
	if !shouldReport {
		return s.store.Save(run)
	}
	run.ReleaseReport = ReleaseReportStatus{Required: true, ObservationState: run.State}
	return s.deliver(run)
}

func (s *Service) deliver(run *MatrixRun) error {
	status := &run.ReleaseReport
	observation := observedGate(run, status.ObservationState)
	status.Pending = true
	status.Attempts++
	status.Error = ""
	run.Gate = proto.Clone(observation).(*domainv1.ReleaseGate)
	blockGate(run.Gate, "awaiting deployment evidence acknowledgement")
	run.State = RunFailed
	if status.ObservationState == RunCancelled {
		run.State = RunCancelled
	}
	run.UpdatedAt = s.now().UTC()
	// Publish a durable blocked state before making the remote call. A lost
	// acknowledgement is retried with the same run, bytes and observation time.
	if err := s.store.Save(run); err != nil {
		return err
	}
	err := errors.New("deployment evidence reporter is unavailable")
	if s.reporter != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err = s.reporter.ReportValidationGate(ctx, releaseVerdict(cloneRun(run), observation))
	}
	if err != nil {
		status.Error = err.Error()
		blockGate(run.Gate, "deployment evidence delivery failed")
	} else {
		status.ReportedAt = s.now().UTC()
		status.Pending = false
		run.Gate = observation
		run.State = status.ObservationState
		if run.State == RunCompleted && !run.Gate.GetPassed() {
			run.State = RunFailed
		}
	}
	run.UpdatedAt = s.now().UTC()
	return s.store.Save(run)
}

func releaseVerdict(run *MatrixRun, gate *domainv1.ReleaseGate) ReleaseVerdict {
	verdict := ReleaseVerdict{
		RunID: run.RunID, MatrixID: run.Matrix.GetMatrixId(), ScenarioName: run.Matrix.GetScenarioName(),
		ArtifactDigest: run.Matrix.GetArtifactDigest(), ArtifactRef: run.Selection.Metadata["immutable_ref"],
		ProfileID: run.Selection.DeploymentProfileID, GitCommit: run.Selection.DeploymentGitCommit,
		Targets: run.Selection.Targets, Gate: proto.Clone(gate).(*domainv1.ReleaseGate),
		Matrix: run.Matrix, CompletedAt: run.CompletedAt, DesktopCandidate: run.Selection.DesktopCandidate,
	}
	if verdict.DesktopCandidate != nil {
		verdict.ArtifactRef = verdict.DesktopCandidate.ImmutableRef
	}
	for _, record := range run.Cells {
		verdict.Evidence = append(verdict.Evidence, record.Cell.GetEvidence()...)
		verdict.Executions = append(verdict.Executions, record.Identity)
	}
	return verdict
}
