package cliinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/artifactlease"
	"github.com/vrooli/vrooli/internal/artifactledger"
	"github.com/vrooli/vrooli/internal/artifactlock"

	"github.com/vrooli/cli-core/cliutil"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	installationGoModule       = "go_module"
	cliBuildGroupProbe         = 25 * time.Millisecond
	cliCompilerDiagnosticLimit = 12 << 10
)

// install builds and installs one CLI, at most once at a time per CLI.
//
// Every stale invocation of a CLI asks for its rebuild, and a burst of them
// (an autoheal poll, a lifecycle fan-out, three agents running the same
// resource CLI) used to start the same compile once per caller, each holding
// a RAM claim. The first caller builds; later callers queue on the lock held
// for the CLI, and when the installed binary changed while they waited they
// accept it instead of compiling it again.
func (m *Manager) install(ctx context.Context, item InstallableCLI) error {
	before := installedBinaryStamp(m.InstalledBinaryPath(item))
	unlock, err := m.lockInstall(ctx, item)
	if err != nil {
		return fmt.Errorf("wait for concurrent %s CLI %q install: %w", item.Kind, item.Name, err)
	}
	defer unlock()
	if installedBinaryStamp(m.InstalledBinaryPath(item)) != before {
		if current, currentErr := m.installedBinaryCurrent(item); currentErr == nil && current {
			return m.recordInstalledCLI(item)
		}
	}
	installer := m.Installer
	if installer == nil {
		installer = GoInstaller{}
	}
	if err := installer.Install(ctx, item, m.InstallDir()); err != nil {
		return err
	}
	// The canonical installer writes the digest and freshness manifest.  Reuse
	// that digest instead of immediately hashing the same source tree again.
	// Test/custom installers from older callers may not write metadata, so keep
	// the full-hash fallback for compatibility.
	installedMeta, metaOK, metaErr := m.readInstallMetadata(item)
	if metaErr != nil {
		return metaErr
	}
	manifestPath := cliutil.FreshnessManifestPath(m.InstalledBinaryPath(item))
	freshnessManifest, manifestOK, manifestErr := cliutil.ReadFreshnessManifest(manifestPath)
	if manifestErr != nil {
		manifestOK = false
	}
	if !manifestOK || freshnessManifest.Digest == "" {
		// Older/custom installers do not emit the manifest.  Bootstrap it once;
		// future checks use the stat-cache path and avoid repeated full hashing.
		freshnessManifest, manifestErr = m.computeInstallManifest(item)
		if manifestErr != nil {
			return manifestErr
		}
		manifestOK = false
	}
	// Prefer the manifest digest because it was computed from the same source
	// snapshot as the newly installed binary.  The metadata fallback keeps
	// compatibility with a legacy installer that emitted only .build.meta.
	fingerprint := freshnessManifest.Digest
	if fingerprint == "" && metaOK {
		fingerprint = strings.TrimSpace(installedMeta.Fingerprint)
	}
	if fingerprint == "" {
		computed, fingerprintErr := m.computeInstallFingerprint(item)
		if fingerprintErr != nil {
			return fingerprintErr
		}
		fingerprint = computed
	}
	meta := InstallMetadata{
		Kind:        item.Kind,
		Name:        item.Name,
		BinaryName:  item.BinaryName,
		ModulePath:  m.installMetadataSource(item),
		Fingerprint: fingerprint,
	}
	if err := m.writeInstallMetadata(item, meta); err != nil {
		return err
	}
	if !manifestOK {
		if err := cliutil.WriteFreshnessManifest(manifestPath, freshnessManifest); err != nil {
			return err
		}
	}
	return m.recordInstalledCLI(item)
}

// lockInstall serializes installs of one CLI across processes. The lock is a
// plain per-CLI file lock, not the capacity admission lock, so waiting here
// holds no capacity claim and blocks nobody else's admission.
func (m *Manager) lockInstall(ctx context.Context, item InstallableCLI) (func(), error) {
	stateRoot, err := repocontract.RuntimeHomeEntryPath(m.Home, repocontract.HomeKeyState)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(stateRoot, "locks", "cli-install-"+string(item.Kind)+"-"+item.Name+".lock")
	return artifactlock.AcquireWithPathContext(ctx, "cli-install:"+path, func(string) (string, error) { return path, nil })
}

