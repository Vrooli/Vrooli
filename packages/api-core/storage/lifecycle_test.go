package storage

import (
	"os"
	"path/filepath"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func lifecycleTestOwner(root string) OwnerManifest {
	return OwnerManifest{
		Kind:         OwnerScenario,
		ID:           "demo",
		ManifestPath: filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"),
	}
}

func TestResolveOwnerStorageLocationsAddsTheLifecycleDataDirForClassData(t *testing.T) {
	t.Setenv("SCENARIO_DATA_DIR", "")
	root := t.TempDir()
	seams := PlatformSeams{UserHomeDir: func() (string, error) { return filepath.Join(root, "home"), nil }}
	entry := StorageEntry{Name: "database", Kind: "file", Class: ClassData, Subpath: "demo.db"}

	locations, err := ResolveOwnerStorageLocations(root, lifecycleTestOwner(root), entry, HostPlatform(), seams)
	if err != nil {
		t.Fatalf("locations: %v", err)
	}
	primary, err := ResolveOwnerStoragePath(root, lifecycleTestOwner(root), entry, HostPlatform(), seams)
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	want := filepath.Join(root, "scenarios", "demo", "data", "demo.db")
	if len(locations) != 2 || locations[0] != primary || locations[1] != want {
		t.Fatalf("locations = %#v, want [%s %s]", locations, primary, want)
	}
}

// TestResolveOwnerStorageLocationsKeepsOtherEntriesSingle proves the extra
// location is scoped to scenario class data: every other shape keeps exactly
// the one path pruners already act on.
func TestResolveOwnerStorageLocationsKeepsOtherEntriesSingle(t *testing.T) {
	t.Setenv("SCENARIO_DATA_DIR", "")
	root := t.TempDir()
	seams := PlatformSeams{UserHomeDir: func() (string, error) { return filepath.Join(root, "home"), nil }}
	other := HostPlatform()
	for _, candidate := range []Platform{PlatformLinux, PlatformMacOS, PlatformWindows} {
		if candidate != HostPlatform() {
			other = candidate
			break
		}
	}
	cases := []struct {
		name     string
		owner    OwnerManifest
		entry    StorageEntry
		platform Platform
	}{
		{"cache class", lifecycleTestOwner(root), StorageEntry{Name: "cache", Kind: "dir", Class: ClassCache}, HostPlatform()},
		{"state class", lifecycleTestOwner(root), StorageEntry{Name: "state", Kind: "dir", Class: ClassState}, HostPlatform()},
		{"pinned path", lifecycleTestOwner(root), StorageEntry{Name: "pinned", Kind: "dir", Path: PortablePath{Value: "data/pinned"}}, HostPlatform()},
		{"resource owner", OwnerManifest{Kind: OwnerResource, ID: "demo", ManifestPath: filepath.Join(root, "resources", "demo", "resource.json")}, StorageEntry{Name: "data", Kind: "dir", Class: ClassData}, HostPlatform()},
		{"foreign platform", lifecycleTestOwner(root), StorageEntry{Name: "data", Kind: "dir", Class: ClassData}, other},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.platform == HostPlatform() && tc.name == "foreign platform" {
				t.Skip("no foreign platform on this host")
			}
			locations, err := ResolveOwnerStorageLocations(root, tc.owner, tc.entry, tc.platform, seams)
			if err != nil {
				t.Fatalf("locations: %v", err)
			}
			if len(locations) != 1 {
				t.Fatalf("locations = %#v, want only the primary path", locations)
			}
		})
	}
}

