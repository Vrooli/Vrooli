// Package sourcebuild owns the developer source-build path: inspect an exact
// Git source without executing it, require an explicit execution review, build
// an unsigned scenario package through the existing supported builder owner
// inside workspace-sandbox protected isolation, and validate it through the
// existing desktop-component rules. Sourcebuild never signs repository content
// and never treats a builder-controlled URL or metadata as publishing authority.
// A previously signed release can be imported/bound only after verification
// against the exact pinned artifact and the configured publisher anchor.
package sourcebuild

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Config binds the source-build owner to its storage, supported local
// locations, managed isolation, existing builder owner, publisher anchor for
// signed-release import and work authorization. Every dependency is injected so
// callers and tests never rely on ambient host state.
type Config struct {
	StateDir            string
	LocalRoots          []string
	Isolation           Isolation
	Builder             StageBuilder
	PublisherAnchorPath string
	Authorize           func(context.Context, Request) error
	TempRoot            string
	ResolveTimeout      time.Duration
	BuildTimeout        time.Duration
	Now                 func() time.Time
}

type Service struct {
	stateDir            string
	localRoots          []string
	isolation           Isolation
	builder             StageBuilder
	publisherAnchorPath string
	authorize           func(context.Context, Request) error
	tempRoot            string
	resolveTimeout      time.Duration
	buildTimeout        time.Duration
	now                 func() time.Time

	// afterResolve is an internal test seam that simulates a reference moving
	// between resolution and acquisition.
	afterResolve func()
}

func NewService(cfg Config) *Service {
	resolveTimeout := cfg.ResolveTimeout
	if resolveTimeout <= 0 {
		resolveTimeout = 5 * time.Minute
	}
	buildTimeout := cfg.BuildTimeout
	if buildTimeout <= 0 {
		buildTimeout = 10 * time.Minute
	}
	builder := cfg.Builder
	if builder == nil && cfg.Isolation != nil {
		builder = ProtectedStageBuilder{Isolation: cfg.Isolation}
	}
	return &Service{
		stateDir:            strings.TrimSpace(cfg.StateDir),
		localRoots:          canonicalRoots(cfg.LocalRoots),
		isolation:           cfg.Isolation,
		builder:             builder,
		publisherAnchorPath: strings.TrimSpace(cfg.PublisherAnchorPath),
		authorize:           cfg.Authorize,
		tempRoot:            strings.TrimSpace(cfg.TempRoot),
		resolveTimeout:      resolveTimeout,
		buildTimeout:        buildTimeout,
		now:                 cfg.Now,
	}
}

// LocalRootsFromEnv reads the explicit allowlist of local source roots.
func LocalRootsFromEnv() []string {
	raw := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_SOURCE_LOCAL_ROOTS"))
	if raw == "" {
		return nil
	}
	return filepath.SplitList(raw)
}

// PublisherAnchorFromEnv reads the explicit publisher public-key path used only
// to verify already-signed releases during Bind.
func PublisherAnchorFromEnv() string {
	if raw := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_SOURCE_PUBLISHER_ANCHOR")); raw != "" {
		return raw
	}
	if raw := strings.TrimSpace(os.Getenv("DEPLOYMENT_MANAGER_SOURCE_TRUST_ANCHOR")); raw != "" {
		return raw
	}
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Join(root, "install", "vrooli-release.pub")
	}
	return ""
}

// Inspect pins and inspects a sanitized source tree without running any build
// command. Its result is the explicit execution review digest that Build needs.
func (s *Service) Inspect(ctx context.Context, req Request) (Inspection, error) {
	if s == nil || s.authorize == nil {
		return Inspection{}, newError(CodeUnauthorized, "source build work authorization is not configured", nil)
	}
	if err := s.authorize(ctx, req); err != nil {
		return Inspection{}, &Error{Code: CodeUnauthorized, Message: "source build requires work authorization", Err: err}
	}
	req.ExecutionReviewSHA256 = ""
	req, location, err := validateRequest(req, s.localRoots)
	if err != nil {
		return Inspection{}, err
	}
	pin, repoReceipt, sourceReceipt, err := s.pin(ctx, req, location, s.inspectTempBase())
	if err != nil {
		return Inspection{}, err
	}
	defer pin.cleanup()
	req.Version = sourceReceipt.ScenarioVersion
	plan := buildPlan(req)
	requirements, _, _ := s.requirementsState(ctx, plan)
	inspection := Inspection{
		SchemaVersion:   SchemaVersion,
		Status:          StatusInspected,
		Request:         normalizedReviewRequest(req),
		Repository:      repoReceipt,
		Source:          sourceReceipt,
		Plan:            plan,
		Requirements:    requirements,
		ExecutionReview: false,
	}
	digest, err := reviewDigest(inspection.Request, location, repoReceipt, sourceReceipt, plan, requirements)
	if err != nil {
		return Inspection{}, newError(CodeInvalidRequest, "compute source build execution review digest failed", err)
	}
	inspection.ReviewSHA256 = digest
	return inspection, nil
}

