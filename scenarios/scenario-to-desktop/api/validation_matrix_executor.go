package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/captures"
	"scenario-to-desktop-api/livedesktop"
	"scenario-to-desktop-api/smoketest"
	"scenario-to-desktop-api/target"
	"scenario-to-desktop-api/validationdesktop"
	"scenario-to-desktop-api/validationprovider"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	validationmatrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

type validationArtifactFinder interface {
	FindArtifact(string) (string, error)
}

type validationArtifactByDigestFinder interface {
	FindArtifactByDigest(string, string) (string, error)
}

type validationDesktopOwner interface {
	StartSession(context.Context, livedesktop.SessionConfig) (*livedesktop.Session, error)
	StartPrivateSession(context.Context, livedesktop.SessionConfig) (*livedesktop.Session, error)
	ExecuteAction(context.Context, string, string, json.RawMessage) (*livedesktop.ActionResult, error)
	LaunchElectronValidation(context.Context, string, string, target.ElectronLaunchOptions, target.RendererExpectation) (*domainv1.AppTarget, error)
	RequestElectronValidationExit(context.Context, string) error
	WaitElectronValidationExit(context.Context, string) error
	RestartElectronValidation(context.Context, string) (*domainv1.AppTarget, error)
	StopSession(string) error
}

type validationWorkflowExecutor interface {
	Execute(context.Context, validationprovider.Request) validationprovider.Result
}

// validationMatrixLocalExecutor adapts the existing desktop smoke-test owner
// to the provider-neutral matrix contract. It does not discover or execute
// semantic workflows; those remain owned by their validation provider and are
// represented only through the cell's linked evidence.
type validationMatrixLocalExecutor struct {
	smokeService smoketest.Service
	smokeStore   smoketest.Store
	findArtifact validationArtifactFinder
	captures     *captures.Service
	desktop      validationDesktopOwner
	workflow     validationWorkflowExecutor
	builder      deliveryramp.Builder
	scenarioRoot string
}

func (e validationMatrixLocalExecutor) Execute(ctx context.Context, request validationmatrix.CellRequest) (result validationmatrix.CellResult) {
	if e.smokeService == nil || e.smokeStore == nil || e.findArtifact == nil || request.Cell == nil {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_UNAVAILABLE, Reason: "local desktop validation adapter is unavailable"}
	}
	if request.Target.GetOs() != "" && request.Target.GetOs() != runtime.GOOS ||
		request.Target.GetArchitecture() != "" && request.Target.GetArchitecture() != runtime.GOARCH {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_REFUSED, Reason: "selected desktop target does not match this execution host"}
	}
	artifactPath, err := e.findValidationArtifact(request)
	if err != nil {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_UNAVAILABLE, Reason: fmt.Sprintf("resolve desktop artifact: %v", err)}
	}
	if digest := strings.TrimSpace(request.ArtifactDigest); strings.HasPrefix(digest, "sha256:") {
		if actual, hashErr := artifactcustody.FileDigest(artifactPath); hashErr != nil {
			return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED, Reason: fmt.Sprintf("hash desktop artifact: %v", hashErr)}
		} else if actual != digest {
			return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED, Reason: fmt.Sprintf("desktop artifact digest mismatch: want %s got %s", digest, actual)}
		}
	}
	if candidate := request.DesktopCandidate; candidate != nil {
		info, err := os.Stat(artifactPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() != candidate.SizeBytes {
			return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_REFUSED, Reason: "desktop candidate artifact length is unverified"}
		}
		if candidate.InstallationScope != "" {
			return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_REFUSED, Reason: "local validation cannot attest an installed scope"}
		}
		// Bind successful evidence to bytes that stayed identical throughout
		// the execution, including an offline restart when requested.
		defer func() {
			if digest, err := artifactcustody.FileDigest(artifactPath); err == nil && digest == request.ArtifactDigest {
				result.Identity.ArtifactDigest = digest
				result.Identity.RunID = request.RunID
			} else {
				result.Disposition = domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED
				result.Reason = "desktop candidate bytes changed or disappeared during validation"
			}
		}()
	}
	if request.Journey.ExecutionMode == validationmatrix.ExecutionFixture {
		switch request.Cell.GetJourneyId() {
		case packagedWebConsoleMonetizationJourneyID:
			return e.executePackagedWebConsoleMonetizationFixture(ctx, request, artifactPath)
		default:
			return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_REFUSED, Reason: "packaged scenario fixture is not registered to a scenario-to-desktop owner"}
		}
	}
	if !strings.EqualFold(strings.TrimSpace(request.Journey.ExecutionMode), "platform") {
		return e.executeProviderJourney(ctx, request, artifactPath)
	}

	smokeID := "validation-" + request.Cell.GetCellId()
	deploymentMode := validationSmokeDeploymentMode(request.DeploymentMode, artifactPath)
	e.smokeStore.Save(&smoketest.Status{
		SmokeTestID: smokeID,
		PipelineID:  request.PipelineID, ArtifactDigest: request.ArtifactDigest,
		ScenarioName: request.Cell.GetScenarioName(),
		Platform:     e.smokeService.CurrentPlatform(),
		Status:       "running",
		ArtifactPath: artifactPath,
		StartedAt:    time.Now().UTC(),
		Logs:         []string{"validation matrix cell queued"},
		CurrentState: smoketest.StateInitializing,
		RecordingConfig: &smoketest.ScreenRecordingConfig{
			Enabled: true, DisplayWidth: 1920, DisplayHeight: 1080, FPS: 15,
		},
	})
	smoketest.RunSmokeTestRequest(ctx, e.smokeService, smoketest.SmokeTestRequest{
		SmokeTestID: smokeID, PipelineID: request.PipelineID, ArtifactDigest: request.ArtifactDigest, ScenarioName: request.Cell.GetScenarioName(), ArtifactPath: artifactPath,
		Platform: e.smokeService.CurrentPlatform(), DeploymentMode: deploymentMode,
	})
	status, ok := e.smokeStore.Get(smokeID)
	if !ok {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED, Reason: "desktop smoke-test status disappeared"}
	}
	if ctx.Err() != nil {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_NOT_RUN, Reason: "desktop cell cancelled"}
	}
	if status.Status != "passed" {
		reason := strings.TrimSpace(status.Error)
		if reason == "" {
			reason = "desktop smoke test failed"
		}
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED, Reason: reason, Evidence: smokeEvidence(status, e.captures, request)}
	}
	if strings.EqualFold(status.JourneyDisposition, "degraded") || status.PerformanceStatus == "degraded" {
		return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_DEGRADED, Reason: firstNonEmpty(status.JourneyDegradedReason, status.PerformanceReason, "desktop evidence degraded"), Evidence: smokeEvidence(status, e.captures, request)}
	}
	return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS, Reason: "desktop smoke and evidence completed", Evidence: smokeEvidence(status, e.captures, request)}
}

