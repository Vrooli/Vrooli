package deployments

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"

	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

// Device Control verifies the APK bytes separately. The Android matrix
// requires the producer's immutable APK + AAB digest, even for an APK test.
func (m androidArtifactMetadata) verifiedPair() bool {
	kind, digest, ok := strings.Cut(m.ImmutableRef, ":")
	return ok && (kind == "android-debug" || kind == "android-release") && installerHash.MatchString(digest) &&
		m.Checksum == "sha256:"+digest && strings.HasPrefix(m.APKChecksum, "sha256:") &&
		installerHash.MatchString(strings.TrimPrefix(m.APKChecksum, "sha256:"))
}

type EmulatorCheck struct {
	BuildID, Scenario, Version, Device, Hash, RunID string
}
type EmulatorResult struct {
	RunID  string
	State  matrix.RunState
	Passed bool
}

func (q EmulatorCheck) key() string {
	bind := strings.Join([]string{q.BuildID, q.Scenario, q.Version, q.Device, q.Hash, androidTemporaryJourney}, "\x00")
	return fmt.Sprintf("deployment-emulator-%x", sha256.Sum256([]byte(bind)))
}

var errEmulatorScope = errors.New("Android validation does not match the selected emulator and package")

// CheckEmulator creates an ordinary private test, never a profile release.
// A saved run ID can only read progress. A lost start response converges
// on the same producer-owned run through its build-specific idempotency key.
func (c *HTTPAndroidRamp) CheckEmulator(ctx context.Context, q EmulatorCheck) (EmulatorResult, error) {
	if !strings.HasPrefix(q.Device, "emulator-avd-") || !installerHash.MatchString(q.Hash) || q.Scenario == "" || q.Version == "" || q.BuildID == "" {
		return EmulatorResult{}, errEmulatorScope
	}
	s, err := c.service(ctx)
	if err != nil {
		return EmulatorResult{}, err
	}
	defer s.client.CloseIdleConnections()
	var run matrix.MatrixRun
	if q.RunID == "" {
		run, err = s.startEmulator(ctx, q)
	} else if matrixRunID.MatchString(q.RunID) {
		err = s.send(ctx, "/api/v1/validation/matrices/"+q.RunID, nil, nil, &run)
	} else {
		err = errEmulatorScope
	}
	if err != nil {
		return EmulatorResult{}, err
	}
	return q.result(&run)
}

func (s *androidSession) startEmulator(ctx context.Context, q EmulatorCheck) (matrix.MatrixRun, error) {
	var run matrix.MatrixRun
	ref := "android-debug:" + q.Hash
	var metadata androidArtifactMetadata
	if err := s.send(ctx, "/api/v1/android/artifacts/metadata", url.Values{"immutable_ref": {ref}}, nil, &metadata); err != nil {
		return run, err
	}
	if !metadata.matches(ref) || metadata.VersionName != q.Version {
		return run, errEmulatorScope
	}
	target, err := s.emulator(ctx, q)
	if err != nil {
		return run, err
	}
	selection := matrix.MatrixSelection{
		ScenarioName: q.Scenario, ArtifactDigest: metadata.Checksum, IdempotencyKey: q.key(), MaxConcurrency: 1,
		EnvironmentProfiles: []domain.ValidationEnvironmentProfile{domain.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL},
		Journeys:            []matrix.JourneySelection{{JourneyID: androidTemporaryJourney, Required: true}},
		Targets:             []matrix.TargetSelection{target},
		Metadata:            map[string]string{"scenario_name": q.Scenario, "immutable_ref": ref, "install_mode": "temporary", "package_name": metadata.PackageName, "version_name": metadata.VersionName},
	}
	if err = s.send(ctx, "/api/v1/android/matrices", nil, map[string]any{"artifact_ref": ref, "selection": selection}, &run); err != nil {
		return run, err
	}
	// Check the resolved cell before starting anything on Device Control.
	if _, err = q.result(&run); err != nil || run.State != matrix.RunQueued {
		return run, err
	}
	if run.Selection.Metadata["package_name"] != metadata.PackageName {
		return run, errEmulatorScope
	}
	var started matrix.MatrixRun
	err = s.send(ctx, "/api/v1/validation/matrices/"+run.RunID+"/start", nil, nil, &started)
	if started.RunID != run.RunID {
		return run, errEmulatorScope
	}
	return started, err
}

