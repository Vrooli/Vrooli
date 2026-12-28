package candidateartifact

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"scenario-to-desktop-api/artifactcustody"
)

const (
	WebConsoleScenario = "web-console"
	WebConsoleStaging  = "web-console/staging"
)

func validateIntent(intent CandidateIntent) error {
	if intent.CandidateIntentID == "" || intent.ProfileID == "" || intent.Channel == "" || intent.PolicyVersion <= 0 || intent.DestinationRevisionID == "" || intent.AuthorizationEpoch == 0 || intent.ProfileRevision == "" || strings.TrimPrefix(intent.ExpectedLinuxSignerRef, "gpg:") == "" || !strings.HasPrefix(intent.ExpectedLinuxSignerRef, "gpg:") || intent.PolicyDigest == "" {
		return errors.New("complete DM candidate intent with a Linux GPG signer is required")
	}
	want := TargetIdentity{ID: TargetLinuxX64, Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}
	switch intent.Scenario {
	case LPBSScenario:
		// LPBS qualification launches its signed AppImage, including for cloud.
	case WebConsoleScenario:
		if intent.ProfileID != WebConsoleStaging || intent.Channel != "staging" {
			return errors.New("Web Console signed cloud candidates require the web-console/staging profile and staging channel")
		}
		want.Format = "tar.gz"
	case "system-monitor":
		return errors.New("System Monitor has no pinned cloud profile or signed Electron project. Use the private Linux installer")
	default:
		return fmt.Errorf("signed candidates are unavailable for %q", intent.Scenario)
	}
	if len(intent.Targets) != 1 || intent.Targets[0] != want {
		return fmt.Errorf("%s qualification requires one Linux x64 %s target", intent.Scenario, want.Format)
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
