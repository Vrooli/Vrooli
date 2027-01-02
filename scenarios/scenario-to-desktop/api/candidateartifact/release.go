package candidateartifact

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/shared/validation"
)

const (
	WebConsoleScenario = "web-console"
	WebConsoleStaging  = "web-console/staging"
)

func validateIntent(intent CandidateIntent) error {
	if intent.CandidateIntentID == "" || !validation.IsSafeScenarioName(intent.Scenario) || intent.ProfileID == "" || intent.Channel == "" || intent.PolicyVersion <= 0 || intent.DestinationRevisionID == "" || intent.AuthorizationEpoch == 0 || intent.ProfileRevision == "" || intent.PolicyDigest == "" || len(intent.Targets) != 1 ||
		(intent.ExpectedSignerRef == "") == (intent.ExpectedLinuxSignerRef == "") {
		return errors.New("complete DM candidate intent with one target and one signer is required")
	}
	target := intent.Targets[0]
	if intent.ExpectedSignerRef != "" {
		if err := deliveryramp.DesktopReleaseTarget(target).ValidateSigner(intent.ExpectedSignerRef); err != nil {
			return err
		}
		scopes, err := deliveryramp.CanonicalInstallationScopes(target.OS, intent.InstallationScopes)
		if err != nil || !slices.Equal(scopes, intent.InstallationScopes) {
			return errors.New("the profile must identify the exact installation scopes")
		}
	} else {
		// Prior immutable intents are readable only by their original Linux
		// producers. New profiles must use the explicit delivery contract.
		if intent.Scenario != LPBSScenario && intent.Scenario != WebConsoleScenario {
			return fmt.Errorf("signed candidates are unavailable for %q without an explicit target policy", intent.Scenario)
		}
		want := TargetIdentity{ID: TargetLinuxX64, Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}
		if intent.Scenario == WebConsoleScenario && intent.ProfileID == WebConsoleStaging {
			want.Format = "tar.gz"
		}
		if target != want || len(intent.InstallationScopes) > 0 || !strings.HasPrefix(intent.ExpectedLinuxSignerRef, "gpg:") || strings.TrimPrefix(intent.ExpectedLinuxSignerRef, "gpg:") == "" {
			return errors.New("legacy qualification requires the exact Linux target and GPG signer")
		}
	}
	if intent.ProfileID == WebConsoleStaging && (intent.Scenario != WebConsoleScenario || target.Format != "tar.gz" || intent.Channel != "staging") {
		return errors.New("the Web Console staging profile requires the staging channel and cloud archive")
	}
	if intent.Scenario == WebConsoleScenario && intent.ProfileID != WebConsoleStaging && (intent.Channel != "stable" || target.Format != "appimage") {
		return errors.New("Web Console desktop candidates require the stable channel and AppImage target")
	}
	if !validReleaseDigest(intent.SourceReleaseDigest) {
		return errors.New("source_release_digest must be a lowercase S2C release SHA256")
	}
	if (len(intent.CandidateCommit) != 40 && len(intent.CandidateCommit) != 64) || strings.Trim(intent.CandidateCommit, "0123456789abcdef") != "" {
		return errors.New("a full lowercase source commit is required")
	}
	return nil
}

func validateRelease(intent CandidateIntent, metadata ReleaseMetadata) error {
	if metadata.Scenario != intent.Scenario {
		return fmt.Errorf("S2C release belongs to %q, expected %q", metadata.Scenario, intent.Scenario)
	}
	if metadata.GOOS != "linux" || metadata.GOARCH != "amd64" {
		return errors.New("S2C release requires a Linux amd64 control plane")
	}
	if metadata.ReleaseDigest != intent.SourceReleaseDigest || !metadata.Complete || metadata.SourceCommit != intent.CandidateCommit || metadata.SourceSnapshot != "pinned-git-commit" || metadata.SourceDirty {
		return errors.New("S2C release is not complete clean pinned source for this candidate intent")
	}
	if !validRawDigest(metadata.BundleSHA256) || metadata.BundleSize <= 0 || metadata.BundleSize > maxBundleBytes || !validRawDigest(metadata.SourceContentManifestSHA) || !validDigest(metadata.ClosureDigest) {
		return errors.New("S2C release has invalid or unsupported bundle provenance")
	}
	return nil
}

// The signed cloud artifact is the exact release archive. Inspect only its
// root manifest, without unpacking or executing any of its contents.
func stagingBuildIdentity(ctx context.Context, path string, metadata ReleaseMetadata) (artifactcustody.BuildIdentity, error) {
	var empty artifactcustody.BuildIdentity
	source, err := openRegularFile(path)
	if err != nil {
		return empty, err
	}
	defer source.Close()
	zr, err := gzip.NewReader(source)
	if err != nil {
		return empty, err
	}
	defer zr.Close()
	tr := tar.NewReader(io.LimitReader(zr, 2*maxBundleBytes))
	for {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		h, err := tr.Next()
		if err != nil {
			return empty, fmt.Errorf("read Web Console staging manifest from pinned release: %w", err)
		}
		if h.Name != ".vrooli/cloud/manifest.json" {
			continue
		}
		var manifest struct {
			Scenario struct {
				ID string `json:"id"`
			} `json:"scenario"`
			Environment string `json:"environment"`
			Edge        struct {
				Domain string `json:"domain"`
			} `json:"edge"`
		}
		if h.Typeflag != tar.TypeReg || h.Size > 1<<20 || json.NewDecoder(tr).Decode(&manifest) != nil || manifest.Scenario.ID != metadata.Scenario || manifest.Environment != "staging" || manifest.Edge.Domain != "staging.vrooli.com" {
			return empty, errors.New("the release archive does not contain the reviewed Web Console staging manifest")
		}
		return artifactcustody.BuildIdentity{DependencyLockDigest: metadata.ClosureDigest, BuildInputs: map[string]string{
			"source.release_digest": metadata.ReleaseDigest,
			"source.commit":         metadata.SourceCommit,
			"source.bundle_sha256":  metadata.BundleSHA256,
			"cloud_bundle_sha256":   metadata.BundleSHA256,
		}}, nil
	}
}

