package candidateartifact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"scenario-to-desktop-api/artifactcustody"
)

func deriveBuildIdentity(scenarioRoot, signerRef string, source ReleaseMetadata) (artifactcustody.BuildIdentity, error) {
	uiRoot := filepath.Join(scenarioRoot, "ui")
	electronRoot := filepath.Join(scenarioRoot, "platforms", "electron")
	uiPackage, err := readJSONMap(filepath.Join(uiRoot, "package.json"))
	if err != nil {
		return artifactcustody.BuildIdentity{}, err
	}
	electronPackage, err := readJSONMap(filepath.Join(electronRoot, "package.json"))
	if err != nil {
		return artifactcustody.BuildIdentity{}, err
	}
	uiManager, _ := uiPackage["packageManager"].(string)
	if !strings.HasPrefix(uiManager, "pnpm@10.34.9+") {
		return artifactcustody.BuildIdentity{}, fmt.Errorf("source UI package manager is not pinned pnpm 10.34.9")
	}
	dev, _ := electronPackage["devDependencies"].(map[string]any)
	electronVersion, _ := dev["electron"].(string)
	electronBuilderVersion, _ := dev["electron-builder"].(string)
	engines, _ := electronPackage["engines"].(map[string]any)
	nodeConstraint, _ := engines["node"].(string)
	if electronVersion == "" || electronBuilderVersion == "" || nodeConstraint == "" || signerRef == "" {
		return artifactcustody.BuildIdentity{}, fmt.Errorf("source Electron build metadata or expected signer is incomplete")
	}
	paths := []string{"ui/pnpm-lock.yaml", "platforms/electron/package-lock.json"}
	lockDigest, lockHashes, err := digestSourceFiles(scenarioRoot, paths)
	if err != nil {
		return artifactcustody.BuildIdentity{}, err
	}
	manifestPaths := []string{"ui/package.json", "platforms/electron/package.json"}
	_, manifestHashes, err := digestSourceFiles(scenarioRoot, manifestPaths)
	if err != nil {
		return artifactcustody.BuildIdentity{}, err
	}
	inputs := map[string]string{
		"source.release_digest":            source.ReleaseDigest,
		"source.commit":                    source.SourceCommit,
		"source.bundle_sha256":             source.BundleSHA256,
		"ui.package_manager":               uiManager,
		"ui.pnpm_lock_sha256":              lockHashes["ui/pnpm-lock.yaml"],
		"ui.package_manifest_sha256":       manifestHashes["ui/package.json"],
		"electron.package_lock_sha256":     lockHashes["platforms/electron/package-lock.json"],
		"electron.package_manifest_sha256": manifestHashes["platforms/electron/package.json"],
		"electron.version":                 electronVersion,
		"electron_builder.version":         electronBuilderVersion,
		"node.constraint":                  nodeConstraint,
		"linux_signer_ref":                 signerRef,
	}
	return artifactcustody.BuildIdentity{DependencyLockDigest: lockDigest, BuildInputs: inputs}, nil
}

func readJSONMap(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read pinned build manifest %s: %w", path, err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("decode pinned build manifest %s: %w", path, err)
	}
	return value, nil
}

func digestSourceFiles(root string, paths []string) (string, map[string]string, error) {
	sort.Strings(paths)
	h := sha256.New()
	observed := make(map[string]string, len(paths))
	for _, rel := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", nil, fmt.Errorf("read pinned build input %s: %w", rel, err)
		}
		sum := sha256.Sum256(data)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		observed[rel] = digest
		fmt.Fprintf(h, "%s\t%s\n", rel, digest)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), observed, nil
}