func (s *androidSession) emulator(ctx context.Context, q EmulatorCheck) (matrix.TargetSelection, error) {
	var catalog matrix.CatalogSnapshot
	if err := s.send(ctx, "/api/v1/validation/catalog", url.Values{"scenario": {q.Scenario}}, nil, &catalog); err != nil {
		return matrix.TargetSelection{}, err
	}
	for _, target := range catalog.Targets {
		if target.Descriptor.GetTargetId() == q.Device && target.Kind == matrix.TargetLocal && target.Descriptor.GetAvailable() {
			return target, nil
		}
	}
	return matrix.TargetSelection{}, errEmulatorScope
}

func (q EmulatorCheck) result(run *matrix.MatrixRun) (EmulatorResult, error) {
	if !matrixRunID.MatchString(run.RunID) || (q.RunID != "" && q.RunID != run.RunID) || run.IdempotencyKey != q.key() {
		return EmulatorResult{}, errEmulatorScope
	}
	if !validRunState(run.State) || !q.matchesMatrix(run) || !q.matchesSelection(run.Selection) || !q.matchesCell(run) {
		return EmulatorResult{}, errEmulatorScope
	}
	return EmulatorResult{run.RunID, run.State, passingGate(run)}, nil
}

func (q EmulatorCheck) matchesSelection(sel matrix.MatrixSelection) bool {
	return len(sel.Journeys) == 1 && sel.Journeys[0].JourneyID == androidTemporaryJourney &&
		len(sel.Targets) == 1 && sel.Targets[0].Kind == matrix.TargetLocal && sel.Targets[0].Descriptor.GetTargetId() == q.Device &&
		sel.Metadata["immutable_ref"] == "android-debug:"+q.Hash && sel.Metadata["version_name"] == q.Version &&
		sel.Metadata["install_mode"] == "temporary" && sel.Metadata["auth_profile_id"] == ""
}

func (q EmulatorCheck) matchesCell(run *matrix.MatrixRun) bool {
	if len(run.Cells) != 1 || run.Cells[0] == nil || run.Cells[0].TargetKind != matrix.TargetLocal {
		return false
	}
	cell := run.Cells[0].Cell
	return cell.GetTargetId() == q.Device && cell.GetScenarioName() == q.Scenario && cell.GetArtifactDigest() == "sha256:"+q.Hash &&
		cell.GetJourneyId() == androidTemporaryJourney && cell.GetApplicable() && cell.GetRequired()
}

func (q EmulatorCheck) matchesMatrix(run *matrix.MatrixRun) bool {
	m := run.Matrix
	s := run.Selection
	return m.GetMatrixId() != "" && m.GetScenarioName() == q.Scenario && m.GetArtifactDigest() == "sha256:"+q.Hash &&
		len(m.GetTargets()) == 1 && m.GetTargets()[0].GetTargetId() == q.Device &&
		s.ScenarioName == q.Scenario && s.ArtifactDigest == m.GetArtifactDigest() && s.DeploymentProfileID == "" && s.Metadata["scenario_name"] == q.Scenario
}

func passingGate(run *matrix.MatrixRun) bool {
	g := run.Gate
	return run.State == matrix.RunCompleted && run.Cells[0].Cell.GetDisposition() == domain.ValidationDisposition_VALIDATION_DISPOSITION_PASS &&
		g.GetPassed() && g.GetMatrixId() == run.Matrix.GetMatrixId() && g.GetRequiredCellCount() == 1 && g.GetPassingCellCount() == 1
}

func validRunState(state matrix.RunState) bool {
	return state == matrix.RunRunning || state == matrix.RunQueued || state.Terminal()
}
