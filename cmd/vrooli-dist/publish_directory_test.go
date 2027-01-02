package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishReleaseDirectoryMovesVerifiedSource(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "stage")
	destination := filepath.Join(parent, "release")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "asset.txt"), []byte("payload\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sourceInfo, err := os.Lstat(source)
	if err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--publish-directory", source, destination}); got != 0 {
		t.Fatalf("publish exit = %d", got)
	}
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Fatalf("source still exists: %v", err)
	}
	destinationInfo, err := os.Lstat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(sourceInfo, destinationInfo) {
		t.Fatal("published directory is not the staged directory")
	}
	raw, err := os.ReadFile(filepath.Join(destination, "asset.txt"))
	if err != nil || string(raw) != "payload\n" {
		t.Fatalf("published asset = %q, %v", raw, err)
	}
}

func TestPublishReleaseDirectoryRefusesExistingDestination(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "stage")
	destination := filepath.Join(parent, "release")
	for _, path := range []string{source, destination} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "asset.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "keep.txt"), []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--publish-directory", source, destination}); got == 0 {
		t.Fatal("publish unexpectedly replaced existing destination")
	}
	raw, err := os.ReadFile(filepath.Join(destination, "keep.txt"))
	if err != nil || string(raw) != "existing\n" {
		t.Fatalf("existing destination changed: %q, %v", raw, err)
	}
	if got := sortedDirNames(t, destination); len(got) != 1 || got[0] != "keep.txt" {
		t.Fatalf("destination inventory = %v", got)
	}
	if raw, err := os.ReadFile(filepath.Join(source, "asset.txt")); err != nil || string(raw) != "staged\n" {
		t.Fatalf("source changed on collision: %q, %v", raw, err)
	}
}

func TestPublishDirectoryNoReplaceKernelRejectsCollision(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "stage")
	destination := filepath.Join(parent, "release")
	for _, path := range []string{source, destination} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "asset.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "keep.txt"), []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publishDirectoryNoReplace(source, destination); err == nil {
		t.Fatal("kernel exclusive move replaced an existing directory")
	}
	if raw, err := os.ReadFile(filepath.Join(destination, "keep.txt")); err != nil || string(raw) != "existing\n" {
		t.Fatalf("existing destination changed: %q, %v", raw, err)
	}
	if raw, err := os.ReadFile(filepath.Join(source, "asset.txt")); err != nil || string(raw) != "staged\n" {
		t.Fatalf("source changed on kernel collision: %q, %v", raw, err)
	}
}

func TestPublishReleaseDirectoryRejectsUnsafeInputsWithoutNoop(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "stage")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "asset.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "stage-link")
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"same-path":      {source, source},
		"missing-source": {filepath.Join(parent, "missing"), filepath.Join(parent, "dest")},
		"linked-source":  {link, filepath.Join(parent, "dest")},
		"relative":       {filepath.Base(source), filepath.Join(parent, "dest")},
	} {
		t.Run(name, func(t *testing.T) {
			if got := run([]string{"--publish-directory", args[0], args[1]}); got == 0 {
				t.Fatalf("publish accepted %v", args)
			}
			if _, err := os.Stat(filepath.Join(source, "asset.txt")); err != nil {
				t.Fatalf("rejected publish changed source: %v", err)
			}
		})
	}
	if got := run([]string{"--publish-directory", source}); got != invalidInvocationExitCode {
		t.Fatalf("publish with missing destination exit = %d", got)
	}
}

func sortedDirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestStageReleaseNodeBundleCopiesExactPayload(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "scratch")
	outDir := filepath.Join(parent, "payload")
	for _, path := range []string{source, outDir} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	expected := releaseNodeBundleAssets()
	for name := range expected {
		body := "payload " + name + "\n"
		if strings.HasSuffix(name, ".fp") {
			body = strings.Repeat("a", 64) + "\n"
		}
		if err := os.WriteFile(filepath.Join(source, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lock := ".vrooli-bundle-" + strings.Repeat("b", 64) + ".lock"
	if err := os.WriteFile(filepath.Join(source, lock), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	buildReceipt := "vrooli_linux_amd64.build.json"
	if err := os.WriteFile(filepath.Join(source, buildReceipt), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--stage-release-node-bundle", "--source", source, "--out-dir", outDir}); got != 0 {
		t.Fatalf("stage exit = %d", got)
	}
	staged := sortedDirNames(t, outDir)
	if len(staged) != len(expected) {
		t.Fatalf("staged %d assets, want %d", len(staged), len(expected))
	}
	for _, name := range []string{
		"vrooli_linux_amd64", "vrooli_linux_amd64.fp",
		"vrooli-autoheal-loop_linux_amd64.freshness.json",
		"vrooli_windows_amd64.exe.fp", "device-control-companion_windows_amd64.exe",
		"vrooli-runtime-windows-amd64-v1.json",
	} {
		if !expected[name] {
			t.Fatalf("expected payload contract missing %s", name)
		}
		if _, err := os.Stat(filepath.Join(outDir, name)); err != nil {
			t.Fatalf("staged payload missing %s: %v", name, err)
		}
	}
	for _, name := range []string{lock, buildReceipt} {
		if _, err := os.Stat(filepath.Join(outDir, name)); !os.IsNotExist(err) {
			t.Fatalf("private scratch file %s leaked into payload: %v", name, err)
		}
	}
}

func TestStageReleaseNodeBundleRefusesUnauthorizedScratchEntry(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "scratch")
	outDir := filepath.Join(parent, "payload")
	for _, path := range []string{source, outDir} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name := range releaseNodeBundleAssets() {
		if err := os.WriteFile(filepath.Join(source, name), []byte("asset\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "unexpected.txt"), []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--stage-release-node-bundle", "--source", source, "--out-dir", outDir}); got == 0 {
		t.Fatal("stager accepted unauthorized scratch entry")
	}
	if got := sortedDirNames(t, outDir); len(got) != 0 {
		t.Fatalf("failed staging partially copied payload: %v", got)
	}
	if err := os.Remove(filepath.Join(source, "unexpected.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(source, "vrooli_linux_amd64")); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"--stage-release-node-bundle", "--source", source, "--out-dir", outDir}); got == 0 {
		t.Fatal("stager accepted incomplete scratch bundle")
	}
}
