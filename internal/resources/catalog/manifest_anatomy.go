package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
)

var resourceSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// ManifestAnatomy is a privacy-safe, declaration-only projection of one
// resource manifest. Catalog slug is the canonical identity; ManifestName is
// retained separately so a mismatch cannot silently corrupt joins.
type ManifestAnatomy struct {
	ResourceID         string                           `json:"resourceId"`
	ManifestName       string                           `json:"manifestName"`
	IdentityConsistent bool                             `json:"identityConsistent"`
	DisplayName        string                           `json:"displayName,omitempty"`
	PlainName          string                           `json:"plainName,omitempty"`
	Description        string                           `json:"description,omitempty"`
	Category           string                           `json:"category,omitempty"`
	Driver             string                           `json:"driver"`
	Privilege          string                           `json:"privilege,omitempty"`
	Bundling           string                           `json:"bundling,omitempty"`
	Requirements       manifestpkg.ResourceRequirements `json:"requirements,omitempty"`
	Platforms          manifestpkg.ResourcePlatforms    `json:"platforms,omitempty"`
	Ports              []manifestpkg.ResourcePort       `json:"ports"`
	HealthChecks       []HealthCheckAnatomy             `json:"healthChecks"`
	Dependencies       []string                         `json:"dependencies"`
	Runtime            RuntimeAnatomy                   `json:"runtime"`
	Registered         bool                             `json:"registered"`
	Enabled            bool                             `json:"enabled"`
	Required           bool                             `json:"required"`
	ConfigDescription  string                           `json:"configDescription,omitempty"`
	SourcePath         string                           `json:"sourcePath"`
	Fingerprint        string                           `json:"fingerprint"`
}

// HealthCheckAnatomy keeps declared check shape without exposing command
// literals, targets, or authorization headers that may contain sensitive data.
type HealthCheckAnatomy struct {
	Type                string `json:"type"`
	Kind                string `json:"kind,omitempty"`
	TargetDeclared      bool   `json:"targetDeclared"`
	CommandDeclared     bool   `json:"commandDeclared"`
	ExpectedStatusCount int    `json:"expectedStatusCount"`
	IntervalSeconds     int    `json:"intervalSeconds,omitempty"`
	TimeoutSeconds      int    `json:"timeoutSeconds,omitempty"`
}

// RuntimeAnatomy exposes runtime shape, not raw environment, volumes, command
// arguments, or current health.
type RuntimeAnatomy struct {
	ImageDeclared         bool `json:"imageDeclared"`
	ContainerNameDeclared bool `json:"containerNameDeclared"`
	CommandDeclared       bool `json:"commandDeclared"`
	WorkingDirDeclared    bool `json:"workingDirDeclared"`
	VolumeCount           int  `json:"volumeCount"`
	MemoryLimitDeclared   bool `json:"memoryLimitDeclared"`
}

// DiscoverManifestAnatomy returns safe resource declaration projections using
// the canonical catalog and manifest owners. It preserves catalog failures and
// per-manifest errors rather than silently dropping malformed declarations.
func (s *Service) DiscoverManifestAnatomy(opts DiscoverOptions) (scenario.Report[ManifestAnatomy], error) {
	configEntries, err := s.ReadConfigEntries()
	if err != nil {
		return scenario.Report[ManifestAnatomy]{}, err
	}
	names, err := s.ManifestNames()
	if err != nil {
		return scenario.Report[ManifestAnatomy]{}, err
	}
	items := make([]ManifestAnatomy, 0, len(names))
	failures := make([]scenario.Failure, 0)
	for _, slug := range names {
		if _, hidden := opts.DeprecatedNames[slug]; hidden {
			continue
		}
		manifestPath := manifestpkg.DefaultPath(s.Root, slug)
		info, err := os.Lstat(manifestPath)
		if err != nil {
			failures = append(failures, anatomyFailure(slug, manifestPath, "stat_manifest", err))
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			failures = append(failures, anatomyFailure(slug, manifestPath, "validate_manifest_path", errors.New("manifest is not a regular file")))
			continue
		}
		manifest, err := manifestpkg.Load(manifestPath)
		if err != nil {
			failures = append(failures, anatomyFailure(slug, manifestPath, "load_manifest", err))
			continue
		}
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			failures = append(failures, anatomyFailure(slug, manifestPath, "read_manifest", err))
			continue
		}
		relative, err := filepath.Rel(s.Root, manifestPath)
		if err != nil || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			failures = append(failures, anatomyFailure(slug, manifestPath, "resolve_manifest_path", errors.New("manifest path is outside resource catalog root")))
			continue
		}
		digest := sha256.Sum256(raw)
		config, registered := configEntries[slug]
		healthChecks := make([]HealthCheckAnatomy, 0, len(manifest.HealthChecks))
		for _, check := range manifest.HealthChecks {
			healthChecks = append(healthChecks, HealthCheckAnatomy{
				Type: check.Type, Kind: check.Kind,
				TargetDeclared:      strings.TrimSpace(check.Target) != "",
				CommandDeclared:     len(check.Command) > 0,
				ExpectedStatusCount: len(check.ExpectedStatus),
				IntervalSeconds:     check.IntervalSeconds, TimeoutSeconds: check.TimeoutSeconds,
			})
		}
		dependencies := append([]string(nil), manifest.Dependencies...)
		slices.Sort(dependencies)
		items = append(items, ManifestAnatomy{
			ResourceID: slug, ManifestName: manifest.Name,
			IdentityConsistent: manifest.Name == slug,
			DisplayName:        manifest.DisplayName, PlainName: manifest.PlainName,
			Description: manifest.Description, Category: manifest.Category,
			Driver: manifest.Driver, Privilege: string(manifest.Privilege), Bundling: string(manifest.Bundling),
			Requirements: manifest.Requirements, Platforms: manifest.Platforms,
			Ports:        append([]manifestpkg.ResourcePort(nil), manifest.Ports...),
			HealthChecks: healthChecks, Dependencies: dependencies,
			Runtime: RuntimeAnatomy{
				ImageDeclared:         strings.TrimSpace(manifest.Runtime.Image) != "",
				ContainerNameDeclared: strings.TrimSpace(manifest.Runtime.ContainerName) != "",
				CommandDeclared:       len(manifest.Runtime.Command) > 0,
				WorkingDirDeclared:    strings.TrimSpace(manifest.Runtime.WorkingDir) != "",
				VolumeCount:           len(manifest.Runtime.Volumes),
				MemoryLimitDeclared:   strings.TrimSpace(manifest.Runtime.MemoryLimit) != "",
			},
			Registered: registered, Enabled: config.Enabled, Required: config.Required,
			ConfigDescription: config.Description,
			SourcePath:        filepath.ToSlash(relative),
			Fingerprint:       "sha256:" + hex.EncodeToString(digest[:]),
		})
	}
	slices.SortFunc(items, func(a, b ManifestAnatomy) int { return strings.Compare(a.ResourceID, b.ResourceID) })
	return scenario.Report[ManifestAnatomy]{Items: items, Failures: failures}, nil
}

func anatomyFailure(slug, path, stage string, err error) scenario.Failure {
	return scenario.Failure{
		Kind: "resource", Name: slug, Path: path, Stage: stage,
		Error: fmt.Sprintf("%s", err),
	}
}
