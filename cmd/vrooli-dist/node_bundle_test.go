package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func writeNodeBundleFixtureRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	for _, name := range publicbundle.RuntimeDocuments() {
		if name == ".vrooli/repo-contract.json" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func stageNodeBundleFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestNodeBundleReleaseLayoutProducesWindowsCompanionAndRuntimeMetadata(t *testing.T) {
	root := writeNodeBundleFixtureRoot(t)
	outDir := t.TempDir()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	for _, file := range publicbundle.RuntimeFiles(target) {
		body := "synthetic " + file.Asset
		if strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix) {
			body = strings.Repeat("a", 64) + "\n"
		}
		if file.Asset == publicbundle.CLIAssetName(target)+publicbundle.SidecarSuffix {
			body = "tree-fingerprint\n"
		}
		stageNodeBundleFile(t, outDir, file.Asset, body)
	}
	if got := run([]string{
		"--node-bundle", "--root", root, "--out-dir", outDir,
		"--goos", target.OS, "--goarch", target.Arch, "--release-layout",
		"--skip-existing", "--version", "v1.2.3",
	}); got != 0 {
		t.Fatalf("vrooli-dist node bundle exit = %d", got)
	}

	companion := publicbundle.CompanionAssetName(target)
	for _, name := range []string{companion, companion + publicbundle.SidecarSuffix} {
		info, err := os.Stat(filepath.Join(outDir, name))
		if err != nil || info.Size() == 0 {
			t.Fatalf("released companion file %s missing or empty: %v", name, err)
		}
	}
	companionSidecar, err := os.ReadFile(filepath.Join(outDir, companion+publicbundle.SidecarSuffix))
	if err != nil || strings.TrimSpace(string(companionSidecar)) != "tree-fingerprint" {
		t.Fatalf("companion sidecar = %q, %v", companionSidecar, err)
	}

	raw, err := os.ReadFile(filepath.Join(outDir, publicbundle.RuntimeAssetName(target)))
	if err != nil {
		t.Fatal(err)
	}
	var info publicbundle.RuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	if info.SchemaVersion != publicbundle.RuntimeSchema || info.Target != target || info.Version != "v1.2.3" {
		t.Fatalf("runtime metadata = %+v", info)
	}
	if info.Assets[companion].Bytes == 0 || info.Assets[companion+publicbundle.SidecarSuffix].Bytes == 0 {
		t.Fatalf("runtime metadata missing companion selection: %+v", info.Assets)
	}
	files := info.Files()
	foundCompanion := false
	for _, file := range files {
		if file.Asset == companion && file.Name == publicbundle.WindowsCompanion && file.Executable {
			foundCompanion = true
		}
	}
	if !foundCompanion {
		t.Fatalf("runtime metadata files = %+v", files)
	}
	// The metadata is a signed-release input, never its own trust root.
	if _, err := publicbundle.ReadRuntimeInfo(raw, target, "v1.2.3", map[string]string{}); err == nil {
		t.Fatal("runtime metadata authenticated itself without the signed release manifest")
	}
	// This producer writes only release media; signing and checksum approval
	// remain with the release authority.
	for _, name := range []string{"SHA256SUMS", "SHA256SUMS.sig", "release-manifest.json", "release-manifest.sig.json"} {
		if _, err := os.Stat(filepath.Join(outDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("node-bundle producer created publisher-side artifact %s: %v", name, err)
		}
	}
}

func TestNodeBundlePlatformGatesCompanionAndRuntimeMetadata(t *testing.T) {
	t.Run("windows arm64 has no managed companion", func(t *testing.T) {
		root := writeNodeBundleFixtureRoot(t)
		outDir := t.TempDir()
		target := publicbundle.Target{OS: "windows", Arch: "arm64"}
		for _, file := range publicbundle.RuntimeFilesForSchema(publicbundle.RuntimeSchemaV1, target) {
			body := "synthetic " + file.Asset
			if strings.HasSuffix(file.Asset, publicbundle.SidecarSuffix) {
				body = strings.Repeat("a", 64) + "\n"
			}
			if file.Asset == publicbundle.CLIAssetName(target)+publicbundle.SidecarSuffix {
				body = "tree-fingerprint\n"
			}
			stageNodeBundleFile(t, outDir, file.Asset, body)
		}
		if got := run([]string{
			"--node-bundle", "--root", root, "--out-dir", outDir,
			"--goos", target.OS, "--goarch", target.Arch, "--release-layout",
			"--skip-existing", "--version", "v1.2.3",
		}); got != 0 {
			t.Fatalf("windows/arm64 node bundle exit = %d", got)
		}
		if _, err := os.Stat(filepath.Join(outDir, publicbundle.CompanionAssetName(target))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("windows/arm64 release layout built a managed companion: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, publicbundle.RuntimeAssetName(target))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("windows/arm64 wrote managed runtime metadata: %v", err)
		}
	})
	t.Run("installed layout keeps private companion name only", func(t *testing.T) {
		root := writeNodeBundleFixtureRoot(t)
		outDir := t.TempDir()
		target := publicbundle.Target{OS: "windows", Arch: "amd64"}
		cli, bridge, agent := publicbundle.Paths(target, false)
		watchdog, loop, manifest := publicbundle.SupportPaths(target, false)
		for name, body := range map[string]string{
			cli: "cli", cli + publicbundle.SidecarSuffix: "tree-fingerprint\n",
			bridge: "bridge", agent: "agent", watchdog: "watchdog", loop: "loop", manifest: `{"version":1}`,
			publicbundle.WindowsCompanion: "companion",
		} {
			stageNodeBundleFile(t, outDir, name, body)
		}
		if got := run([]string{
			"--node-bundle", "--root", root, "--out-dir", outDir,
			"--goos", target.OS, "--goarch", target.Arch,
			"--skip-existing", "--version", "v1.2.3",
		}); got != 0 {
			t.Fatalf("installed-layout node bundle exit = %d", got)
		}
		if _, err := os.Stat(filepath.Join(outDir, publicbundle.WindowsCompanion)); err != nil {
			t.Fatalf("installed companion missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, publicbundle.CompanionAssetName(target))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("installed layout used release companion asset name: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, publicbundle.RuntimeAssetName(target))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("installed layout wrote managed runtime metadata: %v", err)
		}
	})
}
