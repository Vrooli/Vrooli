package pipeline

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/candidateartifact"
	"scenario-to-desktop-api/deploy"
	"scenario-to-desktop-api/shared/errors"

	sharedenv "scenario-to-desktop-api/shared/env"
)

// LPBSClientFactory creates an LPBSClient for the scenario and a lazy legacy
// credential resolver used only if the scoped service principal is unissued.
type LPBSClientFactory func(scenarioName string, resolveLegacy func() string) *deploy.LPBSClient

// DMClientFactory creates a DMClient for the profile approval gate required
// for standalone artifact staging.
type DMClientFactory func(ctx context.Context) (*deploy.DMClient, error)

// DeployStage implements the deploy stage of the pipeline.
// It uploads built artifacts to a remote LPBS instance via the local LPBS proxy.
type DeployStage struct {
	clientFactory   LPBSClientFactory
	dmClientFactory DMClientFactory
	targetRepo      *deploy.TargetRepository
	buildStore      build.Store
	custody         releaseCustody
	sourceProvider  candidateartifact.SourceProvider
	timeProvider    TimeProvider
}

// WithDeployArtifactCustody provides read access to an already-qualified
// package and the association between a release operation and that object.
func WithDeployArtifactCustody(store releaseCustody) DeployStageOption {
	return func(s *DeployStage) { s.custody = store }
}

// DeployStageOption configures a DeployStage.
type DeployStageOption func(*DeployStage)

// WithDeployClientFactory sets the LPBS client factory.
func WithDeployClientFactory(f LPBSClientFactory) DeployStageOption {
	return func(s *DeployStage) {
		s.clientFactory = f
	}
}

// WithDeployTargetRepo sets the deploy target repository.
func WithDeployTargetRepo(repo *deploy.TargetRepository) DeployStageOption {
	return func(s *DeployStage) {
		s.targetRepo = repo
	}
}

// WithDeployBuildStore supplies the durable build index used by a governed
// deploy-only run to recover the already-built candidate after a restart.
func WithDeployBuildStore(store build.Store) DeployStageOption {
	return func(s *DeployStage) {
		s.buildStore = store
	}
}

// WithDeployTimeProvider sets the time provider.
func WithDeployTimeProvider(tp TimeProvider) DeployStageOption {
	return func(s *DeployStage) {
		s.timeProvider = tp
	}
}

// WithDeployDMClientFactory sets the deployment-manager client factory.
func WithDeployDMClientFactory(f DMClientFactory) DeployStageOption {
	return func(s *DeployStage) {
		s.dmClientFactory = f
	}
}

// WithDeploySourceProvider supplies the immutable source release reader used
// to re-derive publisher license and notice evidence at release staging.
func WithDeploySourceProvider(provider candidateartifact.SourceProvider) DeployStageOption {
	return func(s *DeployStage) {
		s.sourceProvider = provider
	}
}

