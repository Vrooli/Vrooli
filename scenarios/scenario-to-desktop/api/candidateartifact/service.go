package candidateartifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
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
	source   SourceProvider
	ui       UIBuilder
	builder  Builder
	custody  Custody
	tempRoot string
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
}

func New(source SourceProvider, ui UIBuilder, builder Builder, custody Custody, tempRoot string) (*Service, error) {
	if source == nil || ui == nil || builder == nil || custody == nil || strings.TrimSpace(tempRoot) == "" {
		return nil, errors.New("candidate artifact materializer dependencies and temp root are required")
	}
	if err := os.MkdirAll(tempRoot, 0700); err != nil {
		return nil, fmt.Errorf("create candidate workspace root: %w", err)
	}
	return &Service{source: source, ui: ui, builder: builder, custody: custody, tempRoot: tempRoot, locks: map[string]*sync.Mutex{}}, nil
}

func (s *Service) intentLock(key string) func() {
	s.mu.Lock()
	lock := s.locks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		s.locks[key] = lock
	}
	s.mu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (s *Service) Materialize(ctx context.Context, intent CandidateIntent) (Result, error) {
	intent = canonicalIntent(intent)
	if err := validateIntent(intent); err != nil {
		return Result{}, err
	}
	unlock := s.intentLock(intent.CandidateIntentID)
	defer unlock()
	prebuild := toPrebuildIdentity(intent, artifactcustody.BuildIdentity{})
	targetID := intent.Targets[0].ID
	if ref, err := s.custody.LookupIntent(intent.CandidateIntentID, targetID); err == nil {
		if !refMatchesIntent(ref, prebuild) {
			return Result{}, errors.New("existing custody reference conflicts with the DM candidate intent")
		}
		return Result{Intent: intent, Source: sourceFromRef(ref), SourceBuildIdentity: ref.Prebuild.SourceBuildIdentity, Artifacts: []Artifact{artifactFromRef(ref)}}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("look up candidate intent artifact: %w", err)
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
	sourceRoot := filepath.Join(work, "source")
	if err := extractBundle(ctx, archivePath, sourceRoot); err != nil {
		return Result{}, fmt.Errorf("extract pinned S2C source bundle: %w", err)
	}
	scenarioRoot := filepath.Join(sourceRoot, "scenarios", LPBSScenario)
	if err := verifyLPBSSourceTree(scenarioRoot); err != nil {
		return Result{}, err
	}
	buildIdentity, err := deriveBuildIdentity(scenarioRoot, intent.ExpectedLinuxSignerRef, metadata)
	if err != nil {
		return Result{}, fmt.Errorf("derive exact source build identity: %w", err)
	}
	if err := s.ui.Build(ctx, scenarioRoot); err != nil {
		return Result{}, fmt.Errorf("rebuild LPBS UI from the pinned lockfile: %w", err)
	}
	desktopPath := filepath.Join(scenarioRoot, "platforms", "electron")
	buildResult, err := s.builder.Build(ctx, LPBSScenario, desktopPath, targetID)
	if err != nil {
		return Result{}, fmt.Errorf("build LPBS Electron candidate with S2D build owner: %w", err)
	}
	if strings.TrimSpace(buildResult.SignatureDigest) == "" || strings.TrimSpace(buildResult.SignerRef) == "" {
		return Result{}, errors.New("S2D build owner did not return the required signature identity")
	}
	if expectedSigner := intent.ExpectedLinuxSignerRef; expectedSigner == "" || expectedSigner != buildResult.SignerRef {
		return Result{}, errors.New("S2D signer identity does not match DM candidate intent build_inputs.linux_signer_ref")
	}
	buildIdentity.BuildInputs["linux_signer_ref"] = buildResult.SignerRef
	prebuild = toPrebuildIdentity(intent, buildIdentity)
	artifactFile, err := openRegularFile(buildResult.ArtifactPath)
	if err != nil {
		return Result{}, fmt.Errorf("open S2D-built AppImage: %w", err)
	}
	defer artifactFile.Close()
	artifactDigest, _, err := digestFile(buildResult.ArtifactPath)
	if err != nil {
		return Result{}, fmt.Errorf("digest S2D-built AppImage: %w", err)
	}
	provenance := artifactcustody.SourceProvenance{ReleaseDigest: metadata.ReleaseDigest, SourceCommit: metadata.SourceCommit, SourceSnapshot: metadata.SourceSnapshot, SourceContentManifestSHA256: metadata.SourceContentManifestSHA, BundleSHA256: metadata.BundleSHA256}
	ref, err := s.custody.ImportPrebuild(ctx, prebuild, provenance, targetID, artifactFile, artifactDigest, buildResult.SignatureDigest, buildResult.SignerRef)
	if err != nil {
		return Result{}, fmt.Errorf("retain candidate AppImage in artifact custody: %w", err)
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
	intent.PolicyDigest = strings.TrimSpace(intent.PolicyDigest)
	if intent.CapabilityDeclaration != nil {
		clone := *intent.CapabilityDeclaration
		intent.CapabilityDeclaration = &clone
	}
	for i := range intent.Targets {
		intent.Targets[i].ID = strings.TrimSpace(intent.Targets[i].ID)
		intent.Targets[i].Platform = strings.TrimSpace(intent.Targets[i].Platform)
		intent.Targets[i].OS = strings.TrimSpace(intent.Targets[i].OS)
		intent.Targets[i].Architecture = strings.TrimSpace(intent.Targets[i].Architecture)
		intent.Targets[i].Format = strings.TrimSpace(intent.Targets[i].Format)
	}
	return intent
}

func validateIntent(intent CandidateIntent) error {
	if intent.CandidateIntentID == "" || intent.Scenario != LPBSScenario || intent.ProfileID == "" || intent.CandidateCommit == "" || intent.Channel == "" || intent.PolicyVersion <= 0 || intent.DestinationRevisionID == "" || intent.AuthorizationEpoch == 0 || intent.ProfileRevision == "" || intent.ExpectedLinuxSignerRef == "" || intent.PolicyDigest == "" {
		return errors.New("complete DM candidate intent is required")
	}
	if !validReleaseDigest(intent.SourceReleaseDigest) {
		return errors.New("source_release_digest must be a lowercase S2C release SHA256")
	}
	want := TargetIdentity{ID: TargetLinuxX64, Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}
	if len(intent.Targets) != 1 || intent.Targets[0] != want {
		return fmt.Errorf("candidate artifact target set must be exactly [%+v]", want)
	}
	return nil
}

func validateRelease(intent CandidateIntent, metadata ReleaseMetadata) error {
	if metadata.ReleaseDigest != intent.SourceReleaseDigest || !metadata.Complete || metadata.SourceCommit != intent.CandidateCommit || metadata.SourceSnapshot != "pinned-git-commit" || metadata.SourceDirty {
		return errors.New("S2C release is not complete clean pinned source for this candidate intent")
	}
	if !validRawDigest(metadata.BundleSHA256) || metadata.BundleSize <= 0 || metadata.BundleSize > maxBundleBytes || !validRawDigest(metadata.SourceContentManifestSHA) {
		return errors.New("S2C release has invalid or unsupported bundle provenance")
	}
	return nil
}

func toPrebuildIdentity(intent CandidateIntent, sourceBuild artifactcustody.BuildIdentity) artifactcustody.PrebuildIdentity {
	return artifactcustody.PrebuildIdentity{CandidateIntentID: intent.CandidateIntentID, Scenario: intent.Scenario, ProfileID: intent.ProfileID, CandidateCommit: intent.CandidateCommit, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch, SourceReleaseDigest: intent.SourceReleaseDigest, ProfileRevision: intent.ProfileRevision, ExpectedLinuxSignerRef: intent.ExpectedLinuxSignerRef, SourceBuildIdentity: sourceBuild, PolicyDigest: intent.PolicyDigest, CapabilityDeclaration: intent.CapabilityDeclaration, Targets: append([]TargetIdentity(nil), intent.Targets...)}
}

func refMatchesIntent(ref artifactcustody.ArtifactRef, intent artifactcustody.PrebuildIdentity) bool {
	if ref.Prebuild == nil || ref.Prebuild.CandidateIntentID != intent.CandidateIntentID || ref.Prebuild.Scenario != intent.Scenario || ref.Prebuild.ProfileID != intent.ProfileID || ref.Prebuild.CandidateCommit != intent.CandidateCommit || ref.Prebuild.Channel != intent.Channel || ref.Prebuild.PolicyVersion != intent.PolicyVersion || ref.Prebuild.DestinationRevisionID != intent.DestinationRevisionID || ref.Prebuild.AuthorizationEpoch != intent.AuthorizationEpoch || ref.Prebuild.SourceReleaseDigest != intent.SourceReleaseDigest || ref.Prebuild.ProfileRevision != intent.ProfileRevision || ref.Prebuild.ExpectedLinuxSignerRef != intent.ExpectedLinuxSignerRef || ref.Prebuild.PolicyDigest != intent.PolicyDigest || !reflect.DeepEqual(ref.Prebuild.CapabilityDeclaration, intent.CapabilityDeclaration) || !reflect.DeepEqual(ref.Prebuild.Targets, intent.Targets) || ref.SourceReleaseDigest != intent.SourceReleaseDigest || ref.SourceCommit != intent.CandidateCommit {
		return false
	}
	return ref.Target == TargetLinuxX64
}

func samePrebuildRef(a, b *artifactcustody.PrebuildIdentity) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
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