// installedBinaryStamp identifies the bytes installed at path without reading
// them. An absent binary has the zero stamp.
func installedBinaryStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
}

func (m *Manager) recordInstalledCLI(item InstallableCLI) error {
	path := m.InstalledBinaryPath(item)
	if err := RecordInstallEntries(m.Home, InstallEntry{
		Scope: ScopeRuntime, Kind: EntryBinary, Path: path, Prefix: m.InstallDir(),
	}, InstallEntry{
		Scope: ScopeRuntime, Kind: EntryFile, Path: m.InstallMetadataPath(item), Prefix: m.InstallDir(),
	}, InstallEntry{
		Scope: ScopeRuntime, Kind: EntryFile, Path: m.InstalledManifestPath(item), Prefix: m.InstallDir(),
	}); err != nil {
		return fmt.Errorf("record installed CLI %q: %w", item.Name, err)
	}
	return nil
}

// leaseTTL is how long a freshly installed CLI is protected outright.
//
// It matches the reclamation grace window on purpose. An artifact whose
// scenario is genuinely gone stops being reinstalled, so its lease lapses a day
// after the last install and the absence clock then has to run its own course.
// An artifact that is still in use is reinstalled long before that and is never
// eligible. The conservative direction costs only disk.
var leaseTTL = artifactlease.DefaultGrace

// noteOwnership records ownership of an installed CLI.
//
// replaced distinguishes the two callers. An actual install claims, which bumps
// the generation; a freshness check that found the binary already current
// renews, which does not. Collapsing them made the generation count
// invocations instead of replacements.
//
// Failures warn rather than fail. An unwritable ownership record leaves the
// artifact unprotected, which is bad; refusing to install because of it would
// leave the operator with no CLI at all, which is worse. The warning goes to
// stderr so it survives --json output.
func (m *Manager) noteOwnership(item InstallableCLI, path string, replaced bool) {
	identity := artifactledger.CurrentIdentity()
	owner := artifactlease.Owner{
		Node:  identity.Node,
		User:  identity.User,
		Agent: identity.Claimed.Session,
	}
	record := artifactlease.Renew
	if replaced {
		record = artifactlease.Claim
	}
	if _, err := record(path, owner, item.ModulePath, leaseTTL, time.Now().UTC()); err != nil {
		fmt.Fprintf(os.Stderr, "[WARN]    ownership record for %s could not be written: %v\n", item.Name, err)
	}
}

func (m *Manager) installMetadataSource(item InstallableCLI) string {
	if strings.TrimSpace(item.ModulePath) != "" {
		return filepath.ToSlash(item.ModulePath)
	}
	if strings.TrimSpace(item.ServicePath) != "" {
		return filepath.ToSlash(item.ServicePath)
	}
	return filepath.ToSlash(item.ScenarioPath)
}

func (m *Manager) writeInstallMetadata(item InstallableCLI, meta InstallMetadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return config.WriteOwnedFile(m.InstallMetadataPath(item), data, tuning.PermFile)
}

func (m *Manager) computeInstallFingerprint(item InstallableCLI) (string, error) {
	spec, err := item.FreshnessSpec()
	if err != nil {
		return "", err
	}
	return cliutil.ComputeFreshnessFingerprint(spec)
}

func (m *Manager) computeInstallManifest(item InstallableCLI) (cliutil.FreshnessManifest, error) {
	spec, err := item.FreshnessSpec()
	if err != nil {
		return cliutil.FreshnessManifest{}, err
	}
	return cliutil.ComputeFreshnessManifest(spec, string(item.Kind)+"-cli", nil, time.Now().UnixNano())
}

