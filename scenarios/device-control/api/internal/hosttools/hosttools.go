// Package hosttools resolves the host binaries the device adapters shell out
// to, from a bundled location first and PATH second.
//
// A packaged desktop build ships tools such as adb and ffmpeg inside the app,
// so a television or phone works without the operator installing an SDK. The
// same resolver answers readiness as data — what a host is missing and what to
// do about it — instead of that prose being repeated in every adapter.
package hosttools

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Source records where a resolved tool came from.
type Source string

const (
	// SourceBundled means the tool was found in a directory the app ships.
	SourceBundled Source = "bundled"
	// SourcePath means the tool was found on PATH.
	SourcePath Source = "path"
	// SourceMissing means the tool could not be found at all.
	SourceMissing Source = "missing"
)

// Resolution is the honest answer to "can this host run the tool, and if not,
// what next?". Path is empty when the tool is missing.
type Resolution struct {
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	Source     Source `json:"source"`
	Available  bool   `json:"available"`
	NextAction string `json:"next_action,omitempty"`
}

// EnvToolDir names one or more host-tool directories, separated by the
// platform path-list separator. An operator or a desktop launcher can point it
// at the tools it shipped with the app.
const EnvToolDir = "DEVICE_CONTROL_TOOL_DIR"

var cache sync.Map // name -> Resolution

// Resolve finds a host tool. It searches, in order: the directories named by
// EnvToolDir, the host-tools directories beside the running executable, the
// well-known governed-host locations, and finally PATH.
//
// A successful resolution is cached so a hot command path pays for the search
// once. A miss is deliberately not cached: an operator who installs the SDK
// mid-session and retries can succeed without a restart. Invalidate clears the
// cache if a resolved path must be re-checked.
func Resolve(name string) Resolution {
	name = strings.TrimSpace(name)
	if name == "" {
		return Resolution{Source: SourceMissing}
	}
	if cached, ok := cache.Load(name); ok {
		return cached.(Resolution)
	}
	resolved := Lookup(name, ToolRoots(), exec.LookPath)
	if resolved.Available {
		cache.Store(name, resolved)
	}
	return resolved
}

// Invalidate drops every cached resolution so the next Resolve re-searches. Use
// it after an install or a PATH change that should become visible immediately.
func Invalidate() { cache.Range(func(key, _ any) bool { cache.Delete(key); return true }) }

// Binary returns the resolved path to a host tool, or the bare name when it is
// missing so an exec attempt fails with the OS error that names the tool. Use
// it in place of a bare tool name in a command, so a bundled tool wins over
// PATH without changing the failure text.
func Binary(name string) string {
	if resolved := Resolve(name); resolved.Available {
		return resolved.Path
	}
	return name
}

// Available reports whether a host tool resolves.
func Available(name string) bool { return Resolve(name).Available }

// Lookup is the uncached resolver. It is exported so a caller that manages its
// own tool directories, or a test, can resolve without process-wide state.
func Lookup(name string, roots []string, lookupPath func(string) (string, error)) Resolution {
	result := Resolution{Name: name, Source: SourceMissing}
	candidates := []string{name}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		candidates = append(candidates, name+".exe")
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		for _, candidate := range candidates {
			path := filepath.Join(root, candidate)
			if isExecutableFile(path) {
				result.Path, result.Source, result.Available = path, SourceBundled, true
				return result
			}
		}
	}
	if lookupPath != nil {
		if path, err := lookupPath(name); err == nil && path != "" {
			result.Path, result.Source, result.Available = path, SourcePath, true
			return result
		}
	}
	result.NextAction = name + " was not found in the app's bundled host tools or on PATH."
	return result
}

// ToolRoots returns the host-tool directories in search order: the explicit
// override, the directories the app ships, and the well-known locations a
// governed host install puts them. It never reads PATH; that is the final
// fallback inside Lookup.
func ToolRoots() []string {
	var roots []string
	for _, dir := range strings.Split(os.Getenv(EnvToolDir), string(os.PathListSeparator)) {
		if dir = strings.TrimSpace(dir); dir != "" {
			roots = append(roots, dir)
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		roots = append(roots,
			filepath.Join(dir, "host-tools"),
			filepath.Join(dir, "resources", "host-tools"),
			filepath.Join(dir, "..", "resources", "host-tools"),
		)
	}
	return append(roots, wellKnownDirs()...)
}

// wellKnownDirs names the directories a governed host install is known to
// populate with host tools. The android-sdk resource installs platform-tools
// under its resource root and exposes ANDROID_HOME / ANDROID_SDK_ROOT; the
// Vrooli bin directory holds the installed resource CLIs and the adb shim.
// Finding a tool there means a television or phone works even when the shell's
// PATH is minimal (a launched desktop app, a service unit). A location is only
// ever searched, never assumed to exist.
func wellKnownDirs() []string {
	var dirs []string
	add := func(base, sub string) {
		if base = strings.TrimSpace(base); base != "" {
			dirs = append(dirs, filepath.Join(base, sub))
		}
	}
	add(os.Getenv("ANDROID_HOME"), "platform-tools")
	add(os.Getenv("ANDROID_SDK_ROOT"), "platform-tools")
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".vrooli", "resources", "android-sdk"), "platform-tools")
		dirs = append(dirs, filepath.Join(home, ".vrooli", "bin"))
	}
	return dirs
}

// Readiness resolves each named tool, ready for a first-run checklist.
func Readiness(names ...string) []Resolution {
	out := make([]Resolution, 0, len(names))
	for _, name := range names {
		out = append(out, Resolve(name))
	}
	return out
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}
