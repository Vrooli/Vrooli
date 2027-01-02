package releaseinstall

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	installtrust "github.com/vrooli/vrooli/install"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"golang.org/x/mod/semver"
)

// ReleaseDiscoverySchemaVersion is the schema version of ReleaseDiscovery.
const ReleaseDiscoverySchemaVersion = 1

// ReleaseDiscoverySource names one server-trusted release location. Either
// ReleaseURL names a credential-free HTTPS directory containing the release
// metadata (the official latest source is configured repository
// releases/latest/download), or Files names an absolute local media directory.
type ReleaseDiscoverySource struct {
	ID         string `json:"id"`
	ReleaseURL string `json:"release_url,omitempty"`
	Files      string `json:"files,omitempty"`
}

// ReleaseDiscoveryRequest asks for metadata-only resolution of one configured
// release location for a supported target and canonical setup profile. Version
// is optional; when empty the signed release's own exact stable tag is used,
// and when set it must match that tag.
type ReleaseDiscoveryRequest struct {
	Source  ReleaseDiscoverySource `json:"source"`
	Target  publicbundle.Target    `json:"target"`
	Profile string                 `json:"profile"`
	Version string                 `json:"version,omitempty"`
}

// ReleaseDiscovery is the authenticated, metadata-only identity of one exact
// stable release. It carries no release locator: callers pass Version with the
// server-configured source to the normal exact review contract, which verifies
// the release again before any review or execution.
type ReleaseDiscovery struct {
	SchemaVersion  int                 `json:"schema_version"`
	SourceID       string              `json:"source_id"`
	Version        string              `json:"version"`
	Revision       string              `json:"revision"`
	Channel        string              `json:"channel"`
	BuiltAt        string              `json:"built_at,omitempty"`
	SourceDigest   string              `json:"source_digest,omitempty"`
	Publisher      string              `json:"publisher"`
	ManifestSHA256 string              `json:"manifest_sha256"`
	Target         publicbundle.Target `json:"target"`
	Profile        string              `json:"profile"`
	Targets        []string            `json:"targets,omitempty"`
}

// DiscoverRelease authenticates release metadata from one server-configured
// location without installing, downloading programs or extracting an archive.
// It uses only the compiled release anchor and the existing bounded fetch and
// local-media readers, and returns the exact stable tag identity for a later
// exact-version review.
func DiscoverRelease(ctx context.Context, request ReleaseDiscoveryRequest) (ReleaseDiscovery, error) {
	return discoverRelease(ctx, request, installtrust.ReleasePublicKey(), download)
}