// Build produces an unsigned scenario stage exclusively through the existing
// builder owner inside protected isolation. It never signs and never accepts a
// builder-controlled signature or URL as authority.
func (s *Service) Build(ctx context.Context, req Request) (Receipt, error) {
	if s == nil || s.authorize == nil {
		return Receipt{}, newError(CodeUnauthorized, "source build work authorization is not configured", nil)
	}
	if err := s.authorize(ctx, req); err != nil {
		return Receipt{}, &Error{Code: CodeUnauthorized, Message: "source build requires work authorization", Err: err}
	}
	req, location, err := validateRequest(req, s.localRoots)
	if err != nil {
		return Receipt{}, err
	}
	if req.ExecutionReviewSHA256 == "" {
		return Receipt{}, newError(CodeExecutionReviewRequired, "explicit execution review is required: inspect the source and pass execution_review_sha256", nil)
	}
	if s.stateDir == "" {
		return Receipt{}, newPrerequisite("deployment-manager source-build state storage is unavailable")
	}
	if err := os.MkdirAll(s.stateDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("deployment-manager source-build state storage is not writable: " + err.Error())
	}
	if s.builder == nil {
		return Receipt{}, newPrerequisite("workspace-sandbox managed isolation and the scenario package builder are not configured")
	}
	plan := buildPlan(req)
	requirements, expectedBuilderIdentity, prerequisite := s.requirementsState(ctx, plan)
	if prerequisite != "" {
		return Receipt{}, newPrerequisite(prerequisite)
	}
	tempBase := s.tempRoot
	if tempBase == "" {
		tempBase = filepath.Join(s.stateDir, "tmp")
	}
	if err := os.MkdirAll(tempBase, 0700); err != nil {
		return Receipt{}, newPrerequisite("source-build temporary workspace is unavailable: " + err.Error())
	}

	pin, repoReceipt, sourceReceipt, err := s.pin(ctx, req, location, tempBase)
	if err != nil {
		return Receipt{}, err
	}
	defer pin.cleanup()
	req.Version = sourceReceipt.ScenarioVersion
	expectedReview, err := reviewDigest(normalizedReviewRequest(req), location, repoReceipt, sourceReceipt, plan, requirements)
	if err != nil {
		return Receipt{}, newError(CodeInvalidRequest, "compute source build execution review digest failed", err)
	}
	if req.ExecutionReviewSHA256 != expectedReview {
		return Receipt{}, newError(CodeExecutionReviewMismatch, "source build execution review does not match the current pinned source and plan; inspect again", nil)
	}

	stageDir := filepath.Join(pin.workDir, "stage")
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("source-build stage workspace is unavailable: " + err.Error())
	}
	buildCtx, cancel := context.WithTimeout(ctx, s.buildTimeout)
	outcome, err := s.builder.Build(buildCtx, BuilderRun{
		Request:                 normalizedReviewRequest(req),
		Plan:                    plan,
		SourceDir:               pin.repoDir,
		OutputDir:               stageDir,
		Timeout:                 s.buildTimeout,
		ExpectedBuilderIdentity: expectedBuilderIdentity,
	})
	cancel()
	if err != nil {
		if typed, ok := err.(*Error); ok {
			return Receipt{}, typed
		}
		return Receipt{}, newError(CodeBuildFailed, "protected scenario package build failed", err)
	}
	if err := requireBuilderIsolation(outcome.Isolation); err != nil {
		return Receipt{}, err
	}
	postTree, err := inspectTree(pin.repoDir, req.Scenario, req.Version)
	if err != nil || postTree.ContentManifestSHA256 != sourceReceipt.ContentManifestSHA256 ||
		postTree.ScenarioTreeSHA256 != sourceReceipt.ScenarioTreeSHA256 || postTree.FileCount != sourceReceipt.FileCount {
		return Receipt{}, newError(CodeExecutionReviewMismatch, "pinned source changed during the protected build; refusing the artifact and requiring a fresh inspection", err)
	}
	stage, err := validateStage(ctx, stageDir, req, plan)
	if err != nil {
		return Receipt{}, err
	}

	outstanding := []string{OutstandingReleaseSigning}
	status := StatusStagedNeedsReleaseSigning
	if req.Target == TargetDesktop {
		status = StatusCandidateValidated
		outstanding = []string{}
		if !stage.startupProof {
			outstanding = append(outstanding, OutstandingNativeStartupProof)
		}
		outstanding = append(outstanding, OutstandingReleaseSigning)
	}
	files := []string{EntryFileName, PackageFileName}
	if stage.startupFile {
		files = append(files, StartCheckFileName)
	}
	if err := s.storeStage(ctx, stageDir, stage.archiveDigest, files); err != nil {
		return Receipt{}, err
	}
	binding := buildBinding{
		ExecutionReviewSHA256: expectedReview,
		Scenario:              req.Scenario,
		Version:               req.Version,
		Target:                req.Target,
		Platform:              req.Platform,
		Commit:                repoReceipt.Commit,
		ContentManifestSHA256: sourceReceipt.ContentManifestSHA256,
		ScenarioTreeSHA256:    sourceReceipt.ScenarioTreeSHA256,
		ArchiveSHA256:         stage.archiveDigest,
		ArchiveSize:           stage.archiveSize,
		TreeSHA256:            stage.expected.TreeSHA256,
		EntrySHA256:           stage.unsignedDigest,
		StartupProof:          stage.startupProof,
	}
	if err := s.saveBinding(ctx, binding); err != nil {
		return Receipt{}, err
	}

	receipt := Receipt{
		SchemaVersion:         SchemaVersion,
		Status:                status,
		ExecutionReviewSHA256: expectedReview,
		Scenario:              req.Scenario,
		Version:               req.Version,
		Target:                req.Target,
		Platform:              req.Platform,
		Repository:            repoReceipt,
		Source:                sourceReceipt,
		Artifact: ArtifactReceipt{
			Kind:        "unsigned-app-package",
			Name:        PackageFileName,
			SHA256:      stage.archiveDigest,
			SizeBytes:   stage.archiveSize,
			EntryName:   EntryFileName,
			EntrySHA256: stage.unsignedDigest,
			Signed:      false,
			App: ArtifactEntry{
				ID:           stage.expected.ID,
				Version:      stage.expected.Version,
				OS:           stage.expected.OS,
				Arch:         stage.expected.Arch,
				SHA256:       stage.expected.SHA256,
				TreeSHA256:   stage.expected.TreeSHA256,
				SizeBytes:    stage.expected.Size,
				Signed:       false,
				StartupProof: stage.startupProof,
			},
		},
		Isolation: IsolationReceipt{
			Kind:         "workspace-sandbox",
			SandboxID:    outcome.Isolation.SandboxID,
			Backend:      outcome.Isolation.Backend,
			Level:        outcome.Isolation.Level,
			Enforcements: append([]string(nil), outcome.Isolation.Enforcements...),
		},
		Outstanding: append([]string(nil), outstanding...),
	}
	if req.Target == TargetDesktop {
		receipt.Candidate = &CandidateSource{
			Contract:              CandidateDesktopContract,
			Status:                CandidateStatusValidated,
			Scenario:              req.Scenario,
			Version:               req.Version,
			Platform:              req.Platform,
			SourceSnapshot:        SourceSnapshotPinned,
			SourceCommit:          repoReceipt.Commit,
			ContentManifestSHA256: sourceReceipt.ContentManifestSHA256,
			ScenarioTreeSHA256:    sourceReceipt.ScenarioTreeSHA256,
			EntryName:             EntryFileName,
			EntrySHA256:           stage.unsignedDigest,
			PackageSHA256:         stage.archiveDigest,
			PackageBytes:          stage.archiveSize,
			Signed:                false,
			SignedVerified:        false,
			StartupProof:          stage.startupProof,
			Outstanding:           append([]string(nil), outstanding...),
		}
	}
	return receipt, nil
}

