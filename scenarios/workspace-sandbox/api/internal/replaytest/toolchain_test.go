package replaytest

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestResolveToolchainPinsAndHashesOwnerFiles(t *testing.T) {
	root := t.TempDir()
	packageRoot := filepath.Join(root, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules")
	esbuildRoot := filepath.Join(packageRoot, "esbuild")
	api := filepath.Join(esbuildRoot, "lib", "main.js")
	binary := filepath.Join(packageRoot, "@esbuild", "linux-x64", "bin", "esbuild")
	for path, body := range map[string]string{filepath.Join(esbuildRoot, "package.json"): `{"version":"0.28.2"}`, api: "module.exports = {}", binary: "trusted compiler binary"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	toolchain, err := ResolveToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	if toolchain.AuxiliaryRoot != root || toolchain.EsbuildAPI != api || toolchain.EsbuildBinary != binary {
		t.Fatalf("toolchain=%+v", toolchain)
	}
	apiHash := sha256.Sum256([]byte("module.exports = {}"))
	binaryHash := sha256.Sum256([]byte("trusted compiler binary"))
	if toolchain.EsbuildAPIHash != hex.EncodeToString(apiHash[:]) || toolchain.EsbuildBinaryHash != hex.EncodeToString(binaryHash[:]) {
		t.Fatalf("unexpected tool hashes: %+v", toolchain)
	}
	if len(toolchain.Fingerprint()) != 64 || toolchain.Fingerprint() == (Toolchain{EsbuildAPIHash: "different", EsbuildBinaryHash: toolchain.EsbuildBinaryHash}).Fingerprint() {
		t.Fatal("runner toolchain fingerprint is malformed or omits the pinned API identity")
	}
	if toolchain.PythonBinaryHash != "" && toolchain.Fingerprint() == (Toolchain{EsbuildAPIHash: toolchain.EsbuildAPIHash, EsbuildBinaryHash: toolchain.EsbuildBinaryHash, PythonBinaryHash: "different"}).Fingerprint() {
		t.Fatal("runner toolchain fingerprint omits the owner-selected Python interpreter identity")
	}
}

func TestResolveToolchainPublishesIndependentOwnerManagedFiles(t *testing.T) {
	projectRoot := t.TempDir()
	managedRoot := filepath.Join(t.TempDir(), "toolchain")
	packageRoot := filepath.Join(projectRoot, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules")
	esbuildRoot := filepath.Join(packageRoot, "esbuild")
	api := filepath.Join(esbuildRoot, "lib", "main.js")
	binary := filepath.Join(packageRoot, "@esbuild", "linux-x64", "bin", "esbuild")
	for path, body := range map[string]string{filepath.Join(esbuildRoot, "package.json"): `{"version":"0.28.2"}`, api: "module.exports = {}", binary: "trusted compiler binary"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	toolchain, err := ResolveToolchain(projectRoot, managedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if toolchain.AuxiliaryRoot != managedRoot || toolchain.EsbuildAPI == api || toolchain.EsbuildBinary == binary {
		t.Fatalf("toolchain was not staged in owner-managed storage: %+v", toolchain)
	}
	for _, path := range []string{toolchain.EsbuildAPI, toolchain.EsbuildBinary} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o222 != 0 {
			t.Fatalf("managed toolchain file %s is not immutable regular file: %v", path, info.Mode())
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink != 1 {
			t.Fatalf("managed toolchain file %s has %d hard links", path, stat.Nlink)
		}
	}
	if toolchain.PythonBinary != "" {
		info, err := os.Lstat(toolchain.PythonBinary)
		if err != nil {
			t.Fatal(err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 || info.Mode().Perm()&0o222 != 0 {
			t.Fatalf("managed Python interpreter is not executable, immutable regular file: %v", info.Mode())
		}
		if err := verifyFileHash(toolchain.PythonBinary, toolchain.PythonBinaryHash); err != nil {
			t.Fatalf("managed Python interpreter hash mismatch: %v", err)
		}
	}
	binaryInfo, err := os.Stat(toolchain.EsbuildBinary)
	if err != nil {
		t.Fatal(err)
	}
	if binaryInfo.Mode().Perm()&0o111 == 0 {
		t.Fatal("managed compiler binary is not executable")
	}
}

func TestResolveToolchainRejectsUnpinnedVersion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules", "esbuild", "package.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":"0.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveToolchain(root); err == nil {
		t.Fatal("un-pinned toolchain was accepted")
	}
}

func TestResolveToolchainKeepsNodeAvailableWhenPythonIsOutsideOwnerRoot(t *testing.T) {
	root := t.TempDir()
	packageRoot := filepath.Join(root, "node_modules", ".pnpm", "esbuild@"+PinnedEsbuildVersion, "node_modules")
	esbuildRoot := filepath.Join(packageRoot, "esbuild")
	api := filepath.Join(esbuildRoot, "lib", "main.js")
	binary := filepath.Join(packageRoot, "@esbuild", "linux-x64", "bin", "esbuild")
	for path, body := range map[string]string{filepath.Join(esbuildRoot, "package.json"): `{"version":"0.28.2"}`, api: "module.exports = {}", binary: "trusted compiler binary"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	foreignPythonDir := t.TempDir()
	foreignPython := filepath.Join(foreignPythonDir, "python3")
	if err := os.WriteFile(foreignPython, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", foreignPythonDir)

	toolchain, err := ResolveToolchain(root)
	if err != nil {
		t.Fatalf("Node toolchain rejected an out-of-root optional Python installation: %v", err)
	}
	if toolchain.EsbuildAPI == "" || toolchain.EsbuildBinary == "" {
		t.Fatalf("Node toolchain unavailable: %+v", toolchain)
	}
	if toolchain.PythonBinary != "" || toolchain.PythonBinaryHash != "" {
		t.Fatalf("out-of-root Python interpreter was accepted: %+v", toolchain)
	}
}
