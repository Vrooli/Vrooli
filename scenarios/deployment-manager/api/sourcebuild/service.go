package sourcebuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Config binds the source-build owner to its storage, supported local
// locations, managed isolation and work authorization. Every dependency is
// injected so callers and tests never rely on ambient host state.
type Config struct {
	StateDir       string
	LocalRoots     []string
	Isolation      Isolation
	Authorize      func(context.Context, Request) error
	TempRoot       string
	ResolveTimeout time.Duration
	BuildTimeout   time.Duration
}

type Service struct {
	stateDir       string
	localRoots     []string
	isolation      Isolation
	authorize      func(context.Context, Request) error
	tempRoot       string
	resolveTimeout time.Duration
	buildTimeout   time.Duration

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
	return &Service{
		stateDir:       strings.TrimSpace(cfg.StateDir),
		localRoots:     canonicalRoots(cfg.LocalRoots),
		isolation:      cfg.Isolation,
		authorize:      cfg.Authorize,
		tempRoot:       strings.TrimSpace(cfg.TempRoot),
		resolveTimeout: resolveTimeout,
		buildTimeout:   buildTimeout,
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

// Build is the callable owner entry point. It validates work authorization and
// the exact request, acquires the pinned commit, inspects the pinned tree and
// runs the fixed packaging command in managed isolation.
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
	if s.stateDir == "" {
		return Receipt{}, newPrerequisite("deployment-manager source-build state storage is unavailable")
	}
	if err := os.MkdirAll(s.stateDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("deployment-manager source-build state storage is not writable: " + err.Error())
	}
	if s.isolation == nil {
		return Receipt{}, newPrerequisite("workspace-sandbox managed isolation is not configured")
	}

	tempBase := s.tempRoot
	if tempBase == "" {
		tempBase = filepath.Join(s.stateDir, "tmp")
	}
	if err := os.MkdirAll(tempBase, 0700); err != nil {
		return Receipt{}, newPrerequisite("source-build temporary workspace is unavailable: " + err.Error())
	}
	workDir, err := os.MkdirTemp(tempBase, "source-build-")
	if err != nil {
		return Receipt{}, newPrerequisite("source-build temporary workspace cannot be created: " + err.Error())
	}
	if err := os.Chmod(workDir, 0700); err != nil {
		_ = os.RemoveAll(workDir)
		return Receipt{}, newPrerequisite("source-build temporary workspace cannot be secured: " + err.Error())
	}
	defer os.RemoveAll(workDir)

	home := filepath.Join(workDir, "home")
	repoDir := filepath.Join(workDir, "repo")
	outputDir := filepath.Join(workDir, "out")
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		return Receipt{}, newPrerequisite("source-build output workspace is unavailable: " + err.Error())
	}
	outputPath := filepath.Join(outputDir, PackageFileName)

	git, err := newGitTool(home)
	if err != nil {
		return Receipt{}, err
	}
	resolveCtx, cancel := context.WithTimeout(ctx, s.resolveTimeout)
	resolved, err := git.resolve(resolveCtx, location, req.Branch, req.Tag)
	cancel()
	if err != nil {
		return Receipt{}, err
	}
	if s.afterResolve != nil {
		s.afterResolve()
	}
	acquireCtx, cancel := context.WithTimeout(ctx, s.resolveTimeout)
	err = git.acquire(acquireCtx, location, resolved, repoDir)
	cancel()
	if err != nil {
		return Receipt{}, err
	}
	tree, err := inspectTree(repoDir, req.Scenario, req.Version)
	if err != nil {
		return Receipt{}, err
	}

	buildCtx, cancel := context.WithTimeout(ctx, s.buildTimeout)
	outcome, err := s.isolation.Run(buildCtx, IsolationRun{
		SourceDir:  repoDir,
		OutputPath: outputPath,
		Timeout:    s.buildTimeout,
	})
	cancel()
	if err != nil {
		var typed *Error
		if asError(err, &typed) {
			return Receipt{}, typed
		}
		return Receipt{}, newError(CodeBuildFailed, "isolated source package build failed", err)
	}
	if outcome.Backend == "" || outcome.Backend == "none" || len(outcome.Enforcements) == 0 {
		return Receipt{}, newPrerequisite("managed execution did not report protected isolation provenance")
	}

	info, err := os.Lstat(outcome.ArtifactPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxPackageBytes {
		return Receipt{}, newError(CodeBuildFailed, "isolated build did not produce a bounded regular source package", err)
	}
	digest, err := hashRegularFile(outcome.ArtifactPath)
	if err != nil {
		return Receipt{}, newError(CodeBuildFailed, "hash source package failed", err)
	}
	storedPath, err := s.storeArtifact(ctx, outcome.ArtifactPath, digest)
	if err != nil {
		return Receipt{}, err
	}

	receipt := Receipt{
		SchemaVersion: SchemaVersion,
		Status:        StatusSourceBuilt,
		Scenario:      req.Scenario,
		Version:       req.Version,
		Target:        req.Target,
		Repository: RepositoryReceipt{
			Location:  LocationReceipt{Kind: location.Kind, Value: location.Value},
			Reference: resolved.Reference,
			Commit:    resolved.Commit,
		},
		Source: SourceReceipt{
			Snapshot:              SourceSnapshotPinned,
			ContentManifestSHA256: tree.ContentManifestSHA256,
			ScenarioTreeSHA256:    tree.ScenarioTreeSHA256,
			ScenarioRoot:          tree.ScenarioRoot,
			FileCount:             tree.FileCount,
			ScenarioVersion:       tree.ScenarioVersion,
		},
		Artifact: ArtifactReceipt{
			Kind:      "scenario-source-package",
			Name:      PackageFileName,
			SHA256:    digest,
			SizeBytes: info.Size(),
		},
		Isolation: IsolationReceipt{
			Kind:         "workspace-sandbox",
			SandboxID:    outcome.SandboxID,
			Backend:      outcome.Backend,
			Level:        outcome.Level,
			Enforcements: append([]string(nil), outcome.Enforcements...),
		},
		ArtifactPath: storedPath,
	}
	if req.Target == TargetDesktop {
		receipt.Candidate = &CandidateSource{
			Contract:              CandidateSourceContract,
			Status:                CandidatePreparedIntake,
			Scenario:              req.Scenario,
			Version:               req.Version,
			SourceSnapshot:        SourceSnapshotPinned,
			SourceCommit:          resolved.Commit,
			ContentManifestSHA256: tree.ContentManifestSHA256,
			ScenarioTreeSHA256:    tree.ScenarioTreeSHA256,
			SourcePackageSHA256:   digest,
			SourcePackageBytes:    info.Size(),
			Platform:              req.Platform,
		}
	}
	return receipt, nil
}

func asError(err error, target **Error) bool {
	for err != nil {
		if typed, ok := err.(*Error); ok {
			*target = typed
			return true
		}
		type unwrapper interface{ Unwrap() error }
		next, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = next.Unwrap()
	}
	return false
}

func (s *Service) storeArtifact(ctx context.Context, sourcePath, digest string) (string, error) {
	dir := filepath.Join(s.stateDir, "artifacts", digest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", newError(CodeBuildFailed, "create source package store failed", err)
	}
	finalPath := filepath.Join(dir, PackageFileName)
	temp, err := os.CreateTemp(dir, ".source-package-*")
	if err != nil {
		return "", newError(CodeBuildFailed, "create source package store entry failed", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return "", newError(CodeBuildFailed, "secure source package store entry failed", err)
	}
	in, err := os.Open(sourcePath)
	if err != nil {
		temp.Close()
		return "", newError(CodeBuildFailed, "open source package for storage failed", err)
	}
	defer in.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(temp, h), io.LimitReader(in, maxPackageBytes+1)); err != nil {
		temp.Close()
		return "", newError(CodeBuildFailed, "store source package failed", err)
	}
	if err := temp.Close(); err != nil {
		return "", newError(CodeBuildFailed, "close source package store entry failed", err)
	}
	if ctx.Err() != nil {
		return "", newError(CodeBuildFailed, "source build was cancelled while storing the artifact", ctx.Err())
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return "", newError(CodeBuildFailed, "stored source package digest does not match the isolated build output", nil)
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		return "", newError(CodeBuildFailed, "publish source package store entry failed", err)
	}
	return finalPath, nil
}

// OpenArtifact resolves one stored source package for the packaging candidate
// intake owner. The digest must be a bare lowercase SHA256 of a package the
// source-build owner stored.
func (s *Service) OpenArtifact(digest string) (string, error) {
	digest = strings.TrimSpace(digest)
	if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
		return "", newError(CodeInvalidRequest, "artifact digest must be a bare lowercase SHA256", nil)
	}
	if s == nil || s.stateDir == "" {
		return "", newPrerequisite("deployment-manager source-build state storage is unavailable")
	}
	path := filepath.Join(s.stateDir, "artifacts", digest, PackageFileName)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", newError(CodeInvalidRequest, fmt.Sprintf("source package %s is not stored", digest), err)
	}
	return path, nil
}