// NewDeployStage creates a new deploy stage.
func NewDeployStage(opts ...DeployStageOption) *DeployStage {
	s := &DeployStage{
		clientFactory:   deploy.NewLPBSClientWithLegacyResolver,
		dmClientFactory: deploy.NewDMClient,
		sourceProvider:  candidateartifact.NewS2CClient(),
		timeProvider:    NewRealTimeProvider(),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Name returns the stage name.
func (s *DeployStage) Name() string {
	return StageDeploy
}

// Dependencies returns stages that must complete before this one.
func (s *DeployStage) Dependencies() []string {
	return []string{StageSmokeTest}
}

// CanSkip returns whether this stage can be skipped.
func (s *DeployStage) CanSkip(input *StageInput) bool {
	return ShouldSkipDeploy(input.Config)
}

// Execute runs the deploy stage.
func (s *DeployStage) Execute(ctx context.Context, input *StageInput) *StageResult {
	result := newStageResult(s.Name(), s.timeProvider)

	if checkCancellation(ctx, result, s.timeProvider) {
		return result
	}
	if input.ResourceDeploymentPlan != nil && !input.ResourceDeploymentPlan.Promotable {
		failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "development-local bundle is non-promotable and cannot be deployed or published").WithRecovery(errors.RecoveryFixInput, "Restage the identical artifacts with a production release-manifest signature and rerun using --artifact-trust-mode production."))
		return result
	}

	cfg := input.Config.DeployConfig
	if cfg == nil {
		failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "deploy config not set").
			WithRecovery(errors.RecoveryRetry, "Provide --deploy-target or --deploy-to flags").
			InDomain("deploy"))
		return result
	}
	// Reopen the approved package before resolving a service token or
	// contacting LPBS. A queued operation can outlive its custody record.
	releaseBound := isReleaseStage(input.Config)
	var artifacts []*deploy.UploadRequest
	if releaseBound {
		if input.BuildResult != nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release staging requires the exact approved artifact target set from custody without build outputs").InDomain("deploy"))
			return result
		}
		upload, file, err := s.retainedUpload(ctx, input.Config)
		if err != nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, err.Error()).InDomain("deploy"))
			return result
		}
		defer file.Close()
		artifacts = append(artifacts, upload)
		appendInfo(result, "Reopened the retained candidate for the approved release")
	} else if err := authorizeReleaseStage(ctx, input.Config); err != nil {
		failStage(result, s.timeProvider, errors.New(errors.CodeValidation, err.Error()).InDomain("deploy"))
		return result
	}

	// Resolve deploy target (saved vs inline)
	scenarioName, remoteProfile, err := s.resolveTarget(cfg)
	if err != nil {
		failStage(result, s.timeProvider, errors.New(errors.CodeValidation, err.Error()).
			WithRecovery(errors.RecoveryRetry, "Check deploy target configuration").
			InDomain("deploy"))
		return result
	}
	appendInfo(result, "Deploy target: scenario=%s, profile=%s, app=%s", scenarioName, remoteProfile, cfg.AppKey)

	// Governed staging always uses the scoped LPBS service role.
	// The legacy bridge is restricted to standalone operations.
	var legacy func() string
	if !releaseBound {
		legacy = func() string { return sharedenv.ResolveSecret("LPBS_SERVICE_SECRET") }
	}
	client := s.clientFactory(scenarioName, legacy)

	// Validate remote profile session
	appendInfo(result, "Testing remote profile %q session...", remoteProfile)
	if err := client.TestRemoteProfile(ctx, remoteProfile); err != nil {
		failStage(result, s.timeProvider, errors.ErrDeployFailed(
			fmt.Errorf("remote profile test failed: %w", err), remoteProfile))
		return result
	}
	appendInfo(result, "Remote profile %q session is active", remoteProfile)

	if checkCancellation(ctx, result, s.timeProvider) {
		return result
	}

	// Commercial releases always bind the updater destination to the active
	// owner profile. A configured URL may be retained for local packaging, but
	// it cannot override the owner-derived destination for a governed release.
	updateURL := strings.TrimSpace(cfg.UpdateURL)
	if releaseBound || updateURL == "" {
		derived, err := client.DeriveUpdateURL(ctx, remoteProfile, cfg.AppKey)
		if err != nil {
			if releaseBound {
				failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, fmt.Sprintf("release-bound deploy could not derive update URL: %v", err)).
					WithRecovery(errors.RecoveryRetry, "Restore the owner update endpoint and retry the governed release.").
					InDomain("deploy"))
				return result
			}
			appendWarn(result, "Could not derive update URL: %v", err)
		} else if releaseBound {
			derived = strings.TrimSpace(derived)
			if derived == "" {
				failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, "release-bound deploy requires a non-empty owner-derived update URL").
					WithRecovery(errors.RecoveryFixInput, "Configure the owner update endpoint before retrying the governed release.").
					InDomain("deploy"))
				return result
			}
			if updateURL != "" && updateURL != derived {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("release-bound deploy update URL %q does not match owner-derived destination %q", updateURL, derived)).
					WithRecovery(errors.RecoveryFixInput, "Use the owner-derived update endpoint for this governed release.").
					InDomain("deploy"))
				return result
			}
			updateURL = derived
			appendInfo(result, "Bound update URL to owner destination: %s", updateURL)
		} else {
			updateURL = derived
			appendInfo(result, "Derived update URL: %s", updateURL)
		}
	}
	if releaseBound && strings.TrimSpace(updateURL) == "" {
		failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, "release-bound deploy requires a non-empty update URL").
			WithRecovery(errors.RecoveryFixInput, "Configure the owner update endpoint before retrying the governed release.").
			InDomain("deploy"))
		return result
	}

	// The packaged app only ever checks the feed it was built with, so publishing
	// to a different destination strands every installed copy.
	if feed := input.Config.UpdateConfig.FeedURL(); feed != "" {
		destination := strings.TrimRight(strings.TrimSpace(updateURL), "/")
		mismatch := destination != "" && feed != destination
		if input.Config.UpdateConfig.HasLocalFeed() || (releaseBound && mismatch) {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("packaged app checks %q for updates, but this deploy targets %q", feed, destination)).
				WithRecovery(errors.RecoveryFixInput, "Rebuild with --update-url set to the destination's update URL.").
				InDomain("deploy"))
			return result
		}
		if mismatch {
			appendWarn(result, "Packaged app checks %s for updates, but this deploy targets %s", feed, destination)
		}
	}

	if releaseBound {
		// No release association is recorded until the destination and feed
		// have been checked against the current owner.
		if _, err := s.custody.AssociatePromotion(cfg.ReleaseID, cfg.CandidateID, cfg.DestinationRevisionID, cfg.AuthorizationEpoch, cfg.RetainedArtifact.ObjectID); err != nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "record approved release object: "+err.Error()).InDomain("deploy"))
			return result
		}
	} else {
		// Standalone staging needs a decision for every local artifact.
		paths := s.collectArtifacts(input)
		if len(paths) == 0 {
			failStage(result, s.timeProvider, errors.New(errors.CodeArtifactNotFound, "no built artifacts available for deployment").
				WithRecovery(errors.RecoveryRetry, "Ensure build stage produces artifacts").InDomain("deploy"))
			return result
		}
		platforms := make([]string, 0, len(paths))
		for platform, path := range paths {
			platforms = append(platforms, platform)
			artifacts = append(artifacts, &deploy.UploadRequest{Platform: platform, FilePath: path})
		}
		if err := s.handleApprovalGate(ctx, input, result, cfg, platforms); err != nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, err.Error()).
				WithRecovery(errors.RecoveryRetry, "Approve the release in deployment-manager or increase --gate-timeout").
				InDomain("deploy"))
			return result
		}
		if checkCancellation(ctx, result, s.timeProvider) {
			return result
		}
	}
	uploadResults, err := s.uploadArtifacts(ctx, client, input, result, cfg, remoteProfile, artifacts)
	if err != nil {
		return result
	}

	deployResult := &DeployResult{
		Artifacts: uploadResults,
		UpdateURL: updateURL,
	}
	if releaseBound {
		ref := artifacts[0].Retained.Ref
		deployResult.SourceCommit = ref.SourceCommit
		deployResult.ReleaseVersion = ref.Prebuild.SourceBuildIdentity.BuildInputs["desktop.version"]
		deployResult.ReleaseID = cfg.ReleaseID
		deployResult.ReadinessReviewKey = cfg.ReadinessReviewKey
	}
	input.DeployResult = deployResult

	completeStage(result, s.timeProvider, deployResult)
	return result
}