type pinnedSource struct {
	workDir string
	repoDir string
	home    string
	cleanup func()
}

func (s *Service) pin(ctx context.Context, req Request, location Location, tempBase string) (*pinnedSource, RepositoryReceipt, SourceReceipt, error) {
	if tempBase != "" {
		if err := os.MkdirAll(tempBase, 0700); err != nil {
			return nil, RepositoryReceipt{}, SourceReceipt{}, newPrerequisite("source-build temporary workspace is unavailable: " + err.Error())
		}
	}
	workDir, err := os.MkdirTemp(tempBase, "source-build-")
	if err != nil {
		return nil, RepositoryReceipt{}, SourceReceipt{}, newPrerequisite("source-build temporary workspace cannot be created: " + err.Error())
	}
	if err := os.Chmod(workDir, 0700); err != nil {
		_ = os.RemoveAll(workDir)
		return nil, RepositoryReceipt{}, SourceReceipt{}, newPrerequisite("source-build temporary workspace cannot be secured: " + err.Error())
	}
	pin := &pinnedSource{workDir: workDir, repoDir: filepath.Join(workDir, "repo"), home: filepath.Join(workDir, "home"), cleanup: func() { _ = os.RemoveAll(workDir) }}
	git, err := newGitTool(pin.home)
	if err != nil {
		pin.cleanup()
		return nil, RepositoryReceipt{}, SourceReceipt{}, err
	}
	resolveCtx, cancel := context.WithTimeout(ctx, s.resolveTimeout)
	resolved, err := git.resolve(resolveCtx, location, req.Branch, req.Tag, req.Commit)
	cancel()
	if err != nil {
		pin.cleanup()
		return nil, RepositoryReceipt{}, SourceReceipt{}, err
	}
	if s.afterResolve != nil {
		s.afterResolve()
	}
	acquireCtx, cancel := context.WithTimeout(ctx, s.resolveTimeout)
	err = git.acquire(acquireCtx, location, resolved, pin.repoDir)
	cancel()
	if err != nil {
		pin.cleanup()
		return nil, RepositoryReceipt{}, SourceReceipt{}, err
	}
	tree, err := inspectTree(pin.repoDir, req.Scenario, req.Version)
	if err != nil {
		pin.cleanup()
		return nil, RepositoryReceipt{}, SourceReceipt{}, err
	}
	// Local source locations are server-local paths; expose only the kind,
	// never the resolved path, over the API/CLI boundary.
	locationValue := ""
	if location.Kind == "https" {
		locationValue = location.Value
	}
	repoReceipt := RepositoryReceipt{
		Location:  LocationReceipt{Kind: location.Kind, Value: locationValue},
		Reference: resolved.Reference,
		Commit:    resolved.Commit,
	}
	sourceReceipt := SourceReceipt{
		Snapshot:              SourceSnapshotPinned,
		ContentManifestSHA256: tree.ContentManifestSHA256,
		ScenarioTreeSHA256:    tree.ScenarioTreeSHA256,
		ScenarioRoot:          tree.ScenarioRoot,
		FileCount:             tree.FileCount,
		ScenarioVersion:       tree.ScenarioVersion,
	}
	return pin, repoReceipt, sourceReceipt, nil
}