// FreshnessSpec returns the canonical freshness contract for this installable.
// Both the Go-native installer and the baked-in runtime StaleChecker must
// evaluate the same spec to avoid perpetual reinstalls. See
// cliutil.CanonicalScenarioGoModuleFreshnessSpec et al. for the mapping used
// by cli-core's NewStandardScenarioApp / NewResourceApp.
func (item InstallableCLI) FreshnessSpec() (cliutil.FreshnessSpec, error) {
	if item.CLI == nil {
		if item.ModulePath == "" {
			return cliutil.FreshnessSpec{}, fmt.Errorf("cannot compute freshness spec without CLI manifest or module path")
		}
		return cliutil.FreshnessSpec{
			SourceRoot: item.ModulePath,
			SkipFiles:  []string{item.BinaryName},
		}, nil
	}
	var customInputs []string
	if item.CLI.Freshness != nil {
		customInputs = item.CLI.Freshness.Inputs
	}
	if item.Kind != KindScenario && item.Kind != KindResource {
		return cliutil.FreshnessSpec{}, fmt.Errorf("unsupported installable CLI kind %q", item.Kind)
	}
	if item.CLI.Adapter.Kind != installationGoModule {
		return cliutil.FreshnessSpec{}, fmt.Errorf("unsupported %s CLI adapter kind %q", item.Kind, item.CLI.Adapter.Kind)
	}
	if item.Kind == KindScenario {
		return cliutil.CanonicalScenarioGoModuleFreshnessSpec(item.ScenarioPath, item.ModulePath, item.BinaryName, customInputs), nil
	}
	return cliutil.CanonicalResourceGoModuleFreshnessSpec(item.ResourcePath, item.ModulePath, item.BinaryName, customInputs), nil
}

func (m *Manager) enabledResourceNames() ([]string, error) {
	contract, err := repocontract.LoadDefault(m.Root)
	if err != nil {
		return nil, err
	}
	configDir, err := contract.TopLevelDir(m.Root, "project_config")
	if err != nil {
		return nil, err
	}
	manifest, err := scenario.LoadServiceManifest(filepath.Join(configDir, "service.json"))
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(manifest.Dependencies.Resources))
	for name, entry := range manifest.Dependencies.Resources {
		if entry.Enabled {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

func findInstallerRepoRoot(start string) (string, bool) {
	dir := filepath.Clean(start)
	for {
		candidate := filepath.Join(dir, "packages", "cli-core")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func childDirNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

func normalizeInstallPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil && strings.TrimSpace(resolved) != "" {
		path = resolved
	}
	if abs, err := filepath.Abs(path); err == nil && strings.TrimSpace(abs) != "" {
		path = abs
	}
	return filepath.Clean(path)
}

func sameInstallPath(a, b string) bool {
	a = normalizeInstallPath(a)
	b = normalizeInstallPath(b)
	if a == "" || b == "" {
		return false
	}
	if hostreqspec.PlatformFromGOOS(runtime.GOOS) == hostreqspec.PlatformWindows {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func requireFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	return nil
}

func installedManifestPath(binaryPath string) string {
	return binaryPath + ".manifest.json"
}

func installedBuildMetadataPath(binaryPath string) string {
	return binaryPath + ".build.meta"
}

func isSkippableDiscoveryError(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err)
}

func (m *Manager) discoverCLIs(names []string, kind Kind, discoverOne func(string) (InstallableCLI, error)) (DiscoveryReport, error) {
	report := DiscoveryReport{
		Items:    make([]InstallableCLI, 0, len(names)),
		Failures: make([]scenario.Failure, 0),
	}
	for _, name := range names {
		item, err := discoverOne(name)
		if err == nil {
			report.Items = append(report.Items, item)
			continue
		}
		if isSkippableDiscoveryError(err) {
			continue
		}
		report.Failures = append(report.Failures, scenario.Failure{
			Kind:  string(kind),
			Name:  name,
			Stage: "discover_cli",
			Error: err.Error(),
		})
	}
	sort.Slice(report.Items, func(i, j int) bool { return report.Items[i].Name < report.Items[j].Name })
	return report, nil
}