func (s *DeployStage) collectArtifacts(input *StageInput) map[string]string {
	artifacts := collectArtifacts(input)
	if len(artifacts) > 0 || s.buildStore == nil || input == nil || input.Config == nil || input.Config.ArtifactManifestDigest == "" {
		return artifacts
	}

	var selected map[string]string
	for _, status := range s.buildStore.Snapshot() {
		if status == nil || status.ScenarioName != input.Config.ScenarioName {
			continue
		}
		candidate := GetReadyArtifacts(status.PlatformResults)
		if len(candidate) != len(input.Config.ExpectedArtifactDigests) || len(candidate) == 0 {
			continue
		}
		matches := true
		for platform, expected := range input.Config.ExpectedArtifactDigests {
			path, ok := candidate[platform]
			if !ok || verifyExpectedArtifactDigest(path, expected) != nil {
				matches = false
				break
			}
		}
		if matches {
			selected = candidate
			break
		}
	}
	return selected
}

func (s *DeployStage) uploadArtifacts(ctx context.Context, client *deploy.LPBSClient, input *StageInput, result *StageResult, cfg *DeployConfig, remoteProfile string, artifacts []*deploy.UploadRequest) ([]DeployArtifactResult, error) {
	var uploadResults []DeployArtifactResult
	releaseVersion := ""
	if input.Config != nil {
		releaseVersion = input.Config.Version
	}
	gitCommitHash := ""
	if input.Provenance != nil {
		gitCommitHash = input.Provenance.GitCommitHash
	}

	for _, artifact := range artifacts {
		platform := artifact.Platform
		objectID := ""
		if artifact.Retained != nil {
			objectID = artifact.Retained.Ref.ObjectID
			gitCommitHash = artifact.Retained.Ref.SourceCommit
		}
		if checkCancellation(ctx, result, s.timeProvider) {
			return nil, fmt.Errorf("cancelled")
		}

		appendInfo(result, "Uploading %s artifact", platform)
		if expected := strings.TrimSpace(input.Config.ExpectedArtifactDigests[platform]); artifact.Retained == nil && expected != "" {
			if err := verifyExpectedArtifactDigest(artifact.FilePath, expected); err != nil {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("candidate artifact binding failed for %s: %v", platform, err)).InDomain("deploy"))
				return nil, err
			}
			appendInfo(result, "Verified candidate artifact binding for %s", platform)
		}
		var appImageSignature *deploy.AppImageSignatureIdentity
		if signature, ok := cfg.AppImageSignatures[platform]; ok {
			appImageSignature = &signature
		}
		uploadResult, err := client.UploadArtifact(ctx, &deploy.UploadRequest{
			ExpectedArtifactDigest: strings.TrimSpace(input.Config.ExpectedArtifactDigests[platform]),
			AppImageSignature:      appImageSignature,
			RemoteProfile:          remoteProfile,
			ScenarioName:           input.Config.ScenarioName,
			AppKey:                 cfg.AppKey,
			Platform:               platform,
			FilePath:               artifact.FilePath,
			Retained:               artifact.Retained,
			ReleaseVersion:         releaseVersion,
			GitCommitHash:          gitCommitHash,
			ReleaseID:              cfg.ReleaseID,
			CandidateID:            cfg.CandidateID,
			DestinationRevisionID:  cfg.DestinationRevisionID,
			AuthorizationEpoch:     cfg.AuthorizationEpoch,
			ReadinessReviewKey:     cfg.ReadinessReviewKey,
			Channel:                cfg.Channel,
			ArtifactManifestDigest: input.Config.ArtifactManifestDigest,
		})
		if err != nil {
			failStage(result, s.timeProvider, errors.ErrDeployFailed(
				fmt.Errorf("upload %s artifact: %w", platform, err), remoteProfile))
			return nil, err
		}
		appendInfo(result, "Uploaded %s artifact: artifact_id=%d", platform, uploadResult.ArtifactID)
		uploadResults = append(uploadResults, DeployArtifactResult{
			ArtifactID:        uploadResult.ArtifactID,
			Platform:          uploadResult.Platform,
			SHA512:            uploadResult.SHA512,
			SHA256:            uploadResult.SHA256,
			DestinationObject: uploadResult.DestinationObject,
			CustodyObjectID:   objectID,
		})
	}
	return uploadResults, nil
}

