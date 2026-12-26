package deployments

import (
	"crypto/sha256"
	"deployment-manager/internal/releasefiles"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"deployment-manager/build"
	"deployment-manager/bundles"
)

// populateAssetMetadata fills in missing SHA256 and size metadata for assets that exist on disk.
func populateAssetMetadata(manifest *bundles.Manifest, scenarioDir string) error {
	if manifest == nil {
		return fmt.Errorf("manifest is nil")
	}

	var firstErr error
	if err := expandUIAssets(manifest, scenarioDir); err != nil {
		firstErr = err
	}
	for si := range manifest.Services {
		svc := &manifest.Services[si]

		// Ensure API services allow loopback origin in the bundled desktop.
		if strings.Contains(strings.ToLower(svc.ID), "-api") {
			if svc.Env == nil {
				svc.Env = make(map[string]string)
			}
			if _, ok := svc.Env["CORS_ALLOWED_ORIGINS"]; !ok {
				svc.Env["CORS_ALLOWED_ORIGINS"] = "*"
			}
			if _, ok := svc.Env["UI_PORT"]; !ok {
				svc.Env["UI_PORT"] = "${ui.ui}"
			}
		}

		for ai := range svc.Assets {
			asset := &svc.Assets[ai]
			if asset == nil || asset.Path == "" {
				continue
			}
			if asset.SHA256 != "" && asset.SHA256 != "pending" {
				continue
			}

			assetPath := asset.Path
			if !filepath.IsAbs(assetPath) {
				assetPath = filepath.Join(scenarioDir, assetPath)
			}

			info, err := os.Stat(assetPath)
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("stat asset %s: %w", assetPath, err)
				}
				continue
			}

			hash, err := hashFileSHA256(assetPath)
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("hash asset %s: %w", assetPath, err)
				}
				continue
			}

			asset.SHA256 = hash
			asset.SizeBytes = info.Size()
		}
	}

	return firstErr
}

func hashFileSHA256(path string) (string, error) {
	f, err := releasefiles.Open(filepath.Dir(path), path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// expandUIAssets ensures ui-bundle services enumerate all built assets under ui/dist.
func expandUIAssets(manifest *bundles.Manifest, scenarioDir string) error {
	if manifest == nil {
		return nil
	}
	var firstErr error
	for si := range manifest.Services {
		svc := &manifest.Services[si]
		if !strings.EqualFold(svc.Type, "ui-bundle") {
			continue
		}

		uiRoot := filepath.Join(scenarioDir, "ui", "dist")
		entries, err := os.ReadDir(uiRoot)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("read ui dist: %w", err)
			}
			continue
		}

		var assets []bundles.Asset
		for _, entry := range entries {
			err := filepath.WalkDir(filepath.Join(uiRoot, entry.Name()), func(path string, d os.DirEntry, werr error) error {
				if werr != nil {
					return werr
				}
				if d.IsDir() {
					return nil
				}
				rel, relErr := filepath.Rel(scenarioDir, path)
				if relErr != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("relativize ui asset %s: %w", path, relErr)
					}
					return nil
				}
				info, statErr := os.Stat(path)
				if statErr != nil {
					if firstErr == nil {
						firstErr = fmt.Errorf("stat ui asset %s: %w", path, statErr)
					}
					return nil
				}
				hash, herr := hashFileSHA256(path)
				if herr != nil {
					if firstErr == nil {
						firstErr = herr
					}
					return nil
				}
				assets = append(assets, bundles.Asset{
					Path:      filepath.ToSlash(rel),
					SHA256:    hash,
					SizeBytes: info.Size(),
				})
				return nil
			})
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}

		if len(assets) > 0 {
			svc.Assets = assets
		}
	}
	return firstErr
}

// pruneNonCrossPlatformCLIs removes CLI services that are not cross-platform.
func pruneNonCrossPlatformCLIs(manifest *bundles.Manifest, scenarioDir string) ([]string, error) {
	if manifest == nil {
		return nil, nil
	}

	var kept []bundles.ServiceEntry
	var pruned []string

	for _, svc := range manifest.Services {
		if !isCLIService(svc) {
			kept = append(kept, svc)
			continue
		}
		if isCrossPlatformCLIBuild(svc, scenarioDir) {
			kept = append(kept, svc)
			continue
		}
		pruned = append(pruned, svc.ID)
	}

	manifest.Services = kept
	return pruned, nil
}

func isCLIService(svc bundles.ServiceEntry) bool {
	id := strings.ToLower(svc.ID)
	if strings.Contains(id, "cli") {
		return true
	}
	if svc.Build != nil {
		base := strings.ToLower(filepath.Base(svc.Build.SourceDir))
		if base == "cli" {
			return true
		}
	}
	return false
}

func isCrossPlatformCLIBuild(svc bundles.ServiceEntry, scenarioDir string) bool {
	if svc.Build == nil {
		return false
	}

	switch svc.Build.Type {
	case "go":
		sourceDir := filepath.Join(scenarioDir, svc.Build.SourceDir)
		matches, _ := filepath.Glob(filepath.Join(sourceDir, "*.go"))
		return len(matches) > 0
	case "rust":
		sourceDir := filepath.Join(scenarioDir, svc.Build.SourceDir)
		if _, err := os.Stat(filepath.Join(sourceDir, "Cargo.toml")); err == nil {
			return true
		}
		matches, _ := filepath.Glob(filepath.Join(sourceDir, "*.rs"))
		return len(matches) > 0
	default:
		return false
	}
}

// updateManifestBinaryPaths updates manifest service binaries to point to actual build outputs.
func updateManifestBinaryPaths(manifest *bundles.Manifest, results []build.BuildResult, scenarioDir, manifestDir string) {
	platformPaths := make(map[string]string)
	for _, r := range results {
		if r.Success && r.OutputPath != "" {
			relPath, err := filepath.Rel(manifestDir, r.OutputPath)
			if err != nil {
				relPath = r.OutputPath
				if strings.HasPrefix(r.OutputPath, scenarioDir) {
					relPath = strings.TrimPrefix(r.OutputPath, scenarioDir)
					relPath = strings.TrimPrefix(relPath, string(filepath.Separator))
				}
			}
			relPath = filepath.ToSlash(relPath)
			platformPaths[r.Platform] = relPath
		}
	}

	for i := range manifest.Services {
		svc := &manifest.Services[i]
		if svc.Build == nil {
			continue
		}

		for platform := range svc.Binaries {
			if newPath, ok := platformPaths[platform]; ok {
				svc.Binaries[platform] = bundles.ServiceBinary{
					Path: newPath,
					Args: svc.Binaries[platform].Args,
					Env:  svc.Binaries[platform].Env,
					Cwd:  svc.Binaries[platform].Cwd,
				}
			}
		}

		if newPath, ok := platformPaths["darwin-arm64"]; ok {
			svc.Binaries["darwin-arm64"] = bundles.ServiceBinary{Path: newPath}
		}
		if newPath, ok := platformPaths["linux-arm64"]; ok {
			svc.Binaries["linux-arm64"] = bundles.ServiceBinary{Path: newPath}
		}

		svc.Build = nil
	}
}