func (s *Service) inspectTempBase() string {
	if s.tempRoot != "" {
		return s.tempRoot
	}
	return ""
}

func normalizedReviewRequest(req Request) Request {
	req.ExecutionReviewSHA256 = ""
	return req
}

type reviewPayload struct {
	SchemaVersion string
	Request       Request
	Location      LocationReceipt
	Repository    RepositoryReceipt
	Source        SourceReceipt
	Plan          BuildPlan
	Requirements  []Requirement
}

func reviewDigest(req Request, location Location, repo RepositoryReceipt, source SourceReceipt, plan BuildPlan, requirements []Requirement) (string, error) {
	raw, err := json.Marshal(reviewPayload{
		SchemaVersion: SchemaVersion,
		Request:       req,
		Location:      LocationReceipt{Kind: location.Kind, Value: location.Value},
		Repository:    repo,
		Source:        source,
		Plan:          plan,
		Requirements:  requirements,
	})
	if err != nil {
		return "", err
	}
	return sha256Hex(raw), nil
}

func (s *Service) requirements(ctx context.Context, plan BuildPlan) []Requirement {
	reqs, _, _ := s.requirementsState(ctx, plan)
	return reqs
}

// requirementsState evaluates prerequisite availability and returns the exact
// trusted builder identity bound into the execution review. A non-empty
// prerequisite means a configured production owner explicitly reported an
// unusable/incompatible dependency; Build refuses up front with that detail.
func (s *Service) requirementsState(ctx context.Context, plan BuildPlan) ([]Requirement, string, string) {
	_, gitErr := exec.LookPath("git")
	_, anchorErr := readPublisherAnchor(s.publisherAnchorPath)
	anchorReady := anchorErr == nil
	workspaceReady := s.isolation != nil
	workspaceDetail := availabilityDetail(workspaceReady, "workspace-sandbox protected isolation is configured", "workspace-sandbox protected isolation is required for source builds")
	var prerequisites []string
	if checker, ok := s.isolation.(interface{ CheckWorkspaceSandbox(context.Context) error }); ok {
		if err := checker.CheckWorkspaceSandbox(ctx); err != nil {
			workspaceReady = false
			workspaceDetail = "workspace-sandbox protected isolation is unavailable or incompatible: " + err.Error()
			prerequisites = append(prerequisites, workspaceDetail)
		} else if workspaceReady {
			workspaceDetail = "workspace-sandbox protected isolation with trusted builder support is available"
		}
	}
	builderReady := s.builder != nil
	builderDetail := availabilityDetail(builderReady, "existing scenario package builder is configured for protected execution", "scenario package builder is not configured")
	builderIdentity := ""
	if checker, ok := s.isolation.(interface {
		BuilderToolchainIdentity(context.Context) (string, error)
	}); ok {
		identity, err := checker.BuilderToolchainIdentity(ctx)
		if err != nil {
			builderReady = false
			builderDetail = "trusted scenario package builder toolchain is not provisioned: " + err.Error()
			prerequisites = append(prerequisites, builderDetail)
		} else if s.builder != nil {
			builderIdentity = identity
			builderDetail = "provisioned trusted scenario package builder toolchain is available for protected execution (identity_sha256=" + identity + ")"
		}
	} else if builderReady {
		builderDetail = "existing scenario package builder is configured for protected execution; toolchain presence is checked at execution"
	}
	reqs := []Requirement{
		{ID: RequirementGit, Satisfied: gitErr == nil, Detail: availabilityDetail(gitErr == nil, "git is available for pinned acquisition", "git is required for source acquisition")},
		{ID: RequirementWorkspaceSandbox, Satisfied: workspaceReady, Detail: workspaceDetail},
		{ID: RequirementBuilderToolchain, Satisfied: builderReady, Detail: builderDetail},
		{ID: RequirementReleaseSigning, Satisfied: false, Detail: "sourcebuild never signs repository content; separate release-owner approval or signed-release import/bind to the exact pinned artifact is required"},
		{ID: RequirementTrustAnchor, Satisfied: anchorReady, Detail: availabilityDetail(anchorReady, "publisher anchor is configured for already-signed release import/bind", "no publisher anchor is configured; signed-release import/bind is unavailable")},
	}
	if plan.RequiresStartupProof {
		reqs = append(reqs, Requirement{ID: RequirementNativeStartupProof, Satisfied: false, Detail: "an isolated native target startup check must supply started.json for the exact package; the desktop candidate remains validated until then"})
	}
	return reqs, builderIdentity, strings.Join(prerequisites, "; ")
}

func availabilityDetail(ok bool, good, bad string) string {
	if ok {
		return good
	}
	return bad
}

func (s *Service) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

// OpenArtifact resolves the stored package archive path for one digest.
func (s *Service) OpenArtifact(digest string) (string, error) {
	stage, err := s.OpenStage(digest)
	if err != nil {
		return "", err
	}
	return stage.ArchivePath, nil
}