func verifyExpectedArtifactDigest(path, expected string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	defer f.Close()
	switch {
	case strings.HasPrefix(expected, "sha256:"):
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != strings.TrimPrefix(expected, "sha256:") {
			return fmt.Errorf("sha256 mismatch")
		}
	case strings.HasPrefix(expected, "sha512:"):
		h := sha512.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != strings.TrimPrefix(expected, "sha512:") {
			return fmt.Errorf("sha512 mismatch")
		}
	default:
		return fmt.Errorf("unsupported digest %q", expected)
	}
	return nil
}

// resolveTarget determines the LPBS scenario name and remote profile from config.
// If TargetName is set, looks up the saved target. Otherwise uses inline config.
func (s *DeployStage) resolveTarget(cfg *DeployConfig) (scenarioName, remoteProfile string, err error) {
	if cfg.TargetName != "" {
		if s.targetRepo == nil {
			return "", "", fmt.Errorf("deploy target %q requested but target repository not configured", cfg.TargetName)
		}
		target, err := s.targetRepo.Get(cfg.TargetName)
		if err != nil {
			return "", "", fmt.Errorf("resolve deploy target %q: %w", cfg.TargetName, err)
		}
		if cfg.DeploymentManagerProfileID == "" && target.DeploymentManagerProfileID != "" {
			cfg.DeploymentManagerProfileID = target.DeploymentManagerProfileID
		}
		return target.ScenarioName, target.RemoteProfile, nil
	}

	// Inline config
	if cfg.ScenarioName == "" {
		return "", "", fmt.Errorf("either target_name or scenario_name must be provided")
	}
	if cfg.RemoteProfile == "" {
		return "", "", fmt.Errorf("remote_profile is required when using inline deploy config")
	}
	return cfg.ScenarioName, cfg.RemoteProfile, nil
}