func discoverRelease(ctx context.Context, request ReleaseDiscoveryRequest, anchor []byte, fetch runtimeFetchFunc) (ReleaseDiscovery, error) {
	var result ReleaseDiscovery
	sourceID := strings.TrimSpace(request.Source.ID)
	releaseURL := strings.TrimSpace(request.Source.ReleaseURL)
	files := strings.TrimSpace(request.Source.Files)
	requestedVersion := strings.TrimSpace(request.Version)
	if sourceID == "" {
		return result, discoveryError(ErrReleaseSourceInvalid, errors.New("a server-configured release source id is required"))
	}
	if (releaseURL == "") == (files == "") {
		return result, discoveryError(ErrReleaseSourceInvalid, errors.New("choose either one release address or local signed release files"))
	}
	if releaseURL != "" {
		u, err := url.Parse(releaseURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return result, discoveryError(ErrReleaseSourceInvalid, errors.New("release discovery needs a credential-free HTTPS release address"))
		}
	} else {
		if err := checkRuntimePath(files); err != nil {
			return result, fmt.Errorf("local release files: %w", discoveryError(ErrReleaseSourceInvalid, err))
		}
		info, err := os.Lstat(files)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return result, discoveryError(ErrReleaseSourceInvalid, errors.New("local release files must be a plain directory"))
		}
	}
	if !publicbundle.Supported(request.Target) {
		return result, discoveryError(ErrReleaseUnsupported, fmt.Errorf("unsupported release target %s/%s", request.Target.OS, request.Target.Arch))
	}
	profile, err := setupcontract.Resolve(request.Profile)
	if err != nil {
		return result, fmt.Errorf("--profile: %w", discoveryError(ErrReleaseUnsupported, err))
	}
	if requestedVersion != "" && !isExactStableReleaseTag(requestedVersion) {
		return result, discoveryError(ErrReleaseInvalidInput, errors.New("select an exact fixed stable release tag, for example v1.2.3"))
	}
	if len(bytes.TrimSpace(anchor)) == 0 {
		return result, discoveryError(ErrReleaseAuthorityUnavailable, errors.New("release trust anchor is unavailable"))
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	local := files != ""
	workDir := ""
	if !local {
		dir, err := os.MkdirTemp("", "vrooli-release-discovery-")
		if err != nil {
			return result, err
		}
		workDir = dir
		defer os.RemoveAll(workDir)
	}
	assetPath := func(asset string, limit int64) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if local {
			return filepath.Join(files, asset), nil
		}
		path := filepath.Join(workDir, asset)
		if err := fetch(ctx, joinReleaseURL(releaseURL, asset), path, limit); err != nil {
			return "", fmt.Errorf("fetch signed release %s: %w", asset, discoveryFetchError(asset == ManifestAsset, err))
		}
		return path, nil
	}

	manifestPath, err := assetPath(ManifestAsset, manifestLimit)
	if err != nil {
		return result, err
	}
	manifestRaw, err := readRegular(manifestPath, manifestLimit)
	if err != nil {
		return result, fmt.Errorf("read release manifest: %w", discoveryError(ErrReleaseIncomplete, err))
	}
	signaturePath, err := assetPath(SignatureAsset, signatureLimit)
	if err != nil {
		return result, err
	}
	signatureRaw, err := readRegular(signaturePath, signatureLimit)
	if err != nil {
		return result, fmt.Errorf("read release signature: %w", discoveryError(ErrReleaseIncomplete, err))
	}
	publicKeyPath, err := assetPath(PublicKeyAsset, signatureLimit)
	if err != nil {
		return result, err
	}
	publicKey, err := readRegular(publicKeyPath, signatureLimit)
	if err != nil {
		return result, fmt.Errorf("read release public key: %w", discoveryError(ErrReleaseIncomplete, err))
	}
	if !bytes.Equal(bytes.TrimSpace(publicKey), bytes.TrimSpace(anchor)) {
		return result, discoveryError(ErrReleaseIncomplete, errors.New("unexpected release public key; release discovery uses only the compiled release owner key"))
	}
	if err := verifySignature(manifestRaw, signatureRaw, anchor); err != nil {
		return result, discoveryError(ErrReleaseIncomplete, err)
	}
	manifest, err := parseManifest(manifestRaw)
	if err != nil {
		return result, discoveryError(ErrReleaseMalformed, err)
	}
	if _, ok := manifest[InfoAsset]; !ok {
		return result, discoveryError(ErrReleaseIncomplete, errors.New("this release does not include the required release provenance"))
	}
	infoPath, err := assetPath(InfoAsset, provenanceLimit)
	if err != nil {
		return result, err
	}
	infoRaw, err := readRegular(infoPath, provenanceLimit)
	if err != nil {
		return result, fmt.Errorf("read release provenance: %w", discoveryError(ErrReleaseIncomplete, err))
	}
	if hashBytes(infoRaw) != manifest[InfoAsset] {
		return result, discoveryError(ErrReleaseIncomplete, errors.New("release provenance does not match its signed digest"))
	}
	info, err := loadReleaseInfo(infoRaw)
	if err != nil {
		return result, discoveryError(ErrReleaseMalformed, err)
	}
	if err := validateReleaseInfo(info, manifest, request.Target); err != nil {
		return result, fmt.Errorf("release provenance: %w", err)
	}
	if info.Channel != ChannelRelease || info.Dirty || !isExactStableReleaseTag(info.Version) {
		return result, discoveryError(ErrReleaseNoStable, errors.New("release discovery requires the exact clean fixed stable release"))
	}
	if requestedVersion != "" && info.Version != requestedVersion {
		return result, discoveryError(ErrReleaseStale, fmt.Errorf("release version %s does not match the requested fixed release %s", info.Version, requestedVersion))
	}
	if err := validateNodeBundleManifest(manifest, request.Target); err != nil {
		return result, discoveryError(ErrReleaseIncomplete, err)
	}
	switch profile.Name {
	case setupcontract.ProfileMinimal:
		if !publicbundle.RuntimeTarget(request.Target) {
			return result, discoveryError(ErrReleaseUnsupported, fmt.Errorf("the minimal profile requires the Windows x64 managed target, not %s/%s", request.Target.OS, request.Target.Arch))
		}
		runtimeAsset := publicbundle.RuntimeAssetName(request.Target)
		runtimeDigest, ok := manifest[runtimeAsset]
		if !ok || !isHexSHA256(runtimeDigest) {
			return result, discoveryError(ErrReleaseIncomplete, fmt.Errorf("this release does not include the required %s", runtimeAsset))
		}
		runtimePath, err := assetPath(runtimeAsset, publicbundle.MaxRuntimeInfoBytes)
		if err != nil {
			return result, err
		}
		runtimeRaw, err := readRegular(runtimePath, publicbundle.MaxRuntimeInfoBytes)
		if err != nil {
			return result, fmt.Errorf("read managed runtime metadata: %w", discoveryError(ErrReleaseIncomplete, err))
		}
		if hashBytes(runtimeRaw) != runtimeDigest {
			return result, discoveryError(ErrReleaseIncomplete, errors.New("managed runtime metadata does not match its signed digest"))
		}
		if _, err := publicbundle.ReadRuntimeInfo(runtimeRaw, request.Target, info.Version, manifest); err != nil {
			return result, fmt.Errorf("the minimal profile is unavailable for this release: %w", discoveryError(ErrReleaseIncomplete, err))
		}
	case setupcontract.ProfileDevelopment, setupcontract.ProfileProduction:
		sourceDigest, ok := manifest[SourceAsset]
		if !ok || !isHexSHA256(sourceDigest) {
			return result, discoveryError(ErrReleaseIncomplete, errors.New("Vrooli release manifest has no valid source archive digest"))
		}
		if !strings.EqualFold(info.SourceSHA256, sourceDigest) {
			return result, discoveryError(ErrReleaseIncomplete, errors.New("release provenance source digest does not match the authenticated source archive"))
		}
	default:
		return result, discoveryError(ErrReleaseUnsupported, fmt.Errorf("release discovery does not cover the %s profile", profile.Name))
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return ReleaseDiscovery{
		SchemaVersion: ReleaseDiscoverySchemaVersion, SourceID: sourceID,
		Version: info.Version, Revision: info.Revision, Channel: info.Channel, BuiltAt: info.BuiltAt,
		SourceDigest: info.SourceSHA256, Publisher: publisherFingerprint(anchor),
		ManifestSHA256: hashBytes(manifestRaw), Target: request.Target, Profile: profile.Name,
		Targets: append([]string(nil), info.Targets...),
	}, nil
}

func isExactStableReleaseTag(version string) bool {
	return semver.IsValid(version) && semver.Canonical(version) == version && semver.Prerelease(version) == "" && semver.Build(version) == ""
}
