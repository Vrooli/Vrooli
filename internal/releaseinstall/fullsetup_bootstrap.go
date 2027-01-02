package releaseinstall

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	hosttools "github.com/vrooli/vrooli/internal/tools"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

const fullSetupBootstrapLauncherLimit = 64 << 10

type fullSetupBootstrapLauncher struct {
	Tool     string
	Launcher bool
	OptDir   string
	Path     string
	Payload  string
	Bytes    []byte
}

// fullSetupAccountToolReviewer is a per-call seam for the account tool owner.
// It returns the reviewed tool name and action so setup can require an exact
// keep decision for the expected tool without duplicating ownership checks.
type fullSetupAccountToolReviewer func(ctx context.Context, home, name string) (toolName, action string, err error)

// fullSetupAcceptPreexistingBootstrapLaunchers permits the default canonical
// runtime bin to be occupied by verified account tools. Legacy accounts
// without a new ownership receipt retain the exact Go/Node launcher pair
// fallback; fresh account installations require the account tool owner to
// prove every actual entry is kept.
func fullSetupAcceptPreexistingBootstrapLaunchers(ctx context.Context, p *preparedFullSetup, entries []os.DirEntry) (bool, string) {
	return fullSetupAcceptPreexistingBootstrapLaunchersReview(ctx, p, entries, fullSetupAccountToolReview)
}

func fullSetupAcceptPreexistingBootstrapLaunchersReview(ctx context.Context, p *preparedFullSetup, entries []os.DirEntry, review fullSetupAccountToolReviewer) (bool, string) {
	const detail = "the install location already contains files; choose an empty location or preserve the existing installation"
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, detail
	}
	defaultBin := filepath.Clean(publicbundle.RuntimeBinDir(p.home))
	if filepath.Clean(p.installDir) != defaultBin || !publicbundle.Supported(p.target) {
		return false, detail
	}
	runtimeRoot := filepath.Dir(defaultBin)
	expected, err := fullSetupBootstrapEntries(
		runtimeRoot, p.target, p.profile.BootstrapTools,
		hosttools.Manifests, fullSetupReservedInstallNames(p.target, p.manifest),
	)
	if err != nil || len(expected) == 0 || len(entries) == 0 {
		return false, detail
	}
	actual := make([]fullSetupBootstrapLauncher, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		launcher, ok := expected[name]
		if !ok || seen[name] || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return false, detail
		}
		seen[name] = true
		if !plainBootstrapExecutable(launcher.Path) ||
			(launcher.Launcher && !plainBootstrapExecutable(launcher.Payload)) {
			return false, detail
		}
		if launcher.Launcher {
			data, err := readRegular(launcher.Path, fullSetupBootstrapLauncherLimit)
			if err != nil || !bytes.Equal(data, launcher.Bytes) {
				return false, detail
			}
		}
		actual = append(actual, launcher)
	}

	receipts, err := fullSetupBootstrapReceiptTools(p.home, expected)
	if err != nil {
		return false, detail
	}
	legacyPair := fullSetupBootstrapLegacyPair(actual, expected)
	if len(receipts) == 0 && legacyPair {
		return true, ""
	}
	if review == nil {
		return false, detail
	}
	reviewTools := make(map[string]bool, len(actual)+len(receipts))
	for _, launcher := range actual {
		reviewTools[launcher.Tool] = true
	}
	for tool := range receipts {
		reviewTools[tool] = true
	}
	for _, tool := range p.profile.BootstrapTools {
		if !reviewTools[tool] {
			continue
		}
		toolName, action, err := review(ctx, p.home, tool)
		if err != nil || toolName != tool || action != "keep" {
			return false, detail
		}
		if err := ctx.Err(); err != nil {
			return false, detail
		}
	}
	return true, ""
}

// Inspect both ends without running the tool. A launcher pointing through a
// symlink or to a missing payload is not evidence of a managed installation.
func plainBootstrapExecutable(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return resolved == path || (runtime.GOOS == "windows" && strings.EqualFold(resolved, path))
}

func fullSetupBootstrapReceiptTools(home string, expected map[string]fullSetupBootstrapLauncher) (map[string]bool, error) {
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return nil, err
	}
	receipts := make(map[string]bool)
	for _, entry := range record.Entries {
		path := filepath.Clean(entry.Path)
		if path == "." || !filepath.IsAbs(path) {
			continue
		}
		for _, launcher := range expected {
			if path == filepath.Clean(launcher.Path) || (launcher.OptDir != "" && within(path, launcher.OptDir)) {
				receipts[launcher.Tool] = true
			}
		}
	}
	return receipts, nil
}

func fullSetupBootstrapLegacyPair(actual []fullSetupBootstrapLauncher, expected map[string]fullSetupBootstrapLauncher) bool {
	legacyCount := 0
	for _, launcher := range expected {
		if launcher.Launcher {
			legacyCount++
		}
	}
	if legacyCount == 0 || len(actual) != legacyCount {
		return false
	}
	for _, launcher := range actual {
		if !launcher.Launcher {
			return false
		}
		expected, ok := expected[filepath.Base(launcher.Path)]
		if !ok || !expected.Launcher || expected.Tool != launcher.Tool {
			return false
		}
	}
	return true
}