// parseDurationOr parses a duration string, returning fallback if empty or invalid.
func parseDurationOr(s string, fallback time.Duration) time.Duration {
	if s == "" {
		return fallback
	}
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	return fallback
}

// handleApprovalGate waits only on existing review records. A missing
// approval must be requested in Deployment Manager by an authorized operator.
func (s *DeployStage) handleApprovalGate(ctx context.Context, input *StageInput, result *StageResult, cfg *DeployConfig, platforms []string) error {
	if strings.TrimSpace(cfg.DeploymentManagerProfileID) == "" || input.Provenance == nil || strings.TrimSpace(input.Provenance.GitCommitHash) == "" || len(platforms) == 0 {
		return fmt.Errorf("deployment-manager profile, commit and artifact platforms are required for approval")
	}
	dmClient, err := s.dmClientFactory(ctx)
	if err != nil {
		return fmt.Errorf("create deployment-manager client: %w", err)
	}

	gitHash := input.Provenance.GitCommitHash
	gateTimeout := parseDurationOr(cfg.GateTimeout, DefaultGateTimeout)
	currentInterval := parseDurationOr(cfg.GatePollInterval, DefaultGatePollInterval)
	deadline := time.Now().Add(gateTimeout)

	for {
		gate, err := dmClient.CheckReleaseGate(ctx, cfg.DeploymentManagerProfileID, gitHash)
		if err != nil {
			return fmt.Errorf("check release gate: %w", err)
		}

		var blocked []string
		for _, platform := range platforms {
			status, err := gate.PlatformStatus(platform)
			if err != nil {
				return err
			}
			if status == "missing" {
				return fmt.Errorf("missing deployment-manager approval for %s at %s", platform, gitHash)
			}
			if status != "approved" {
				blocked = append(blocked, platform)
			}
		}
		if !gate.Ready && len(blocked) == 0 {
			blocked = append(blocked, "deployment-manager readiness "+gate.Reason)
		}
		if gate.Ready && len(blocked) == 0 {
			appendInfo(result, "All approval gates cleared")
			if input.GateStateReporter != nil {
				input.GateStateReporter(false)
			}
			return nil
		}

		if input.GateStateReporter != nil {
			input.GateStateReporter(true)
		}
		appendInfo(result, "Gate blocked for: %s (polling every %s)", strings.Join(blocked, ", "), currentInterval)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(currentInterval, time.Until(deadline))):
			if !time.Now().Before(deadline) {
				return fmt.Errorf("approval gate timed out after %s; blocked platforms: %s", gateTimeout, strings.Join(blocked, ", "))
			}
		}

		currentInterval *= 2
		if currentInterval > DefaultGatePollCap {
			currentInterval = DefaultGatePollCap
		}
	}
}
