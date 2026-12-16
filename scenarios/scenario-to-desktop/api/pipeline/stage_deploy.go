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

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/build"
	"scenario-to-desktop-api/deploy"
	"scenario-to-desktop-api/shared/errors"

	sharedenv "scenario-to-desktop-api/shared/env"
)

// LPBSClientFactory creates an LPBSClient for the scenario and a lazy legacy
// credential resolver used only if the scoped service principal is unissued.
type LPBSClientFactory func(scenarioName string, resolveLegacy func() string) *deploy.LPBSClient

// DMClientFactory creates a DMClient for the legacy profile approval gate used
// by non-release-bound local preparation.
type DMClientFactory func(ctx context.Context) (*deploy.DMClient, error)

// DeployStage implements the deploy stage of the pipeline.
// It uploads built artifacts to a remote LPBS instance via the local LPBS proxy.
type DeployStage struct {
	clientFactory   LPBSClientFactory
	dmClientFactory DMClientFactory
	targetRepo      *deploy.TargetRepository
	buildStore      build.Store
	custody         interface {
		Import(context.Context, artifactcustody.QualificationIdentity, io.Reader, string) (artifactcustody.ArtifactRef, error)
	}
	timeProvider TimeProvider
}

// WithDeployArtifactCustody retains exact reviewed release bytes before
// publication so downstream post-approval verification can read them. The
// deploy-only path requires an approved readiness review; it is not the
// pre-review candidate artifact producer.
func WithDeployArtifactCustody(store interface {
	Import(context.Context, artifactcustody.QualificationIdentity, io.Reader, string) (artifactcustody.ArtifactRef, error)
}) DeployStageOption {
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

// NewDeployStage creates a new deploy stage.
func NewDeployStage(opts ...DeployStageOption) *DeployStage {
	s := &DeployStage{
		clientFactory:   deploy.NewLPBSClientWithLegacyResolver,
		dmClientFactory: deploy.NewDMClient,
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
	releaseBound := strings.TrimSpace(cfg.ReleaseID) != ""
	if releaseBound {
		if strings.TrimSpace(cfg.AppKey) == "" {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires an exact app key").InDomain("deploy"))
			return result
		}
		if strings.TrimSpace(cfg.Channel) == "" {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires an exact channel").InDomain("deploy"))
			return result
		}
		if strings.TrimSpace(cfg.CandidateID) == "" || strings.TrimSpace(cfg.DestinationRevisionID) == "" || cfg.AuthorizationEpoch == 0 || strings.TrimSpace(cfg.ReadinessReviewKey) == "" {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires candidate, destination, authorization epoch, and readiness review identity").InDomain("deploy"))
			return result
		}
		if strings.TrimSpace(input.Config.ArtifactManifestDigest) == "" {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires artifact_manifest_digest").InDomain("deploy"))
			return result
		}
		if len(input.Config.ExpectedArtifactDigests) == 0 {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires expected artifact digests").InDomain("deploy"))
			return result
		}
		for platform, digest := range input.Config.ExpectedArtifactDigests {
			if strings.TrimSpace(platform) == "" || strings.TrimSpace(digest) == "" {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires a non-empty digest for every target").InDomain("deploy"))
				return result
			}
		}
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

	// The legacy bridge remains lazy and is read only if the scoped service
	// identity is confirmed unissued.
	client := s.clientFactory(scenarioName, func() string {
		return sharedenv.ResolveSecret("LPBS_SERVICE_SECRET")
	})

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

	// The legacy profile approval gate remains available for local preparation.
	// A commercial release is already authorized by deployment-manager's exact
	// readiness/release binding; consulting or creating a second approval record
	// here would create a competing release authority.
	if cfg.DeploymentManagerProfileID != "" && !releaseBound {
		platforms := collectBuiltPlatforms(input)
		if err := s.handleApprovalGate(ctx, input, result, cfg, platforms); err != nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, err.Error()).
				WithRecovery(errors.RecoveryRetry, "Approve the release in deployment-manager or increase --gate-timeout").
				InDomain("deploy"))
			return result
		}
		if checkCancellation(ctx, result, s.timeProvider) {
			return result
		}
	} else if releaseBound && cfg.DeploymentManagerProfileID != "" {
		appendInfo(result, "Release-bound deploy uses the canonical readiness review; legacy profile approval gate is skipped")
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

	// Collect artifacts from build result
	artifacts := s.collectArtifacts(input)
	if len(artifacts) == 0 {
		failStage(result, s.timeProvider, errors.New(errors.CodeArtifactNotFound, "no built artifacts available for deployment").
			WithRecovery(errors.RecoveryRetry, "Ensure build stage produces artifacts").
			WithManualSteps([]string{
				"Check if the build stage completed successfully",
				"Verify build produced artifacts for at least one platform",
			}).
			InDomain("deploy"))
		return result
	}
	if releaseBound {
		for target := range cfg.AppImageSignatures {
			if _, ok := artifacts[target]; !ok {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation,
					fmt.Sprintf("signature proof names an unapproved AppImage target %q", target)).InDomain("deploy"))
				return result
			}
		}
		expected := input.Config.ExpectedArtifactDigests
		if len(artifacts) != len(expected) {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation,
				fmt.Sprintf("release-bound deploy requires the exact approved artifact target set: expected %d, found %d", len(expected), len(artifacts))).InDomain("deploy"))
			return result
		}
		for platform := range artifacts {
			if _, ok := expected[platform]; !ok {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation,
					fmt.Sprintf("release-bound deploy produced unapproved artifact target %q", platform)).InDomain("deploy"))
				return result
			}
		}
	}
	appendInfo(result, "Found %d artifact(s) to deploy", len(artifacts))
	var custodyRefs map[string]string
	if releaseBound {
		if s.custody == nil {
			failStage(result, s.timeProvider, errors.New(errors.CodeServiceHealthError, "release artifact custody is unavailable").InDomain("deploy"))
			return result
		}
		q := cfg.CandidateQualification
		if q == nil || q.Scenario != input.Config.ScenarioName || q.ArtifactManifestDigest != input.Config.ArtifactManifestDigest || q.CandidateID != cfg.CandidateID || q.DestinationRevisionID != cfg.DestinationRevisionID || q.AuthorizationEpoch != cfg.AuthorizationEpoch || q.Channel != cfg.Channel || q.PolicyVersion <= 0 || strings.TrimSpace(q.ProfileID) == "" || strings.TrimSpace(q.CandidateCommit) == "" || len(q.Targets) != len(artifacts) {
			failStage(result, s.timeProvider, errors.New(errors.CodeValidation, "release-bound deploy requires a complete candidate qualification binding matching the artifact set").InDomain("deploy"))
			return result
		}
		custodyRefs = make(map[string]string, len(artifacts))
		qualifiedTargets := make(map[string]bool, len(q.Targets))
		for _, target := range q.Targets {
			qualifiedTargets[target] = true
		}
		for target, path := range artifacts {
			if !qualifiedTargets[target] {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("candidate qualification does not authorize target %q", target)).InDomain("deploy"))
				return result
			}
			expected := strings.TrimSpace(input.Config.ExpectedArtifactDigests[target])
			if !strings.HasPrefix(expected, "sha256:") {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("custody requires a SHA256 candidate digest for %s", target)).InDomain("deploy"))
				return result
			}
			if err := verifyExpectedArtifactDigest(path, expected); err != nil {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("candidate artifact binding failed for %s: %v", target, err)).InDomain("deploy"))
				return result
			}
			file, err := os.Open(path)
			if err != nil {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("open candidate artifact for custody: %v", err)).InDomain("deploy"))
				return result
			}
			identity := artifactcustody.QualificationIdentity{Scenario: q.Scenario, ProfileID: q.ProfileID, CandidateCommit: q.CandidateCommit, ArtifactManifestDigest: q.ArtifactManifestDigest, Target: target, Channel: q.Channel, PolicyVersion: q.PolicyVersion, CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, AuthorizationEpoch: q.AuthorizationEpoch}
			ref, importErr := s.custody.Import(ctx, identity, file, expected)
			closeErr := file.Close()
			if importErr != nil {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("retain candidate artifact %s: %v", target, importErr)).InDomain("deploy"))
				return result
			}
			if closeErr != nil {
				failStage(result, s.timeProvider, errors.New(errors.CodeValidation, fmt.Sprintf("close candidate artifact %s: %v", target, closeErr)).InDomain("deploy"))
				return result
			}
			custodyRefs[target] = ref.ObjectID
		}
	}

	// Upload each artifact
	uploadResults, err := s.uploadArtifacts(ctx, client, input, result, cfg, remoteProfile, artifacts, custodyRefs)
	if err != nil {
		return result
	}

	deployResult := &DeployResult{
		Artifacts: uploadResults,
		UpdateURL: updateURL,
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

func (s *DeployStage) uploadArtifacts(ctx context.Context, client *deploy.LPBSClient, input *StageInput, result *StageResult, cfg *DeployConfig, remoteProfile string, artifacts map[string]string, custodyRefs map[string]string) ([]DeployArtifactResult, error) {
	var uploadResults []DeployArtifactResult
	releaseVersion := ""
	if input.Config != nil {
		releaseVersion = input.Config.Version
	}
	gitCommitHash := ""
	if input.Provenance != nil {
		gitCommitHash = input.Provenance.GitCommitHash
	}

	for platform, artifactPath := range artifacts {
		if checkCancellation(ctx, result, s.timeProvider) {
			return nil, fmt.Errorf("cancelled")
		}

		appendInfo(result, "Uploading %s artifact: %s", platform, artifactPath)
		if expected := strings.TrimSpace(input.Config.ExpectedArtifactDigests[platform]); expected != "" {
			if err := verifyExpectedArtifactDigest(artifactPath, expected); err != nil {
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
			FilePath:               artifactPath,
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
			DestinationObject: uploadResult.DestinationObject,
			CustodyObjectID:   custodyRefs[platform],
		})
	}
	if cfg.ReleaseID != "" {
		staged := make([]deploy.UploadResult, 0, len(uploadResults))
		for _, artifact := range uploadResults {
			staged = append(staged, deploy.UploadResult{ArtifactID: artifact.ArtifactID, Platform: artifact.Platform, SHA512: artifact.SHA512})
		}
		if err := client.PromoteChannel(ctx, &deploy.UploadRequest{
			RemoteProfile:          remoteProfile,
			AppKey:                 cfg.AppKey,
			ReleaseID:              cfg.ReleaseID,
			CandidateID:            cfg.CandidateID,
			DestinationRevisionID:  cfg.DestinationRevisionID,
			AuthorizationEpoch:     cfg.AuthorizationEpoch,
			ReadinessReviewKey:     cfg.ReadinessReviewKey,
			Channel:                cfg.Channel,
			ArtifactManifestDigest: input.Config.ArtifactManifestDigest,
		}, staged); err != nil {
			failStage(result, s.timeProvider, errors.ErrDeployFailed(fmt.Errorf("promote complete artifact set: %w", err), remoteProfile))
			return nil, err
		}
		appendInfo(result, "Promoted complete artifact set to channel %s", cfg.Channel)
	}
	return uploadResults, nil
}

func verifyExpectedArtifactDigest(path, expected string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	switch {
	case strings.HasPrefix(expected, "sha256:"):
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != strings.TrimPrefix(expected, "sha256:") {
			return fmt.Errorf("sha256 mismatch")
		}
	case strings.HasPrefix(expected, "sha512:"):
		sum := sha512.Sum512(data)
		if hex.EncodeToString(sum[:]) != strings.TrimPrefix(expected, "sha512:") {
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

// handleApprovalGate creates pending approvals and polls until the legacy gate
// clears or times out. Release-bound publication already carries the exact
// candidate, destination and approved readiness identity from deployment-manager
// and must never create a second approval path.
func (s *DeployStage) handleApprovalGate(ctx context.Context, input *StageInput, result *StageResult, cfg *DeployConfig, platforms []string) error {
	dmClient, err := s.dmClientFactory(ctx)
	if err != nil {
		return fmt.Errorf("create deployment-manager client: %w", err)
	}

	gitHash := ""
	if input.Provenance != nil {
		gitHash = input.Provenance.GitCommitHash
	}

	if err := s.createPlatformApprovals(ctx, dmClient, result, cfg, gitHash, platforms); err != nil {
		return err
	}

	gateTimeout := parseDurationOr(cfg.GateTimeout, DefaultGateTimeout)
	pollInterval := parseDurationOr(cfg.GatePollInterval, DefaultGatePollInterval)

	return s.pollGate(ctx, dmClient, input, result, cfg, gitHash, gateTimeout, pollInterval)
}

func (s *DeployStage) createPlatformApprovals(ctx context.Context, dmClient *deploy.DMClient, result *StageResult, cfg *DeployConfig, gitHash string, platforms []string) error {
	appendInfo(result, "Creating approval requests for %d platform(s)...", len(platforms))
	for _, platform := range platforms {
		if _, err := dmClient.CreateApproval(ctx, cfg.DeploymentManagerProfileID, gitHash, platform); err != nil {
			return fmt.Errorf("create approval for %s: %w", platform, err)
		}
	}
	appendInfo(result, "Approval requests created, checking gate status...")
	return nil
}

func (s *DeployStage) pollGate(ctx context.Context, dmClient *deploy.DMClient, input *StageInput, result *StageResult, cfg *DeployConfig, gitHash string, gateTimeout, pollInterval time.Duration) error {
	deadline := time.Now().Add(gateTimeout)
	currentInterval := pollInterval

	for {
		gate, err := dmClient.CheckReleaseGate(ctx, cfg.DeploymentManagerProfileID, gitHash)
		if err != nil {
			return fmt.Errorf("check release gate: %w", err)
		}

		blocked := gate.BlockedPlatforms()
		if len(blocked) == 0 {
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

		if time.Now().After(deadline) {
			return fmt.Errorf("approval gate timed out after %s; blocked platforms: %s", gateTimeout, strings.Join(blocked, ", "))
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(currentInterval):
		}

		currentInterval *= 2
		if currentInterval > DefaultGatePollCap {
			currentInterval = DefaultGatePollCap
		}
	}
}

// collectBuiltPlatforms returns the list of platforms with ready artifacts.
func collectBuiltPlatforms(input *StageInput) []string {
	if input.BuildResult == nil {
		return nil
	}
	var platforms []string
	for platform, pr := range input.BuildResult.PlatformResults {
		if pr != nil && pr.Status == BuildStatusReady {
			platforms = append(platforms, platform)
		}
	}
	return platforms
}
