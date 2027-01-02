package storage

import (
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// checkoutDataDirName is where an app in a checkout keeps its data, relative to
// its own folder. A release may ship files under the same name.
const checkoutDataDirName = "data"

// LifecycleDataDir returns the directory the lifecycle assigns a live instance
// as SCENARIO_DATA_DIR. internal/ports injects it, SQLitePath honours it for
// the launched instance, and storage measurement reads it through
// ResolveOwnerStorageLocations. One rule keeps the three from drifting apart.
//
// An app in a checkout keeps its data in its own folder. An app in a release,
// its own or Vrooli's, gets its data class root: the next release is another
// folder, and data in the old one would be left behind.
func LifecycleDataDir(home, scenarioDir, app string) (string, error) {
	if !repocontract.IsAppPackage(scenarioDir) && !repocontract.InReleaseSource(home, scenarioDir) {
		return filepath.Join(scenarioDir, checkoutDataDirName), nil
	}
	return releasedAppDataDir(home, app)
}

// AppDataDir is where the running app keeps files of its own: the directory the
// lifecycle assigned to it, or inFolder when it was not started by the lifecycle
// or runs from a checkout. inFolder is for apps that chose their own place
// inside a checkout; in a release that place would be gone after an update.
func AppDataDir(app, inFolder string) string {
	assigned := lifecycleDataDir(app, os.Getenv)
	folder := strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_DIR"))
	if assigned == "" || folder == "" {
		return inFolder
	}
	if inside, err := filepath.Rel(folder, assigned); err == nil && filepath.IsLocal(inside) {
		return inFolder
	}
	return assigned
}

// ReleaseFolderDataDir is where an app of an earlier release kept its data,
// inside the release. Only the step that carries it out reads this.
func ReleaseFolderDataDir(releaseRoot, app string) string {
	return filepath.Join(releaseRoot, "scenarios", app, checkoutDataDirName)
}

func releasedAppDataDir(home, app string) (string, error) {
	resolver, err := NewResolver(ResolverConfig{UserHomeDir: func() (string, error) { return home, nil }})
	if err != nil {
		return "", err
	}
	return resolver.Path(Options{ScenarioID: app}, ClassData, "")
}

// ResolveOwnerStorageLocations returns every physical location that can hold
// an entry's bytes. The first element is always ResolveOwnerStoragePath's
// answer, which remains the only target any pruner may act on.
//
// A scenario's class-data entry has a second location in a checkout. A
// lifecycle-launched live instance opens its SQLite database under
// SCENARIO_DATA_DIR (<scenario>/data, see LifecycleDataDir), while code that resolves ClassData
// directly writes the class root (~/.vrooli/data/vrooli/<scenario>). Both are
// that scenario's data. Measuring only the class root left live databases
// unmeasured: on 2026-09-14 agent-manager's 274 GiB database and
// experience-manager's 17 GB database sat outside every budget while
// storage-manager measured a stale 5.6 GB copy.
//
// Additional locations are measurement-only. They exist so a budget can alarm
// on the bytes an owner really holds; they never widen what a pruner deletes.
// Resource CLIs historically received one RESOURCE_DATA_DIR and stored every
// class beneath it. For those owners, the class-specific roots are the current
// contract while this shared data root is retained as a read-only accounting
// alias until each resource migrates its writers.
func ResolveOwnerStorageLocations(repoRoot string, owner OwnerManifest, entry StorageEntry, requested Platform, seams PlatformSeams) ([]string, error) {
	primary, err := ResolveOwnerStoragePath(repoRoot, owner, entry, requested, seams)
	if err != nil {
		return nil, err
	}
	locations := []string{primary}
	if NormalizePlatform(string(requested)) != HostPlatform() || !isClassDeclaration(entry) {
		return locations, nil
	}
	if owner.Kind == OwnerResource && entry.Class != "" {
		legacyEntry := entry
		legacyEntry.Class = ClassData
		legacy, legacyErr := ResolveOwnerStoragePath(repoRoot, owner, legacyEntry, requested, seams)
		if legacyErr != nil {
			return nil, legacyErr
		}
		if filepath.Clean(legacy) != filepath.Clean(primary) {
			locations = append(locations, legacy)
		}
		return locations, nil
	}
	if owner.Kind != OwnerScenario || entry.Class != ClassData {
		return locations, nil
	}
	scenarioDir := filepath.Dir(filepath.Dir(owner.ManifestPath))
	if !filepath.IsAbs(scenarioDir) {
		if strings.TrimSpace(repoRoot) == "" {
			return locations, nil
		}
		scenarioDir = filepath.Join(repoRoot, scenarioDir)
	}
	home, err := hostHome(seams)
	if err != nil {
		return nil, err
	}
	dataDir, err := LifecycleDataDir(home, scenarioDir, owner.ID)
	if err != nil {
		return nil, err
	}
	lifecycle, err := cleanJoin(dataDir, entry.Subpath)
	if err != nil {
		return locations, nil
	}
	if filepath.Clean(lifecycle) != filepath.Clean(primary) {
		locations = append(locations, lifecycle)
	}
	return locations, nil
}
