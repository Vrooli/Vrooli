package browserextension

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BuildInHouseCatalog reads every scenario-owned extension source under
// <repoRoot>/scenarios/*/extension. A scenario opts into the first-party
// catalog by shipping a valid vrooli-extension.json next to its manifest.json.
// Manifest metadata remains the source of truth for identity, version and
// permissions; vrooli-extension.json only adds the owner presentation and
// entry point that Chrome's manifest cannot express.
func BuildInHouseCatalog(repoRoot string) ([]BuiltInExtension, error) {
	pattern := filepath.Join(repoRoot, "scenarios", "*", "extension", MetadataFileName)
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("find scenario extension metadata: %w", err)
	}
	sort.Strings(matches)
	extensions := make([]BuiltInExtension, 0, len(matches))
	seenIDs := make(map[string]string, len(matches))
	seenScenarios := make(map[string]string, len(matches))
	for _, metadataPath := range matches {
		directory := filepath.Dir(metadataPath)
		scenario := filepath.Base(filepath.Dir(directory))
		rawMetadata, err := os.ReadFile(metadataPath)
		if err != nil {
			return nil, fmt.Errorf("%s: read metadata: %w", scenario, err)
		}
		metadata, err := ParseSourceMetadata(rawMetadata)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", scenario, err)
		}
		rawManifest, err := os.ReadFile(filepath.Join(directory, "manifest.json"))
		if err != nil {
			return nil, fmt.Errorf("%s: read manifest: %w", scenario, err)
		}
		var manifest Manifest
		if err := json.Unmarshal(rawManifest, &manifest); err != nil {
			return nil, fmt.Errorf("%s: manifest.json is invalid JSON: %w", scenario, err)
		}
		if manifest.ManifestVersion != 3 {
			return nil, fmt.Errorf("%s: manifest_version must be 3", scenario)
		}
		// Scenario extension sources are templates: placeholders are filled by
		// scenario-to-extension at release time. Read the released identity when
		// present so the catalog still reflects the exact shipped name/version.
		var release struct {
			ReleaseManifest
			BuildID string `json:"build_id"`
		}
		if rawRelease, releaseErr := os.ReadFile(filepath.Join(directory, "release.json")); releaseErr == nil {
			if err := json.Unmarshal(rawRelease, &release); err != nil {
				return nil, fmt.Errorf("%s: invalid extension release: %w", scenario, err)
			}
			if release.ArtifactSHA256 != "" && strings.TrimSpace(release.BuildID) == "" {
				return nil, fmt.Errorf("%s: release.json needs build_id to provision its pinned artifact", scenario)
			}
			if release.BuildID != "" {
				if err := ValidateReleaseManifest(release.ReleaseManifest); err != nil {
					return nil, fmt.Errorf("%s: %w", scenario, err)
				}
			}

		}
		if strings.Contains(manifest.Name, "{{") && strings.TrimSpace(release.Name) != "" {
			manifest.Name = release.Name
		}
		if strings.Contains(manifest.Version, "{{") && strings.TrimSpace(release.Version) != "" {
			manifest.Version = release.Version
		}
		if strings.TrimSpace(manifest.Name) == "" || strings.Contains(manifest.Name, "{{") {
			return nil, fmt.Errorf("%s: manifest name is required", scenario)
		}
		if err := ValidateVersion(manifest.Version); err != nil {
			return nil, fmt.Errorf("%s: manifest version: %w", scenario, err)
		}
		id, err := ExtensionIDFromManifest(manifest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", scenario, err)
		}
		if previous, exists := seenIDs[id]; exists {
			return nil, fmt.Errorf("%s and %s both declare extension %s", previous, scenario, id)
		}
		if previous, exists := seenScenarios[scenario]; exists {
			return nil, errors.New("multiple extension sources for scenario " + previous)
		}
		seenIDs[id] = scenario
		seenScenarios[scenario] = directory
		entry := BuiltInExtension{
			Popup:           strings.TrimSpace(manifest.Action.DefaultPopup) != "",
			ID:              id,
			Name:            strings.TrimSpace(manifest.Name),
			Description:     strings.TrimSpace(manifest.Description),
			Version:         strings.TrimSpace(manifest.Version),
			Scenario:        scenario,
			Permissions:     orderedUnique(append(append([]string(nil), manifest.Permissions...), manifest.OptionalPermissions...)),
			HostPermissions: orderedUnique(append(append([]string(nil), manifest.HostPermissions...), manifest.OptionalHostPermissions...)),
		}
		if release.BuildID != "" {
			if release.ExtensionID != id || release.Version != entry.Version || release.Name != entry.Name {
				return nil, fmt.Errorf("%s: release identity differs from extension", scenario)
			}
			entry.BuildID = release.BuildID
			entry.ArtifactSHA256 = release.ArtifactSHA256
		}
		if strings.Contains(entry.Description, "{{") {
			entry.Description = ""
		}
		if metadata.Owner != nil {
			if metadata.Owner.Description != "" {
				entry.Description = metadata.Owner.Description
			}
			entry.Icon = metadata.Owner.Icon
			if metadata.Owner.Interface != nil {
				entry.Interface = &ExtensionInterface{
					Path:  metadata.Owner.Interface.Path,
					Label: metadata.Owner.Interface.Label,
				}
			}
			if entry.Icon != "" {
				info, statErr := os.Stat(filepath.Join(directory, filepath.FromSlash(entry.Icon)))
				if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 256<<10 {
					return nil, fmt.Errorf("%s: owner icon %q is missing or invalid", scenario, entry.Icon)
				}
			}
		}
		extensions = append(extensions, entry)
	}
	return extensions, nil
}

func orderedUnique(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
