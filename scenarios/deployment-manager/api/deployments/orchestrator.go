// Package deployments provides deployment orchestration for bundled desktop apps.
package deployments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"deployment-manager/build"
	"deployment-manager/bundles"
	"deployment-manager/profiles"
	"deployment-manager/releases"
	"deployment-manager/shared"

	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"

	repocontract "github.com/vrooli/repo-contract-go"
)

// DeployDesktopRequest is the request for orchestrated desktop deployment.
type DeployDesktopRequest struct {
	WindowsPredecessorDigest string `json:"-"`
	WindowsPackageDigest     string `json:"-"`
	// OperationID is set only by the durable release-operation owner.
	OperationID string `json:"-"`
	// ProfileID is the profile to deploy (required)
	ProfileID  string `json:"profile_id"`
	StrategyID string `json:"strategy_id,omitempty"`
	// OutputDir is where to place the bundle manifest and binaries
	OutputDir string `json:"output_dir,omitempty"`
	// Platforms to build for (optional, defaults to all)
	Platforms []string `json:"platforms,omitempty"`
	// SkipBuild skips binary compilation
	SkipBuild bool `json:"skip_build,omitempty"`
	// SkipValidation skips pre-flight validation
	SkipValidation bool `json:"skip_validation,omitempty"`
	// SkipPackaging skips invoking scenario-to-desktop (just assembles manifest and builds binaries)
	SkipPackaging bool `json:"skip_packaging,omitempty"`
	// SkipInstallers skips building platform installers (MSI/PKG/AppImage)
	SkipInstallers bool `json:"skip_installers,omitempty"`
	// DeploymentMode is the mode for the desktop app (bundled, external-server, cloud-api)
	DeploymentMode string `json:"deployment_mode,omitempty"`
	// Distribution selects direct or an explicitly opted-in app-store channel.
	Distribution        string `json:"distribution,omitempty"`
	BundleTunnelManager bool   `json:"bundle_tunnel_manager,omitempty"`
	// DryRun shows what would be done without doing it
	DryRun bool `json:"dry_run,omitempty"`
	// SigningConfig is the optional signing configuration to apply before building
	// This is passed directly to scenario-to-desktop's signing API
	SigningConfig map[string]interface{} `json:"signing_config,omitempty"`
	// TimeoutSeconds allows callers to override the orchestration timeout window
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// VisualValidation enables screen-recorded smoke test validation before publishing
	VisualValidation bool `json:"visual_validation,omitempty"`
	// GitCommitHash ties this deployment to a specific source commit.
	// When provided, the release gate is checked: all required platforms must be
	// approved for this exact commit before deployment proceeds.
	GitCommitHash string `json:"git_commit_hash,omitempty"`
	// ReleaseID, when set, wires this deployment into an existing release
	// record allocated by POST /api/v1/profiles/{id}/releases/start.
	ReleaseID string `json:"release_id,omitempty"`
	// Channel is the release channel (stable, beta, ...) forwarded to S2D
	// and mapped to LPBS variant_key on apply.
	Channel string `json:"channel,omitempty"`
	// ReleaseVersion mirrors scenario-to-desktop's Config.Version and flows
	// to LPBS so the verify endpoint has an expected version to match.
	ReleaseVersion string `json:"release_version,omitempty"`
	// CandidateID binds the deployment to the immutable build candidate.
	CandidateID string `json:"candidate_id,omitempty"`
	// ArtifactDigest binds the deployment to the candidate's canonical artifact
	// manifest digest. It must survive every owner handoff.
	ArtifactDigest string `json:"artifact_digest,omitempty"`
	// ExpectedArtifactDigests binds each exact target to its finalized bytes.
	ExpectedArtifactDigests map[string]string                                `json:"expected_artifact_digests,omitempty"`
	RetainedArtifact        *pipelinev1.CandidateArtifactRef                 `json:"-"`
	AppImageSignatures      map[string]*pipelinev1.AppImageSignatureIdentity `json:"-"`
	// DestinationRevisionID binds publication to the exact destination config.
	DestinationRevisionID string `json:"destination_revision_id,omitempty"`
	// AuthorizationEpoch prevents an old approval from authorizing a new release.
	AuthorizationEpoch uint64 `json:"authorization_epoch,omitempty"`
	// IdempotencyKey makes repeated lifecycle requests resolve to one operation.
	IdempotencyKey     string                      `json:"idempotency_key,omitempty"`
	AuthorizationCheck func(context.Context) error `json:"-"`
	// ReadinessReviewKey is the approved review the release started under;
	// the cloud owner re-checks it before any publication effect.
	ReadinessReviewKey     string `json:"readiness_review_key,omitempty"`
	ReadinessPolicyVersion int    `json:"readiness_policy_version,omitempty"`
	// CloudManifest opts this governed release into scenario-to-cloud's VPS
	// lifecycle. The cloud service remains the owner of secrets and remote
	// effects; DM records the receipt it returns.
	CloudManifest                     json.RawMessage `json:"cloud_manifest,omitempty"`
	CloudExistingDeploymentID         string          `json:"cloud_existing_deployment_id,omitempty"`
	CloudTargetID                     string          `json:"cloud_target_id,omitempty"`
	CloudDataCompatibility            string          `json:"cloud_data_compatibility,omitempty"`
	CloudExpectedTargetFingerprint    string          `json:"cloud_expected_target_fingerprint,omitempty"`
	CloudExpectedDeploymentFence      uint64          `json:"cloud_expected_deployment_fence,omitempty"`
	CloudExpectedCurrentBundleSHA256  string          `json:"cloud_expected_current_bundle_sha256,omitempty"`
	CloudExpectedCurrentReleaseDigest string          `json:"cloud_expected_current_release_digest,omitempty"`
	CloudDeploymentName               string          `json:"cloud_deployment_name,omitempty"`
	CloudBundlePath                   string          `json:"cloud_bundle_path,omitempty"`
	CloudBundleSHA256                 string          `json:"cloud_bundle_sha256,omitempty"`
	CloudBundleSizeBytes              int64           `json:"cloud_bundle_size_bytes,omitempty"`
	CloudReviewedPlanDigest           string          `json:"cloud_reviewed_plan_digest,omitempty"`
	CloudCandidateReleaseDigest       string          `json:"cloud_candidate_release_digest,omitempty"`
	CloudCandidateSourceRevision      string          `json:"cloud_candidate_source_revision,omitempty"`
	CloudStagingOperationID           string          `json:"-"`
	CloudComputeManagerInstanceID     string          `json:"cloud_compute_manager_instance_id,omitempty"`
	CloudRunPreflight                 bool            `json:"cloud_run_preflight,omitempty"`
}

