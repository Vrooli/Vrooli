package cliinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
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
	"github.com/vrooli/vrooli/internal/buildadmission"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	installationGoModule = "go_module"
	// Apply the root refresh wait budget to each lock, never to compilation.
	cliLockWaitLimit           = 3 * time.Minute
	cliBuildGroupProbe         = 25 * time.Millisecond
	cliCompilerDiagnosticLimit = 12 << 10
)

type installIntent uint8

const (
	ensureCurrent installIntent = iota
	refreshRunning
	reinstall
)

// Decide under the cross-process lock, before requesting build capacity.
// A refresh request may already be obsolete by the time it reaches us,
// including when another publisher finished before this process started.
func (m *Manager) install(ctx context.Context, item InstallableCLI, intent installIntent) (string, error) {
	started := time.Now()
	wait, cancel := context.WithTimeout(ctx, cliLockWaitLimit)
	unlock, err := m.lockInstall(wait, item)
	cancel()
	if err != nil {
		return "", installLockError("target", item, started, err)
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path := m.InstalledBinaryPath(item)
	if item.Prebuilt != "" {
		return m.installPrebuilt(ctx, item, path)
	}
	var digest string
	if intent != reinstall {
		digest, err = m.currentReceipt(item, intent)
		if err != nil {
			return "", err
		}
	}
	replaced := digest == ""
	if replaced {
		digest, err = m.buildAndRecordMetadata(ctx, item)
		if refused := (*buildadmission.RefusedError)(nil); errors.As(err, &refused) && intent != reinstall {
			return m.olderCommand(item, intent, refused)
		}
		if err != nil {
			return "", err
		}
	}
	started = time.Now()
	inventory, cancelInventory := context.WithTimeout(ctx, cliLockWaitLimit)
	defer cancelInventory()
	if err := m.recordInstalledCLI(inventory, item); err != nil {
		return "", installLockError("inventory", item, started, err)
	}
	m.noteOwnership(item, path, replaced)
	return digest, nil
}

// olderCommand is the one rule for a command that is not up to date while the
// computer refuses to build: the one that is there goes on working, and the next
// call asks again. Without one the refusal stands.
//
// A running command that asked to be renewed starts again only with a receipt,
// so it needs proof of what is installed.
func (m *Manager) olderCommand(item InstallableCLI, intent installIntent, refused *buildadmission.RefusedError) (string, error) {
	path := m.InstalledBinaryPath(item)
	runnable, err := installedBinaryLooksRunnable(path, item)
	if err != nil || !runnable {
		return "", errors.Join(refused, err)
	}
	var digest string
	if manifest, found, err := cliutil.ReadFreshnessManifest(cliutil.FreshnessManifestPath(path)); err == nil && found && manifest.ImageSHA256 != "" {
		if image, err := cliutil.ImageSHA256(path); err == nil && image == manifest.ImageSHA256 {
			digest = manifest.Digest
		}
	}
	if intent == refreshRunning && digest == "" {
		return "", refused
	}
	slog.Default().Warn("an older command is used until it can be built again", "kind", item.Kind, "name", item.Name, "reason", refused.Error())
	return digest, nil
}

// installPrebuilt puts a package's own command in place when it is not there yet.
// The package was checked when it was added, so its bytes are the authority.
func (m *Manager) installPrebuilt(ctx context.Context, item InstallableCLI, path string) (string, error) {
	digest, err := cliutil.ImageSHA256(item.Prebuilt)
	if err != nil {
		return "", fmt.Errorf("read packaged CLI %q: %w", item.Name, err)
	}
	installed, err := cliutil.ImageSHA256(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if _, reserved := rootBinaryNames[item.BinaryName]; reserved || strings.HasPrefix(item.BinaryName, "resource-") {
		return "", fmt.Errorf("packaged CLI %q may not take the name %q", item.Name, item.BinaryName)
	}
	replaced := installed != digest
	if replaced {
		if _, err := config.EnsureOwnedDir(m.InstallDir()); err != nil {
			return "", err
		}
		if err := config.InstallExecutableAtomic(item.Prebuilt, path); err != nil {
			return "", fmt.Errorf("install packaged CLI %q: %w", item.Name, err)
		}
		// Both describe a build from source that is no longer what is there.
		for kind, stale := range map[string]string{"freshness-manifest": cliutil.FreshnessManifestPath(path), "build-metadata": m.InstallMetadataPath(item)} {
			err := m.ledger.Guard(artifactledger.Removal{Path: stale, Subject: path, Kind: kind, Component: "cliinstall.installPrebuilt",
				Predicate: "a packaged command replaced the one built from source"}, func() error { return os.Remove(stale) })
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
		}
	}
	inventory, cancel := context.WithTimeout(ctx, cliLockWaitLimit)
	defer cancel()
	if err := m.recordInstalledCLI(inventory, item); err != nil {
		return "", err
	}
	m.noteOwnership(item, path, replaced)
	return digest, nil
}

func (m *Manager) currentReceipt(item InstallableCLI, intent installIntent) (string, error) {
	path := m.InstalledBinaryPath(item)
	runnable, err := installedBinaryLooksRunnable(path, item)
	if err != nil || !runnable {
		return "", err
	}
	meta, ok, err := m.readInstallMetadata(item)
	if err != nil {
		var syntax *json.SyntaxError
		var mismatch *json.UnmarshalTypeError
		if errors.As(err, &syntax) || errors.As(err, &mismatch) {
			return "", nil
		}
		return "", err
	}
	if !ok || meta.Fingerprint == "" {
		return "", nil
	}
	current, err := m.installedBinaryCurrent(item, meta, intent)
	if err != nil || !current {
		return "", err
	}
	return meta.Fingerprint, nil
}

func (m *Manager) buildAndRecordMetadata(ctx context.Context, item InstallableCLI) (string, error) {
	installer := m.Installer
	if installer == nil {
		installer = GoInstaller{}
	}
	var manifest cliutil.FreshnessManifest
	var err error
	canonical := false
	switch installer.(type) {
	case GoInstaller, *GoInstaller:
		canonical = true
	default:
		// Custom installers supply no source receipt. Capture the inputs
		// before the build so an intervening edit cannot relabel its output.
		manifest, err = m.computeInstallManifest(item)
		if err != nil {
			return "", err
		}
	}
	if err := installer.Install(ctx, item, m.InstallDir()); err != nil {
		return "", err
	}
	path := m.InstalledBinaryPath(item)
	manifestPath := cliutil.FreshnessManifestPath(path)
	meta := InstallMetadata{Kind: item.Kind, Name: item.Name, BinaryName: item.BinaryName, ModulePath: m.installMetadataSource(item)}
	if canonical {
		// Only the canonical installer guarantees a manifest from its build
		// snapshot. Never relabel this image from a later source scan.
		var ok bool
		manifest, ok, err = cliutil.ReadFreshnessManifest(manifestPath)
		if err != nil {
			return "", err
		}
		if !ok || manifest.Digest == "" || manifest.ImageSHA256 == "" {
			return "", fmt.Errorf("missing build receipt for %s CLI %q", item.Kind, item.Name)
		}
		installed, ok, err := m.readInstallMetadata(item)
		if err != nil {
			return "", err
		}
		if !ok || installed.BinaryName != item.BinaryName || installed.Fingerprint != manifest.Digest {
			return "", fmt.Errorf("installer metadata and build manifest disagree for %s CLI %q", item.Kind, item.Name)
		}
		meta.InstalledAt = installed.InstalledAt
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	runnable, err := installedBinaryLooksRunnable(path, item)
	if err != nil {
		return "", err
	}
	if !runnable {
		return "", fmt.Errorf("installed %s CLI %q is not executable", item.Kind, item.Name)
	}
	sha, err := cliutil.ImageSHA256(path)
	if err != nil {
		return "", fmt.Errorf("verify installed %s CLI %q: %w", item.Kind, item.Name, err)
	}
	if canonical && sha != manifest.ImageSHA256 {
		return "", fmt.Errorf("installed %s CLI %q differs from its build receipt", item.Kind, item.Name)
	}
	spec, err := item.FreshnessSpec()
	if err != nil {
		return "", err
	}
	verdict, err := cliutil.EvaluateFreshness(spec, manifest, nil)
	if err != nil {
		return "", err
	}
	if verdict.Stale {
		return "", fmt.Errorf("%s CLI %q source changed during installation; retry", item.Kind, item.Name)
	}
	if !canonical {
		manifest.ImageSHA256 = sha
		if err := cliutil.WriteFreshnessManifest(manifestPath, manifest); err != nil {
			return "", err
		}
	}
	meta.Fingerprint = manifest.Digest
	if err := m.writeInstallMetadata(item, meta); err != nil {
		return "", err
	}
	return manifest.Digest, nil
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

func installLockError(stage string, item InstallableCLI, started time.Time, err error) error {
	reason := "failed"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timed out"
	case errors.Is(err, context.Canceled):
		reason = "canceled"
	case errors.Is(err, fs.ErrPermission):
		reason = "permission denied"
	}
	return fmt.Errorf("%s CLI %q install %s %s after %s: %w", item.Kind, item.Name, stage, reason, time.Since(started).Round(time.Millisecond), err)
}

func (m *Manager) recordInstalledCLI(ctx context.Context, item InstallableCLI) error {
	path := m.InstalledBinaryPath(item)
	if err := recordInstallEntries(ctx, m.Home, InstallEntry{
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