// validationSmokeDeploymentMode preserves an explicit matrix declaration and
// otherwise infers bundled mode only from the manifest shipped beside the
// selected AppImage. Unknown and unsupported modes remain targetless so a
// validation run never falls back to a live scenario instance.
func validationSmokeDeploymentMode(selected, artifactPath string) string {
	mode := strings.TrimSpace(strings.ToLower(selected))
	switch mode {
	case "bundled", "proxy":
		return mode
	case "":
		if hasBundledAPIService(artifactPath) {
			return "bundled"
		}
	}
	return "unknown"
}

func hasBundledAPIService(artifactPath string) bool {
	if !filepath.IsAbs(artifactPath) || filepath.Clean(artifactPath) != artifactPath {
		return false
	}
	// S2D retains a manifest sibling to the selected package. Search only the
	// bounded pipeline layout around this exact artifact, never another build.
	dir := filepath.Dir(artifactPath)
	for depth := 0; depth < 5; depth++ {
		candidates := []string{
			filepath.Join(dir, "..", "bundle", "bundle.json"),
			filepath.Join(dir, "..", "..", "..", "manifest", "platforms", "electron", "bundle", "bundle.json"),
		}
		for _, candidate := range candidates {
			data, err := os.ReadFile(filepath.Clean(candidate))
			if err != nil {
				continue
			}
			var manifest struct {
				Services []struct {
					ID string `json:"id"`
				} `json:"services"`
			}
			if json.Unmarshal(data, &manifest) != nil {
				continue
			}
			for _, service := range manifest.Services {
				if strings.EqualFold(strings.TrimSpace(service.ID), "api") {
					return true
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

func (e validationMatrixLocalExecutor) findValidationArtifact(request validationmatrix.CellRequest) (string, error) {
	if path := strings.TrimSpace(request.ArtifactPath); path != "" {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return "", fmt.Errorf("selected desktop artifact must have an absolute clean path")
		}
		digest, err := hex.DecodeString(strings.TrimPrefix(request.ArtifactDigest, "sha256:"))
		if err != nil || !strings.HasPrefix(request.ArtifactDigest, "sha256:") || len(digest) != sha256.Size {
			return "", fmt.Errorf("selected desktop artifact requires its exact SHA-256 digest")
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("selected desktop artifact is not a readable regular file")
		}
		// Execute verifies these bytes against ArtifactDigest before launch.
		// Do not rediscover a different build from the scenario source tree.
		return path, nil
	}
	scenarioName := request.Cell.GetScenarioName()
	if e.builder != nil {
		artifact, err := e.builder.Build(context.Background(), deliveryramp.BuildRequest{SourceRef: scenarioName})
		if err == nil && strings.TrimSpace(artifact.LocalPath) != "" {
			return artifact.LocalPath, nil
		}
		if err != nil {
			return "", err
		}
	}
	if finder, ok := e.findArtifact.(validationArtifactByDigestFinder); ok && strings.TrimSpace(request.ArtifactDigest) != "" {
		return finder.FindArtifactByDigest(scenarioName, request.ArtifactDigest)
	}
	return e.findArtifact.FindArtifact(scenarioName)
}

func (e validationMatrixLocalExecutor) executeProviderJourney(ctx context.Context, request validationmatrix.CellRequest, artifactPath string) validationmatrix.CellResult {
	targetAvailable := request.Target != nil && request.Target.GetAvailable()
	result := validationdesktop.Execute(ctx, validationdesktop.Dependencies{
		Desktop:  e.desktop,
		Workflow: e.workflow,
		Captures: captureReader{service: e.captures},
	}, validationdesktop.Request{
		RunID: request.RunID, CellID: request.Cell.GetCellId(), ScenarioName: request.Cell.GetScenarioName(),
		ScenarioRoot: e.scenarioRoot, ArtifactPath: artifactPath, ArtifactDigest: request.ArtifactDigest,
		JourneyID: request.Cell.GetJourneyId(), WorkflowPath: request.Journey.SourcePath,
		TargetID: request.Cell.GetTargetId(), ProfileID: profileID(request.Cell.GetEnvironmentProfile()),
		TargetAvailable: targetAvailable, DeploymentMode: request.DeploymentMode,
		BrowserAutomationStudioVariant: request.BrowserAutomationStudioVariant,
	})
	return validationmatrix.CellResult{Disposition: mapValidationDisposition(result.Disposition), Reason: result.Reason, Evidence: result.Evidence}
}

func mapValidationDisposition(disposition string) domainv1.ValidationDisposition {
	switch disposition {
	case "pass":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS
	case "failed":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED
	case "degraded":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_DEGRADED
	case "unsupported":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_UNSUPPORTED
	case "refused":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_REFUSED
	case "not_run":
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_NOT_RUN
	default:
		return domainv1.ValidationDisposition_VALIDATION_DISPOSITION_UNAVAILABLE
	}
}

type captureReader struct{ service *captures.Service }

func (r captureReader) EvidenceSummary(scenario, session, id string) (*validationdesktop.Capture, error) {
	if r.service == nil {
		return nil, fmt.Errorf("capture service is unavailable")
	}
	summary, err := r.service.SaveEvidenceSummary(scenario, session, id, captures.CaptureRecording)
	if err != nil {
		return nil, err
	}
	return &validationdesktop.Capture{ID: summary.ID, Checksum: summary.Checksum}, nil
}

func profileID(profile domainv1.ValidationEnvironmentProfile) string {
	name := strings.TrimPrefix(profile.String(), "VALIDATION_ENVIRONMENT_PROFILE_")
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

func smokeEvidence(status *smoketest.Status, captureService *captures.Service, request validationmatrix.CellRequest) []*domainv1.LayeredEvidence {
	var evidence []*domainv1.LayeredEvidence
	if captureService != nil && status.ScreenRecording != nil {
		// A journey description alone cannot supply the desktop runtime layer.
		summary, err := captureService.SaveEvidenceSummary(status.ScenarioName, "smoke-test:"+status.SmokeTestID, status.ScreenRecording.CaptureID, captures.CaptureRecording)
		if err == nil {
			media := "application/json"
			uri := "/api/v1/captures/" + status.ScenarioName + "/" + summary.ID + "/file"
			evidence = append(evidence, &domainv1.LayeredEvidence{Kind: domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME, EvidenceId: summary.ID, Uri: uri, Sha256: summary.Checksum, MediaType: &media, Redacted: true})
		}
	}
	metadata := fmt.Sprintf("scenario=%s artifact=%s target=%s cell=%s", request.Cell.GetScenarioName(), request.ArtifactDigest, request.Cell.GetTargetId(), request.Cell.GetCellId())
	digest := sha256.Sum256([]byte(metadata))
	checksum := "sha256:" + hex.EncodeToString(digest[:])
	evidence = append(evidence,
		&domainv1.LayeredEvidence{Kind: domainv1.LayeredEvidence_KIND_TARGET, EvidenceId: "target-" + request.Cell.GetTargetId(), Uri: "validation://target/" + request.Cell.GetTargetId(), Sha256: checksum, Redacted: true},
		&domainv1.LayeredEvidence{Kind: domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION, EvidenceId: "assertion-" + request.Cell.GetCellId(), Uri: "validation://assertion/" + request.Cell.GetCellId(), Sha256: checksum, Redacted: true},
	)
	return evidence
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