// VerifyPublisherNoticeSource re-derives the explicit publisher declaration
// and scenario LICENSE digest from the immutable source release named by the
// retained candidate. The release staging authority uses this instead of
// trusting a mutable copy of the derived build inputs: only the pinned source
// bytes checked by the existing S2C reader can establish that the license and
// notice evidence belong to this candidate.
func VerifyPublisherNoticeSource(ctx context.Context, provider SourceProvider, scenario, commit, releaseDigest string, inputs map[string]string) error {
	if provider == nil {
		return errors.New("retained publisher notice source verifier is unavailable")
	}
	if !validation.IsSafeScenarioName(scenario) || !filepath.IsLocal(scenario) {
		return errors.New("retained publisher notice source scenario is invalid")
	}
	if strings.TrimSpace(inputs["desktop.license"]) == "" || !validDigest(inputs["desktop.notice_sha256"]) {
		return errors.New("retained desktop publisher notice evidence is incomplete")
	}
	if inputs["source.scenario"] != scenario || inputs["source.commit"] != commit || inputs["source.release_digest"] != releaseDigest {
		return errors.New("retained desktop source provenance differs from the approved candidate")
	}
	metadata, err := provider.GetRelease(ctx, releaseDigest)
	if err != nil {
		return fmt.Errorf("load pinned source release for publisher notice: %w", err)
	}
	if metadata.Scenario != scenario || metadata.ReleaseDigest != releaseDigest || metadata.SourceCommit != commit ||
		metadata.SourceSnapshot != "pinned-git-commit" || metadata.SourceDirty || !metadata.Complete || metadata.GOOS != "linux" || metadata.GOARCH != "amd64" ||
		!validRawDigest(metadata.BundleSHA256) || metadata.BundleSize <= 0 || metadata.BundleSize > maxBundleBytes || !validRawDigest(metadata.SourceContentManifestSHA) {
		return errors.New("pinned source release metadata does not match the retained desktop candidate")
	}
	if inputs["source.bundle_sha256"] != metadata.BundleSHA256 {
		return errors.New("retained desktop source bundle differs from the pinned source release")
	}
	work, err := os.MkdirTemp("", "desktop-notice-source-")
	if err != nil {
		return fmt.Errorf("create publisher notice source workspace: %w", err)
	}
	defer os.RemoveAll(work)
	archivePath := filepath.Join(work, "source.tar.gz")
	if err := provider.DownloadBundle(ctx, releaseDigest, metadata, archivePath); err != nil {
		return fmt.Errorf("download pinned source release for publisher notice: %w", err)
	}
	archiveDigest, archiveSize, err := digestFile(archivePath)
	if err != nil {
		return fmt.Errorf("read downloaded publisher notice source: %w", err)
	}
	if strings.TrimPrefix(archiveDigest, "sha256:") != metadata.BundleSHA256 || archiveSize != metadata.BundleSize {
		return errors.New("downloaded publisher notice source bytes do not match the pinned release")
	}
	sourceRoot := filepath.Join(work, "source")
	if err := extractBundle(ctx, archivePath, sourceRoot); err != nil {
		return fmt.Errorf("extract pinned publisher notice source: %w", err)
	}
	root, err := os.OpenRoot(filepath.Join(sourceRoot, "scenarios", scenario))
	if err != nil {
		return errors.New("pinned source release omits the retained scenario")
	}
	defer root.Close()
	service, err := readRootJSONMap(root, filepath.Join(".vrooli", "service.json"), 4<<20)
	if err != nil {
		return errors.New("pinned source publisher declaration is unavailable")
	}
	meta, _ := service["service"].(map[string]any)
	declared, _ := meta["license"].(string)
	source, err := readRootNotice(root, "LICENSE")
	if err != nil {
		return errors.New("pinned source release omits the publisher LICENSE")
	}
	expected, err := deliveryramp.PublisherNotice(declared, source)
	if err != nil {
		return err
	}
	uiRel := filepath.Join("ui", "package.json")
	if info, statErr := root.Lstat(uiRel); statErr == nil {
		if !info.Mode().IsRegular() || info.Size() > 4<<20 {
			return errors.New("pinned source UI license declaration is not a safe regular file")
		}
		if ui, readErr := readRootJSONMap(root, uiRel, 4<<20); readErr == nil {
			if uiLicense, ok := ui["license"].(string); ok && uiLicense != "" && uiLicense != declared {
				return errors.New("pinned source UI license declaration differs from the publisher declaration")
			}
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return errors.New("pinned source UI declaration is unavailable")
	}
	if inputs["desktop.license"] != expected["desktop.license"] {
		return errors.New("retained desktop license declaration differs from the pinned source release")
	}
	if inputs["desktop.notice_sha256"] != expected["desktop.notice_sha256"] {
		return errors.New("retained desktop publisher notice differs from the pinned source release")
	}
	return nil
}