func TestResolveOwnerStorageLocationsIncludesLegacyResourceDataRootForMeasurement(t *testing.T) {
	root := t.TempDir()
	owner := OwnerManifest{
		Kind:         OwnerResource,
		ID:           "model-forge",
		ManifestPath: filepath.Join(root, "resources", "model-forge", "resource.json"),
	}
	entry := StorageEntry{Name: "assignments", Kind: "dir", Class: ClassState, Subpath: "assignments"}
	seams := PlatformSeams{UserHomeDir: func() (string, error) { return filepath.Join(root, "home"), nil }}

	locations, err := ResolveOwnerStorageLocations(root, owner, entry, HostPlatform(), seams)
	if err != nil {
		t.Fatalf("locations: %v", err)
	}
	primary, err := ResolveOwnerStoragePath(root, owner, entry, HostPlatform(), seams)
	if err != nil {
		t.Fatalf("primary: %v", err)
	}
	legacy, err := ResolveOwnerStoragePath(root, owner, StorageEntry{Name: entry.Name, Kind: entry.Kind, Class: ClassData, Subpath: entry.Subpath}, HostPlatform(), seams)
	if err != nil {
		t.Fatalf("legacy: %v", err)
	}
	if len(locations) != 2 || locations[0] != primary || locations[1] != legacy {
		t.Fatalf("locations = %#v, want primary %s and legacy measurement path %s", locations, primary, legacy)
	}
}

// TestResolveOwnerStorageLocationsNeverChangesThePrimaryPath pins the safety
// property: the first location is exactly what every pruner already targets.
func TestResolveOwnerStorageLocationsNeverChangesThePrimaryPath(t *testing.T) {
	t.Setenv("SCENARIO_DATA_DIR", "")
	root := t.TempDir()
	seams := PlatformSeams{UserHomeDir: func() (string, error) { return filepath.Join(root, "home"), nil }}
	for _, entry := range []StorageEntry{
		{Name: "data", Kind: "dir", Class: ClassData},
		{Name: "wal", Kind: "file", Class: ClassData, Subpath: "demo.db-wal", Regenerable: true},
	} {
		primary, err := ResolveOwnerStoragePath(root, lifecycleTestOwner(root), entry, HostPlatform(), seams)
		if err != nil {
			t.Fatalf("primary: %v", err)
		}
		locations, err := ResolveOwnerStorageLocations(root, lifecycleTestOwner(root), entry, HostPlatform(), seams)
		if err != nil || locations[0] != primary {
			t.Fatalf("%s: locations[0] = %v (err %v), want primary %s", entry.Name, locations, err, primary)
		}
	}
}

// Data in a release folder would be left behind by the next release.
func TestLifecycleDataDirIsNeverInARelease(t *testing.T) {
	home, checkout, packaged := t.TempDir(), t.TempDir(), t.TempDir()
	marker := filepath.Join(packaged, filepath.FromSlash(repocontract.AppPackageMarker))
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home, ".vrooli", "data", "vrooli", "demo")
	inCheckout := filepath.Join(checkout, "scenarios", "demo")
	for dir, want := range map[string]string{
		inCheckout: filepath.Join(inCheckout, "data"),
		packaged:   outside,
		filepath.Join(repocontract.SourceRootInCache(home, "one"), "scenarios", "demo"): outside,
		filepath.Join(repocontract.SourceRootInCache(home, "two"), "scenarios", "demo"): outside,
	} {
		if got, err := LifecycleDataDir(home, dir, "demo"); err != nil || got != want {
			t.Errorf("data of %s = %q, %v; want %q", dir, got, err, want)
		}
	}
}

func TestAppDataDirLeavesAReleaseButNotACheckout(t *testing.T) {
	folder, outside := t.TempDir(), t.TempDir()
	for _, test := range []struct{ name, running, assigned, want string }{
		{"checkout", "demo", filepath.Join(folder, "data"), "own place"},
		{"release", "demo", outside, outside},
		{"another app's environment", "other", outside, "own place"},
		{"started by hand", "", "", "own place"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("VROOLI_SCENARIO_DIR", folder)
			t.Setenv("SCENARIO_NAME", test.running)
			t.Setenv("VROOLI_SCENARIO", test.running)
			t.Setenv("SCENARIO_DATA_DIR", test.assigned)
			if got := AppDataDir("demo", "own place"); got != test.want {
				t.Errorf("AppDataDir = %q, want %q", got, test.want)
			}
		})
	}
}
