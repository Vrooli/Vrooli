package bundles

import (
	"bytes"
	"crypto/sha256"
	"deployment-manager/internal/releasefiles"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// resolveScenarioRoot returns the absolute scenario directory.
func resolveScenarioRoot(scenario string) string {
	scenario = strings.TrimSpace(scenario)
	if scenario == "" {
		return ""
	}
	root := resolveRepoRoot()
	if root == "" {
		return ""
	}
	resolved, err := repocontract.ResolveScenarioPath(root, scenario)
	if err != nil {
		return ""
	}
	return resolved
}

func resolveRepoRoot() string {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return ""
	}
	return root
}

// populateAssetMetadata fills in missing/pending asset hashes and sizes using files on disk.
func populateAssetMetadata(manifest *Manifest, scenarioRoot string) error {
	if manifest == nil {
		return fmt.Errorf("populate asset metadata: manifest is nil")
	}
	if strings.TrimSpace(scenarioRoot) == "" {
		return fmt.Errorf("populate asset metadata: scenario root is required")
	}
	if err := ExpandUIAssets(manifest, scenarioRoot); err != nil {
		return fmt.Errorf("expand UI assets: %w", err)
	}

	for svcIdx, svc := range manifest.Services {
		for assetIdx, asset := range svc.Assets {
			if asset.SHA256 != "" && asset.SHA256 != "pending" && (asset.SizeBytes > 0 || svc.Type == "ui-bundle") {
				continue
			}
			abs := filepath.Join(scenarioRoot, filepath.FromSlash(asset.Path))
			info, err := os.Stat(abs)
			if err != nil {
				return fmt.Errorf("stat asset %q: %w", asset.Path, err)
			}
			if info.IsDir() {
				return fmt.Errorf("asset %q is a directory", asset.Path)
			}
			hash, size, hErr := hashFileAt(scenarioRoot, abs)
			if hErr != nil {
				return fmt.Errorf("hash asset %q: %w", asset.Path, hErr)
			}
			manifest.Services[svcIdx].Assets[assetIdx].SHA256 = hash
			manifest.Services[svcIdx].Assets[assetIdx].SizeBytes = size
		}
	}
	return nil
}

func hashFileAt(root, path string) (string, int64, error) {
	f, err := releasefiles.Open(root, path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func stageBundleArtifacts(manifest *Manifest, scenarioRoot, outputDir string) (stageBundleResult, error) {
	if manifest == nil {
		return stageBundleResult{}, fmt.Errorf("manifest is nil")
	}
	if strings.TrimSpace(outputDir) == "" {
		return stageBundleResult{}, fmt.Errorf("output_dir is required for bundle staging")
	}

	absOutput, err := filepath.Abs(outputDir)
	if err != nil {
		return stageBundleResult{}, fmt.Errorf("resolve output_dir: %w", err)
	}
	if err := os.MkdirAll(absOutput, 0o700); err != nil {
		return stageBundleResult{}, fmt.Errorf("create output_dir: %w", err)
	}

	source, err := os.OpenRoot(scenarioRoot)
	if err != nil {
		return stageBundleResult{}, err
	}
	defer source.Close()
	output, err := os.OpenRoot(absOutput)
	if err != nil {
		return stageBundleResult{}, err
	}
	defer output.Close()
	var missing []string
	seen := make(map[string]bool)

	copyEntry := func(relPath string, isBinary bool) error {
		cleanRel, err := sanitizeRelPath(relPath)
		if err != nil {
			return err
		}
		if seen[cleanRel] {
			return nil
		}
		seen[cleanRel] = true
		info, err := source.Stat(cleanRel)
		if err != nil {
			missing = append(missing, cleanRel)
			return nil
		}

		if info.IsDir() {
			if isBinary {
				return fmt.Errorf("binary path is a directory: %s", cleanRel)
			}
			return copyTree(source, output, cleanRel)
		}
		return stageFile(source, output, cleanRel)
	}

	for _, svc := range manifest.Services {
		for _, bin := range svc.Binaries {
			if bin.Path == "" {
				continue
			}
			if err := copyEntry(bin.Path, true); err != nil {
				return stageBundleResult{}, err
			}
		}
		for _, asset := range svc.Assets {
			if asset.Path == "" {
				continue
			}
			if err := copyEntry(asset.Path, false); err != nil {
				return stageBundleResult{}, err
			}
		}
	}

	manifestPath := filepath.Join(absOutput, "bundle.json")
	payload, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return stageBundleResult{}, fmt.Errorf("serialize manifest: %w", err)
	}
	if err := releasefiles.Install(output, "bundle.json", bytes.NewReader(payload), false); err != nil {
		return stageBundleResult{}, fmt.Errorf("write bundle.json: %w", err)
	}

	return stageBundleResult{
		ManifestPath: manifestPath,
		Missing:      missing,
	}, nil
}

func sanitizeRelPath(relPath string) (string, error) {
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("path must be relative: %s", relPath)
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if clean == "." || clean == "" {
		return "", fmt.Errorf("invalid path: %s", relPath)
	}
	if strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("path escapes root: %s", relPath)
	}
	return clean, nil
}

func copyTree(src, dst *os.Root, name string) error {
	return fs.WalkDir(src.FS(), filepath.ToSlash(name), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return dst.MkdirAll(filepath.FromSlash(path), 0700)
		}
		return stageFile(src, dst, filepath.FromSlash(path))
	})
}
func stageFile(src, dst *os.Root, name string) error {
	f, err := releasefiles.Regular(src, name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return releasefiles.Install(dst, name, f, info.Mode()&0100 != 0)
}