// DeployDesktopResponse is the response from orchestrated deployment.
type DeployDesktopResponse struct {
	Status            string                  `json:"status"`
	ProfileID         string                  `json:"profile_id"`
	Scenario          string                  `json:"scenario"`
	Steps             []OrchestrationStep     `json:"steps"`
	ManifestPath      string                  `json:"manifest_path,omitempty"`
	BuildResults      *build.BuildAllResult   `json:"build_results,omitempty"`
	DesktopBuildID    string                  `json:"desktop_build_id,omitempty"`
	DesktopPath       string                  `json:"desktop_path,omitempty"`
	InstallerBuildID  string                  `json:"installer_build_id,omitempty"`
	Installers        map[string]string       `json:"installers,omitempty"`
	PublishedVersions []PublishedVersion      `json:"published_versions,omitempty"`
	CloudReceipt      *CloudDeploymentReceipt `json:"cloud_receipt,omitempty"`
	Duration          string                  `json:"duration,omitempty"`
	NextSteps         []string                `json:"next_steps,omitempty"`
}

// OrchestrationStep represents a single step in the orchestration.
type OrchestrationStep struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // pending, running, success, failed, skipped, warning
	Duration string `json:"duration,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Orchestrator handles the full desktop deployment workflow.
type Orchestrator struct {
	buildPermission          func(context.Context) error
	websiteGate              WebsiteGate
	trialLedger              trialLedger
	profileRepo              profiles.Repository
	approvalsRepo            ApprovalsRepository
	publishedVersionsRepo    PublishedVersionsRepository
	releasesRepo             releases.Repository
	releaseIdentity          releases.IdentityRepository
	lpbsConfigRepo           profiles.LPBSReleaseConfigRepository
	publishPipelineRunner    publishPipelineRunner
	cloudClient              CloudHealthClient
	targetVerificationClient CloudTargetVerificationClient
	lpbsClient               LPBSReleaseClient
	commandRunner            commandRunner
	vrooli                   string
	log                      func(string, map[string]interface{})
}

// NewOrchestrator creates a new deployment orchestrator.
func NewOrchestrator(profileRepo profiles.Repository, log func(string, map[string]interface{})) *Orchestrator {
	return NewOrchestratorWithApprovals(profileRepo, nil, log)
}

// NewOrchestratorWithApprovals creates a new deployment orchestrator with approval gating.
func NewOrchestratorWithApprovals(profileRepo profiles.Repository, approvalsRepo ApprovalsRepository, log func(string, map[string]interface{})) *Orchestrator {
	return NewOrchestratorFull(profileRepo, approvalsRepo, nil, nil, nil, nil, nil, log)
}

// NewOrchestratorFull creates a new deployment orchestrator with all optional repositories.
func NewOrchestratorFull(
	profileRepo profiles.Repository,
	approvalsRepo ApprovalsRepository,
	publishedVersionsRepo PublishedVersionsRepository,
	releasesRepo releases.Repository,
	lpbsConfigRepo profiles.LPBSReleaseConfigRepository,
	cloudClient CloudHealthClient,
	lpbsClient LPBSReleaseClient,
	log func(string, map[string]interface{}),
) *Orchestrator {
	vrooli := resolveRepoRoot()
	return &Orchestrator{
		profileRepo:              profileRepo,
		approvalsRepo:            approvalsRepo,
		publishedVersionsRepo:    publishedVersionsRepo,
		releasesRepo:             releasesRepo,
		releaseIdentity:          identityRepository(releasesRepo),
		lpbsConfigRepo:           lpbsConfigRepo,
		cloudClient:              cloudClient,
		targetVerificationClient: NewTestGenieEvidenceClient(),
		lpbsClient:               lpbsClient,
		commandRunner:            processCommandRunner{},
		vrooli:                   vrooli,
		log:                      log,
	}
}

func identityRepository(repository releases.Repository) releases.IdentityRepository {
	identity, _ := repository.(releases.IdentityRepository)
	return identity
}

// deployState holds mutable state threaded through the deployment phases.
type deployState struct {
	cloudDispatchRefusal *releases.CloudDispatchRefusal
	req                  DeployDesktopRequest
	response             *DeployDesktopResponse
	profile              *profiles.Profile
	manifest             *bundles.Manifest
	ctx                  context.Context
	scenarioBaseDir      string
	outputDir            string
	deploymentMode       string
	buildPlatforms       []string
	installerTargets     []string
	effectiveTimeout     time.Duration
}

// WithBuildPermission applies the same operator policy as the shop pack operation.
func (o *Orchestrator) WithBuildPermission(check func(context.Context) error) {
	o.buildPermission = check
}

// DeployDesktop is the desktop preparation entry point for Connect clients.
func (o *Orchestrator) DeployDesktop(w http.ResponseWriter, r *http.Request) {
	if o.buildPermission != nil && o.buildPermission(r.Context()) != nil {
		http.Error(w, `{"error":"Ask the operator before preparing a build."}`, http.StatusForbidden)
		return
	}
	var req DeployDesktopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"invalid JSON: %v"}`, err), http.StatusBadRequest)
		return
	}

	if req.ProfileID == "" {
		http.Error(w, `{"error":"profile_id is required"}`, http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.GitCommitHash) == "" {
		http.Error(w, `{"error":"git_commit_hash is required","reason":"commit_identifier_required"}`, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Minute)
	defer cancel()

	start := time.Now()

	ds := &deployState{
		req: req,
		response: &DeployDesktopResponse{
			ProfileID: req.ProfileID,
			Steps:     make([]OrchestrationStep, 0),
		},
		ctx:             ctx,
		scenarioBaseDir: resolveTopLevelScenarioDir(o.vrooli),
	}

	ds.effectiveTimeout = time.Duration(req.TimeoutSeconds) * time.Second
	if ds.effectiveTimeout <= 0 {
		ds.effectiveTimeout = 10 * time.Minute
	}
	ds.deploymentMode = req.DeploymentMode
	if ds.deploymentMode == "" {
		ds.deploymentMode = "bundled"
	}
	ds.buildPlatforms = resolveBuildPlatforms(req.Platforms)
	ds.installerTargets = resolveInstallerTargets(req.Platforms)

	if code := o.deployLoadProfile(ds); code != 0 {
		o.writeJSON(w, code, ds.response)
		return
	}

	if code := o.deployValidateAndSign(ds); code != 0 {
		o.writeJSON(w, code, ds.response)
		return
	}

	if code := o.deployAssembleManifest(ds); code != 0 {
		o.writeJSON(w, code, ds.response)
		return
	}

	if code := o.deployBuildBinaries(ds); code != 0 {
		o.writeJSON(w, code, ds.response)
		return
	}

	if code := o.deployPackageAndInstall(ds); code != 0 {
		o.writeJSON(w, code, ds.response)
		return
	}

	o.deployFinalizeAndPublish(ds)

	ds.response.Duration = time.Since(start).String()
	o.writeJSON(w, deploymentResponseHTTPStatus(ds.response), ds.response)
}

func deploymentResponseHTTPStatus(response *DeployDesktopResponse) int {
	if response == nil {
		return http.StatusInternalServerError
	}
	switch response.Status {
	case "blocked":
		return http.StatusPreconditionFailed
	case "failed", "verify_failed":
		return http.StatusBadGateway
	case "ambiguous":
		return http.StatusConflict
	default:
		return http.StatusOK
	}
}

func resolveRepoRoot() string {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return ""
	}
	return root
}