func fullSetupReservedInstallNames(target publicbundle.Target, manifest Manifest) map[string]bool {
	cli, bridge, agent := publicbundle.Paths(target, false)
	watchdog, loop, loopManifest := publicbundle.SupportPaths(target, false)
	names := []string{
		cli, cli + publicbundle.SidecarSuffix,
		bridge, bridge + publicbundle.SidecarSuffix,
		agent, agent + publicbundle.SidecarSuffix,
		watchdog, loop, loopManifest,
	}
	if published, err := companionPublished(manifest, target); err == nil && published {
		names = append(names, publicbundle.WindowsCompanion, publicbundle.WindowsCompanion+publicbundle.SidecarSuffix)
	}
	reserved := make(map[string]bool, len(names))
	for _, name := range names {
		reserved[name] = true
	}
	return reserved
}

// fullSetupBootstrapLaunchers returns only the declared directory launchers.
// It keeps the legacy Go/Node pair contract separate from standalone pinned
// files while sharing the same derivation.
func fullSetupBootstrapLaunchers(runtimeRoot string, target publicbundle.Target, toolNames []string, manifests fs.FS, reserved map[string]bool) (map[string]fullSetupBootstrapLauncher, error) {
	entries, err := fullSetupBootstrapEntries(runtimeRoot, target, toolNames, manifests, reserved)
	if err != nil {
		return nil, err
	}
	for name, entry := range entries {
		if !entry.Launcher {
			delete(entries, name)
		}
	}
	return entries, nil
}

// fullSetupBootstrapEntries derives every declared, noncolliding official
// profile entry from the local host tool manifests and expected payload layout.
// Directory tools are launchers; pinned file tools are standalone executable
// files. Any missing, malformed, conflicting or ambiguous declaration fails
// closed instead of guessing.
func fullSetupBootstrapEntries(runtimeRoot string, target publicbundle.Target, toolNames []string, manifests fs.FS, reserved map[string]bool) (map[string]fullSetupBootstrapLauncher, error) {
	if !publicbundle.Supported(target) {
		return nil, fmt.Errorf("unsupported bootstrap launcher target %s/%s", target.OS, target.Arch)
	}
	seenTools := make(map[string]bool, len(toolNames))
	entries := make(map[string]fullSetupBootstrapLauncher)
	runtimeBin := filepath.Join(runtimeRoot, "bin")
	for _, toolName := range toolNames {
		if toolName == "" || seenTools[toolName] {
			return nil, fmt.Errorf("ambiguous bootstrap tool declaration %q", toolName)
		}
		seenTools[toolName] = true
		raw, err := fs.ReadFile(manifests, toolName+"/tool.json")
		if err != nil {
			return nil, fmt.Errorf("read bootstrap tool manifest %s: %w", toolName, err)
		}
		if len(raw) > sourceToolManifestLimit {
			return nil, fmt.Errorf("bootstrap tool manifest %s exceeds %d bytes", toolName, sourceToolManifestLimit)
		}
		var manifest hostreqkit.ToolManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return nil, fmt.Errorf("parse bootstrap tool manifest %s: %w", toolName, err)
		}
		if manifest.Name != toolName {
			return nil, fmt.Errorf("bootstrap tool manifest %s names tool %q", toolName, manifest.Name)
		}
		if manifest.Acquisition == nil || manifest.SourceType() == "package" {
			continue
		}
		resolved, found, err := hostreqkit.UniqueLauncherTarget(manifest.Acquisition, target.OS, target.Arch)
		if err != nil {
			return nil, fmt.Errorf("bootstrap tool %s: %w", toolName, err)
		}
		if !found {
			resolved, found = hostreqkit.TargetFor(manifest.Acquisition, target.OS, target.Arch)
			if !found || resolved.IsDir() {
				continue
			}
		}
		kind := strings.ToLower(strings.TrimSpace(resolved.Kind))
		if kind == "" {
			kind = strings.ToLower(strings.TrimSpace(manifest.Acquisition.Kind))
		}
		if kind != "url" {
			return nil, fmt.Errorf("bootstrap tool %s uses unsupported acquisition kind %q", toolName, kind)
		}
		command := firstLauncherCommand(manifest.Commands)
		if command == "" {
			return nil, fmt.Errorf("bootstrap tool %s declares no launcher command", toolName)
		}
		entry := fullSetupBootstrapLauncher{Tool: toolName}
		if resolved.IsDir() {
			optDir := filepath.Join(runtimeRoot, "opt", toolName)
			launcher, err := hostreqkit.ToolLauncherForTarget(target.OS, command, optDir, resolved)
			if err != nil {
				return nil, fmt.Errorf("bootstrap tool %s launcher: %w", toolName, err)
			}
			entry.Launcher = true
			entry.OptDir = optDir
			entry.Path = launcher.Path(runtimeBin)
			entry.Payload = launcher.OptBinPath
			entry.Bytes = launcher.Render()
		} else {
			entry.Path = filepath.Join(runtimeBin, fullSetupBootstrapFileName(command, target.OS))
		}
		name := filepath.Base(entry.Path)
		if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
			return nil, fmt.Errorf("bootstrap tool %s entry name %q is not canonical", toolName, name)
		}
		if reserved[name] || reserved[command] || reserved[command+".exe"] || reserved[command+".bat"] {
			return nil, fmt.Errorf("bootstrap tool %s entry %q collides with a release file", toolName, name)
		}
		if _, exists := entries[name]; exists {
			return nil, fmt.Errorf("bootstrap tool %s entry %q collides with another tool", toolName, name)
		}
		entries[name] = entry
	}
	return entries, nil
}

func fullSetupBootstrapFileName(command, osName string) string {
	if strings.EqualFold(strings.TrimSpace(osName), "windows") && !strings.HasSuffix(strings.ToLower(command), ".exe") {
		return command + ".exe"
	}
	return command
}

func firstLauncherCommand(commands []string) string {
	for _, command := range commands {
		if command = strings.TrimSpace(command); command != "" {
			return command
		}
	}
	return ""
}
