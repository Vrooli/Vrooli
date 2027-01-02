package validation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	corestorage "github.com/vrooli/api-core/storage"
)

func TestStorageCorrespondenceRejectsRepoRelativeScenarioPath(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json")
	owner := &corestorage.OwnerManifest{Kind: corestorage.OwnerScenario, ID: "demo", ManifestPath: manifest, StorageEntries: []corestorage.StorageEntry{{Name: "data", Class: corestorage.ClassData, Path: corestorage.PortablePath{Value: "data"}}}}
	findings, err := (&storageCorrespondence{}).Analyze(context.Background(), AnalyzerContext{RepoRoot: root, Platform: corestorage.PlatformLinux, Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "STORAGE_PATH_DIVERGENT" || findings[0].Severity != SeverityError {
		t.Fatalf("findings = %#v, want one hard divergence", findings)
	}
}

func TestStorageCoverageRejectsBytesOutsideDeclaredClassSubpath(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "runtime")
	t.Setenv("VROOLI_DATA_ROOT", dataRoot)
	owner := &corestorage.OwnerManifest{Kind: corestorage.OwnerScenario, ID: "demo", ManifestPath: filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), StorageEntries: []corestorage.StorageEntry{{Name: "records", Class: corestorage.ClassData, Subpath: "records"}}}
	declared := filepath.Join(dataRoot, "vrooli", "demo", "records", "ok")
	outside := filepath.Join(dataRoot, "vrooli", "demo", "unlisted", "payload")
	for path, value := range map[string]string{declared: "ok", outside: "unlisted"} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	findings, err := (&storageCoverage{}).Analyze(context.Background(), AnalyzerContext{RepoRoot: root, Platform: corestorage.PlatformLinux, Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "STORAGE_PATH_UNCOVERED" || findings[0].Severity != SeverityError {
		t.Fatalf("findings = %#v, want one hard coverage finding", findings)
	}
}

func TestStorageCoverageAccountsForLegacyResourceDataRootWithoutChangingPrimaryClass(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	root := t.TempDir()
	owner := &corestorage.OwnerManifest{
		Kind:         corestorage.OwnerResource,
		ID:           "model-forge",
		ManifestPath: filepath.Join(root, "resources", "model-forge", "resource.json"),
		StorageEntries: []corestorage.StorageEntry{{
			Name: "assignments", Kind: "dir", Class: corestorage.ClassState, Subpath: "assignments",
		}},
	}
	legacyPath := filepath.Join(home, ".local", "share", "vrooli", "resources", "model-forge", "assignments", "job.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte("legacy owner state"), 0o644); err != nil {
		t.Fatal(err)
	}

	findings, err := (&storageCoverage{}).Analyze(context.Background(), AnalyzerContext{RepoRoot: root, Platform: corestorage.PlatformLinux, Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v, want legacy data-root bytes measured under the matching entry", findings)
	}
	primary, err := corestorage.ResolveOwnerStoragePath(root, *owner, owner.StorageEntries[0], corestorage.PlatformLinux, corestorage.PlatformSeams{})
	if err != nil {
		t.Fatal(err)
	}
	wantPrimary := filepath.Join(home, ".local", "state", "vrooli", "resources", "model-forge", "assignments")
	if primary != wantPrimary {
		t.Fatalf("primary = %q, want state class path %q", primary, wantPrimary)
	}
}

func TestStorageCoverageAuditsEmptyOwnerAcrossSiblingClassRoots(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "runtime")
	t.Setenv("VROOLI_DATA_ROOT", dataRoot)
	owner := &corestorage.OwnerManifest{Kind: corestorage.OwnerScenario, ID: "empty-owner", ManifestPath: filepath.Join(root, "scenarios", "empty-owner", ".vrooli", "service.json")}
	path := filepath.Join(dataRoot, "vrooli", "empty-owner", "data", "orphan.bin")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("unlisted"), 0o644); err != nil {
		t.Fatal(err)
	}
	findings, err := (&storageCoverage{}).Analyze(context.Background(), AnalyzerContext{RepoRoot: root, Platform: corestorage.PlatformLinux, Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "STORAGE_PATH_UNCOVERED" {
		t.Fatalf("findings = %#v, want an uncovered finding for an empty owner", findings)
	}
}

func TestStorageCoverageSkipsLargeDeclaredDirectory(t *testing.T) {
	root := t.TempDir()
	dataRoot := filepath.Join(root, "runtime")
	t.Setenv("VROOLI_DATA_ROOT", dataRoot)
	owner := &corestorage.OwnerManifest{
		Kind:         corestorage.OwnerScenario,
		ID:           "large-owner",
		ManifestPath: filepath.Join(root, "scenarios", "large-owner", ".vrooli", "service.json"),
		StorageEntries: []corestorage.StorageEntry{{
			Name: "runs", Class: corestorage.ClassData, Subpath: "runs", Kind: "dir",
		}},
	}
	runs := filepath.Join(dataRoot, "vrooli", "large-owner", "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxWalkEntries+1; i++ {
		path := filepath.Join(runs, fmt.Sprintf("run-%05d.json", i))
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	findings, err := (&storageCoverage{}).Analyze(context.Background(), AnalyzerContext{RepoRoot: root, Platform: corestorage.PlatformLinux, Owner: owner})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %#v, want declared directory skipped without exhausting scan cap", findings)
	}
}