func resolveTopLevelScenarioDir(repoRoot string) string {
	contract, err := repocontract.LoadDefault(repoRoot)
	if err != nil {
		return ""
	}
	resolved, err := contract.TopLevelDir(repoRoot, "scenarios")
	if err != nil {
		return ""
	}
	return resolved
}

func resolveScenarioDir(repoRoot, scenario string) string {
	resolved, err := repocontract.ResolveScenarioPath(repoRoot, strings.TrimSpace(scenario))
	if err != nil {
		return ""
	}
	return resolved
}

// blockingDependencies lists dependencies that require swaps for desktop deployment.
var blockingDependencies = map[string]string{
	"postgres":    "sqlite",
	"redis":       "in-process",
	"browserless": "playwright-driver",
	"n8n":         "embedded-workflows",
	"qdrant":      "faiss-local",
}

func (o *Orchestrator) validateProfile(ctx context.Context, profileID string) error {
	profile, err := o.profileRepo.Get(ctx, profileID)
	if err != nil {
		return fmt.Errorf("failed to load profile: %w", err)
	}
	if profile == nil {
		return fmt.Errorf("profile not found")
	}
	if profile.Scenario == "" {
		return fmt.Errorf("profile has no scenario configured")
	}

	deps, err := shared.GetScenarioDependencies(ctx, profile.Scenario)
	if err != nil {
		return fmt.Errorf("could not fetch scenario dependencies for blocker check: %w", err)
	}

	appliedSwaps, err := o.profileRepo.GetSwaps(ctx, profileID)
	if err != nil {
		return fmt.Errorf("failed to load profile swaps: %w", err)
	}
	swappedDeps := make(map[string]bool)
	for _, swap := range appliedSwaps {
		swappedDeps[swap.From] = true
	}

	var blockers []string
	for _, dep := range deps {
		if suggestedSwap, isBlocking := blockingDependencies[dep]; isBlocking {
			if !swappedDeps[dep] {
				blockers = append(blockers, fmt.Sprintf("%s (swap to %s)", dep, suggestedSwap))
			}
		}
	}

	if len(blockers) > 0 {
		return fmt.Errorf("unresolved blockers for desktop deployment: %s. Update the scenario dependencies or select a compatible build profile", strings.Join(blockers, ", "))
	}

	return nil
}

func (o *Orchestrator) startStep(name string) OrchestrationStep {
	return OrchestrationStep{
		Name:   name,
		Status: "running",
	}
}

func (o *Orchestrator) successStep(step *OrchestrationStep, message string) {
	step.Status = "success"
	step.Message = message
}

func (o *Orchestrator) failStep(step *OrchestrationStep, errMsg string) {
	step.Status = "failed"
	step.Error = errMsg
}

func (o *Orchestrator) writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
