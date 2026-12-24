package browserextension

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ArtifactMetadata is the digest-bound identity of a built extension.
type ArtifactMetadata struct {
	ExtensionID             string
	Name                    string
	Version                 string
	ArtifactSHA256          string
	ManifestSHA256          string
	ArtifactBytes           int64
	Permissions             []string
	OptionalPermissions     []string
	HostPermissions         []string
	OptionalHostPermissions []string
}

// ReleaseManifest is the durable record that binds one built extension
// artifact to its identity, contract, permissions and distribution metadata.
type ReleaseManifest struct {
	SchemaVersion           int                `json:"schema_version"`
	ExtensionID             string             `json:"extension_id"`
	Name                    string             `json:"name"`
	Version                 string             `json:"version"`
	Channel                 string             `json:"channel"`
	ArtifactSHA256          string             `json:"artifact_sha256"`
	ManifestSHA256          string             `json:"manifest_sha256"`
	ArtifactBytes           int64              `json:"artifact_bytes"`
	Permissions             []string           `json:"permissions"`
	OptionalPermissions     []string           `json:"optional_permissions"`
	HostPermissions         []string           `json:"host_permissions"`
	OptionalHostPermissions []string           `json:"optional_host_permissions"`
	ProtocolVersions        []string           `json:"protocol_versions"`
	Capabilities            []string           `json:"capabilities"`
	StoreURLs               map[string]string  `json:"store_urls,omitempty"`
	Owner                   *OwnerPresentation `json:"owner,omitempty"`
}

// NewReleaseManifest builds a deterministic release record from verified
// artifact facts and declared source metadata. Store overrides let publish
// tooling attach store URLs without editing the extension source.
func NewReleaseManifest(artifact ArtifactMetadata, source SourceMetadata, storeOverrides map[string]string) (ReleaseManifest, error) {
	if source.SchemaVersion == 0 {
		source = DefaultSourceMetadata()
	}
	if err := ValidateSourceMetadata(source); err != nil {
		return ReleaseManifest{}, err
	}
	source = normalizeSourceMetadata(source)
	stores := cleanStoreURLs(source.StoreURLs)
	for browser, value := range cleanStoreURLs(storeOverrides) {
		if err := ValidateStoreURL(value); err != nil {
			return ReleaseManifest{}, fmt.Errorf("%s store URL: %w", browser, err)
		}
		stores[browser] = value
	}
	release := ReleaseManifest{
		SchemaVersion:           1,
		ExtensionID:             strings.TrimSpace(artifact.ExtensionID),
		Name:                    strings.TrimSpace(artifact.Name),
		Version:                 strings.TrimSpace(artifact.Version),
		Channel:                 source.Channel,
		ArtifactSHA256:          strings.ToLower(strings.TrimSpace(artifact.ArtifactSHA256)),
		ManifestSHA256:          strings.ToLower(strings.TrimSpace(artifact.ManifestSHA256)),
		ArtifactBytes:           artifact.ArtifactBytes,
		Permissions:             sortedUnique(artifact.Permissions),
		OptionalPermissions:     sortedUnique(artifact.OptionalPermissions),
		HostPermissions:         sortedUnique(artifact.HostPermissions),
		OptionalHostPermissions: sortedUnique(artifact.OptionalHostPermissions),
		ProtocolVersions:        source.ProtocolVersions,
		Capabilities:            source.Capabilities,
		StoreURLs:               stores,
		Owner:                   source.Owner,
	}
	if err := ValidateReleaseManifest(release); err != nil {
		return ReleaseManifest{}, err
	}
	return release, nil
}

// ValidateReleaseManifest verifies the release record contract.
func ValidateReleaseManifest(release ReleaseManifest) error {
	if release.SchemaVersion != 1 {
		return fmt.Errorf("schema_version %d is not supported", release.SchemaVersion)
	}
	if err := ValidateExtensionID(release.ExtensionID); err != nil {
		return err
	}
	if strings.TrimSpace(release.Name) == "" {
		return errors.New("name is required")
	}
	if err := ValidateVersion(release.Version); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	if release.Channel != ChannelDev && release.Channel != ChannelBeta && release.Channel != ChannelStable {
		return fmt.Errorf("channel %q is not supported", release.Channel)
	}
	if !isSHA256(release.ArtifactSHA256) {
		return errors.New("artifact_sha256 must be a lowercase SHA-256 hex digest")
	}
	if !isSHA256(release.ManifestSHA256) {
		return errors.New("manifest_sha256 must be a lowercase SHA-256 hex digest")
	}
	if release.ArtifactBytes <= 0 {
		return errors.New("artifact_bytes must be positive")
	}
	if len(release.ProtocolVersions) == 0 {
		return errors.New("protocol_versions is required")
	}
	for _, version := range release.ProtocolVersions {
		if !tokenPattern.MatchString(version) {
			return fmt.Errorf("protocol version %q is invalid", version)
		}
	}
	for _, capability := range release.Capabilities {
		if !tokenPattern.MatchString(capability) {
			return fmt.Errorf("capability %q is invalid", capability)
		}
	}
	for browser, storeURL := range release.StoreURLs {
		if !tokenPattern.MatchString(browser) {
			return fmt.Errorf("store browser %q is invalid", browser)
		}
		if err := ValidateStoreURL(storeURL); err != nil {
			return fmt.Errorf("%s store URL: %w", browser, err)
		}
	}
	if release.Owner != nil {
		if err := ValidateOwnerPresentation(*release.Owner); err != nil {
			return fmt.Errorf("owner: %w", err)
		}
	}
	return nil
}

func isSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
