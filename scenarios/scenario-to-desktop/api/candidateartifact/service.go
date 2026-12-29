package candidateartifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"scenario-to-desktop-api/artifactcustody"
)

const (
	LPBSScenario         = "landing-page-business-suite"
	TargetLinuxX64       = "linux-x64"
	maxBundleBytes int64 = 8 << 30
)

type Service struct {
	project  BundledProject
	source   SourceProvider
	ui       UIBuilder
	builder  Builder
	custody  Custody
	tempRoot string
	mu       sync.Mutex
	locks    map[string]chan struct{}
}

func New(source SourceProvider, ui UIBuilder, builder Builder, custody Custody, tempRoot string) (*Service, error) {
	if source == nil || ui == nil || builder == nil || custody == nil || strings.TrimSpace(tempRoot) == "" {
		return nil, errors.New("candidate artifact materializer dependencies and temp root are required")
	}
	if err := os.MkdirAll(tempRoot, 0700); err != nil {
		return nil, fmt.Errorf("create candidate workspace root: %w", err)
	}
	return &Service{source: source, ui: ui, builder: builder, custody: custody, tempRoot: tempRoot, locks: map[string]chan struct{}{}}, nil
}

// Serialize one signing job per intent. A duplicate RPC may time out while
// the original build is running. A canceled waiter must never start work.
func (s *Service) intentLock(ctx context.Context, key string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		done := s.locks[key]
		if done == nil {
			done = make(chan struct{})
			s.locks[key] = done
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				delete(s.locks, key)
				close(done)
				s.mu.Unlock()
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
}

func (s *Service) Materialize(ctx context.Context, intent CandidateIntent) (Result, error) {
	intent = canonicalIntent(intent)
	if err := validateIntent(intent); err != nil {
		return Result{}, err
	}
	unlock, err := s.intentLock(ctx, intent.CandidateIntentID)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	prebuild := toPrebuildIdentity(intent, artifactcustody.BuildIdentity{})
	targetID := intent.Targets[0].ID
	if ref, err := s.custody.LookupIntent(intent.CandidateIntentID, targetID); err == nil {
		if !refMatchesIntent(ref, prebuild) || !s.retainedBytesMatch(ref) {
			return Result{}, errors.New("existing custody reference conflicts with the DM candidate intent")
		}
		return Result{Intent: intent, Source: sourceFromRef(ref), SourceBuildIdentity: ref.Prebuild.SourceBuildIdentity, Artifacts: []Artifact{artifactFromRef(ref)}}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("look up candidate intent artifact: %w", err)
	}
	if err := s.builder.CheckSigner(ctx, intent.Scenario, intent.SignerRef()); err != nil {
		return Result{}, err
	}
	metadata, err := s.source.GetRelease(ctx, intent.SourceReleaseDigest)
	if err != nil {
		return Result{}, fmt.Errorf("load immutable S2C source release: %w", err)
	}
	if err := validateRelease(intent, metadata); err != nil {
		return Result{}, err
	}
	work, err := os.MkdirTemp(s.tempRoot, "candidate-"+safeName(intent.CandidateIntentID)+"-")
	if err != nil {
		return Result{}, fmt.Errorf("create isolated candidate workspace: %w", err)
	}
	defer os.RemoveAll(work)
	archivePath := filepath.Join(work, "source.tar.gz")
	if err := s.source.DownloadBundle(ctx, intent.SourceReleaseDigest, metadata, archivePath); err != nil {
		return Result{}, fmt.Errorf("download verified S2C source bundle: %w", err)
	}
	gotSHA, gotSize, err := digestFile(archivePath)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimPrefix(gotSHA, "sha256:") != metadata.BundleSHA256 || gotSize != metadata.BundleSize {
		return Result{}, errors.New("S2C source bundle bytes do not match immutable release metadata")
	}
	artifactPath, artifactDigest := archivePath, gotSHA
	var buildIdentity artifactcustody.BuildIdentity
	if intent.Targets[0].Format == "tar.gz" {
		buildIdentity, err = stagingBuildIdentity(ctx, archivePath, metadata)
	} else {
		artifactPath, buildIdentity, err = s.buildInstaller(ctx, filepath.Join(work, "source"), archivePath, intent, metadata)
		if err == nil {
			artifactDigest, _, err = digestFile(artifactPath)
		}
	}
	if err != nil {
		return Result{}, err
	}
	buildIdentity.BuildInputs["source.scenario"] = intent.Scenario
	if intent.ExpectedSignerRef != "" {
		delete(buildIdentity.BuildInputs, "linux_signer_ref")
		maps.Copy(buildIdentity.BuildInputs, deliveryramp.DesktopReleaseTarget(intent.Targets[0]).BuildInputs(intent.SignerRef(), intent.InstallationScopes))
	} else {
		buildIdentity.BuildInputs["linux_signer_ref"] = intent.ExpectedLinuxSignerRef
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	prebuild = toPrebuildIdentity(intent, buildIdentity)
	var detached []byte
	if intent.Targets[0].OS == "windows" {
		owner, ok := s.builder.(WindowsInstallerBuilder)
		if !ok {
			return Result{}, errors.New("a Windows installer verifier is required")
		}
		inventory, err := owner.VerifyWindows(ctx, intent.Scenario, intent.SignerRef(), artifactPath)
		if err != nil {
			return Result{}, fmt.Errorf("verify signed installer: %w", err)
		}
		observed, err := inventory.BuildInputs(artifactDigest, intent.SignerRef())
		if err != nil {
			return Result{}, err
		}
		maps.Copy(prebuild.SourceBuildIdentity.BuildInputs, observed)
		prebuild.Windows = inventory
	} else {
		detached, err = s.builder.Sign(ctx, intent.Scenario, intent.SignerRef(), artifactPath)
		if err != nil {
			return Result{}, fmt.Errorf("sign %s candidate: %w", intent.Scenario, err)
		}
		if len(detached) == 0 {
			return Result{}, errors.New("the managed signer did not return a detached signature")
		}
	}
	// Reopen by name after signing. Replacing the file during verification
	// cannot cause a stale descriptor to enter custody under a new signature.
	artifactFile, err := openRegularFile(artifactPath)
	if err != nil {
		return Result{}, fmt.Errorf("open candidate artifact: %w", err)
	}
	defer artifactFile.Close()
	provenance := artifactcustody.SourceProvenance{ReleaseDigest: metadata.ReleaseDigest, SourceCommit: metadata.SourceCommit, SourceSnapshot: metadata.SourceSnapshot, SourceContentManifestSHA256: metadata.SourceContentManifestSHA, BundleSHA256: metadata.BundleSHA256}
	ref, err := s.custody.ImportPrebuild(ctx, prebuild, provenance, targetID, artifactFile, artifactDigest, string(detached), intent.SignerRef())
	if err != nil {
		return Result{}, fmt.Errorf("retain signed candidate in artifact custody: %w", err)
	}
	if !refMatchesIntent(ref, prebuild) || ref.SourceReleaseDigest != intent.SourceReleaseDigest {
		return Result{}, errors.New("artifact custody returned a reference bound to a different candidate intent")
	}
	return Result{Intent: intent, Source: provenance, SourceBuildIdentity: ref.Prebuild.SourceBuildIdentity, Artifacts: []Artifact{artifactFromRef(ref)}}, nil
}

func canonicalIntent(intent CandidateIntent) CandidateIntent {
	intent.CandidateIntentID = strings.TrimSpace(intent.CandidateIntentID)
	intent.Scenario = strings.TrimSpace(intent.Scenario)
	intent.ProfileID = strings.TrimSpace(intent.ProfileID)
	intent.CandidateCommit = strings.TrimSpace(intent.CandidateCommit)
	intent.Channel = strings.TrimSpace(intent.Channel)
	intent.DestinationRevisionID = strings.TrimSpace(intent.DestinationRevisionID)
	intent.SourceReleaseDigest = strings.TrimSpace(intent.SourceReleaseDigest)
	intent.ProfileRevision = strings.TrimSpace(intent.ProfileRevision)
	intent.ExpectedLinuxSignerRef = strings.TrimSpace(intent.ExpectedLinuxSignerRef)
	intent.ExpectedSignerRef = strings.TrimSpace(intent.ExpectedSignerRef)
	intent.InstallationScopes = slices.Clone(intent.InstallationScopes)
	intent.PolicyDigest = strings.TrimSpace(intent.PolicyDigest)
	if intent.CapabilityDeclaration != nil {
		clone := *intent.CapabilityDeclaration
		intent.CapabilityDeclaration = &clone
	}
	intent.Targets = append([]TargetIdentity(nil), intent.Targets...)
	for i := range intent.Targets {
		intent.Targets[i].ID = strings.TrimSpace(intent.Targets[i].ID)
		intent.Targets[i].Platform = strings.TrimSpace(intent.Targets[i].Platform)
		intent.Targets[i].OS = strings.TrimSpace(intent.Targets[i].OS)
		intent.Targets[i].Architecture = strings.TrimSpace(intent.Targets[i].Architecture)
		intent.Targets[i].Format = strings.TrimSpace(intent.Targets[i].Format)
	}
	return intent
}

func (s *Service) buildInstaller(ctx context.Context, sourceRoot, archivePath string, intent CandidateIntent, metadata ReleaseMetadata) (string, artifactcustody.BuildIdentity, error) {
	var empty artifactcustody.BuildIdentity
	if err := extractBundle(ctx, archivePath, sourceRoot); err != nil {
		return "", empty, fmt.Errorf("extract pinned source bundle: %w", err)
	}
	scenarioRoot := filepath.Join(sourceRoot, "scenarios", intent.Scenario)
	if intent.Scenario != LPBSScenario || intent.Targets[0].OS != "linux" {
		return s.bundledInstaller(ctx, sourceRoot, intent, metadata)
	}
	if err := verifyLPBSSourceTree(scenarioRoot); err != nil {
		return "", empty, err
	}
	identity, err := deriveBuildIdentity(scenarioRoot, intent.SignerRef(), metadata)
	if err != nil {
		return "", empty, fmt.Errorf("derive exact source build identity: %w", err)
	}
	notice, err := publisherNotice(scenarioRoot, intent.Targets[0].OS)
	if err != nil {
		return "", empty, err
	}
	maps.Copy(identity.BuildInputs, notice)
	if err := s.ui.Build(ctx, scenarioRoot); err != nil {
		return "", empty, fmt.Errorf("rebuild %s UI from the pinned lockfile: %w", intent.Scenario, err)
	}
	path, err := s.builder.Build(ctx, intent.Scenario, filepath.Join(scenarioRoot, "platforms", "electron"), intent.Targets[0].ID)
	if err != nil {
		return "", empty, fmt.Errorf("build %s AppImage: %w", intent.Scenario, err)
	}
	if err := verifyPublisherNotice(scenarioRoot, intent.Targets[0].OS, notice); err != nil {
		return "", empty, err
	}
	return path, identity, nil
}

func (s *Service) BindQualification(intent CandidateIntent, objectID string, q artifactcustody.QualificationIdentity) (Result, error) {
	intent = canonicalIntent(intent)
	if err := validateIntent(intent); err != nil {
		return Result{}, err
	}
	ref, err := s.custody.LookupIntent(intent.CandidateIntentID, intent.Targets[0].ID)
	if err != nil || ref.ObjectID != objectID || !refMatchesIntent(ref, toPrebuildIdentity(intent, artifactcustody.BuildIdentity{})) || !s.retainedBytesMatch(ref) {
		return Result{}, errors.New("the retained object does not match the signed candidate intent")
	}
	ref, err = s.custody.BindQualification(intent.CandidateIntentID, objectID, q)
	if err != nil {
		return Result{}, err
	}
	return Result{Intent: intent, Source: sourceFromRef(ref), SourceBuildIdentity: ref.Prebuild.SourceBuildIdentity, Artifacts: []Artifact{artifactFromRef(ref)}}, nil
}

func toPrebuildIdentity(intent CandidateIntent, sourceBuild artifactcustody.BuildIdentity) artifactcustody.PrebuildIdentity {
	return artifactcustody.PrebuildIdentity{CandidateIntentID: intent.CandidateIntentID, Scenario: intent.Scenario, ProfileID: intent.ProfileID, CandidateCommit: intent.CandidateCommit, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch, SourceReleaseDigest: intent.SourceReleaseDigest, ProfileRevision: intent.ProfileRevision, ExpectedLinuxSignerRef: intent.ExpectedLinuxSignerRef, ExpectedSignerRef: intent.ExpectedSignerRef, InstallationScopes: slices.Clone(intent.InstallationScopes), SourceBuildIdentity: sourceBuild, PolicyDigest: intent.PolicyDigest, CapabilityDeclaration: intent.CapabilityDeclaration, Targets: append([]TargetIdentity(nil), intent.Targets...)}
}

func refMatchesIntent(ref artifactcustody.ArtifactRef, intent artifactcustody.PrebuildIdentity) bool {
	if ref.Prebuild == nil || len(intent.Targets) != 1 || ref.Target != intent.Targets[0].ID || !ref.SignatureMatches() ||
		ref.SourceReleaseDigest != intent.SourceReleaseDigest || ref.SourceCommit != intent.CandidateCommit || ref.SourceSnapshot != "pinned-git-commit" ||
		ref.Prebuild.SourceBuildIdentity.BuildInputs["source.scenario"] != intent.Scenario {
		return false
	}
	// A retry may not have re-derived the build inputs, but every selected
	// profile, source and destination field must match exactly.
	if intent.SourceBuildIdentity.DependencyLockDigest == "" {
		intent.SourceBuildIdentity = ref.Prebuild.SourceBuildIdentity
		intent.Windows = ref.Prebuild.Windows
	}
	return reflect.DeepEqual(*ref.Prebuild, intent)
}

func (s *Service) retainedBytesMatch(expected artifactcustody.ArtifactRef) bool {
	reader, observed, err := s.custody.Open(expected.ObjectID)
	if err != nil {
		return false
	}
	defer reader.Close()
	return reflect.DeepEqual(observed, expected)
}

func sourceFromRef(ref artifactcustody.ArtifactRef) artifactcustody.SourceProvenance {
	return artifactcustody.SourceProvenance{ReleaseDigest: ref.SourceReleaseDigest, SourceCommit: ref.SourceCommit, SourceSnapshot: ref.SourceSnapshot, SourceContentManifestSHA256: ref.SourceContentManifestSHA256, BundleSHA256: ref.SourceBundleSHA256}
}

func artifactFromRef(ref artifactcustody.ArtifactRef) Artifact {
	target := TargetIdentity{ID: ref.Target}
	if ref.Prebuild != nil {
		for _, candidateTarget := range ref.Prebuild.Targets {
			if candidateTarget.ID == ref.Target {
				target = candidateTarget
				break
			}
		}
	}
	return Artifact{Target: target, ObjectID: ref.ObjectID, SHA256: ref.SHA256, Size: ref.Size, SignatureDigest: ref.SignatureDigest, SignerRef: ref.SignerRef, CreatedAt: ref.CreatedAt}
}

func digestFile(path string) (string, int64, error) {
	f, err := openRegularFile(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), n, nil
}

func openRegularFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("path is not a regular file")
	}
	return os.Open(path)
}

func validDigest(value string) bool {
	return strings.HasPrefix(value, "sha256:") && validRawDigest(strings.TrimPrefix(value, "sha256:"))
}
func validRawDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func validReleaseDigest(value string) bool {
	return validRawDigest(value)
}

func safeName(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "intent"
	}
	return b.String()
}
