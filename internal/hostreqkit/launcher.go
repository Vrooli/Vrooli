package hostreqkit

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// ToolLauncher is the single identity and renderer for a Vrooli-managed
// directory-layout tool launcher. Runtime writes these exact bytes; setup
// occupancy checks compare against the same bytes instead of matching
// lookalike fragments.
type ToolLauncher struct {
	Platform   string
	Command    string
	OptDir     string
	OptBinPath string
	RuntimeEnv map[string]string
}

// ManagedToolEntryPath resolves one declared payload entry inside optDir.
func ManagedToolEntryPath(optDir, binPath string) (string, error) {
	clean := filepath.Clean(binPath)
	if strings.TrimSpace(optDir) == "" || strings.ContainsRune(optDir, 0) {
		return "", fmt.Errorf("managed tool directory is required")
	}
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("managed tool payload path must stay within the tool directory: %q", binPath)
	}
	return filepath.Join(optDir, clean), nil
}

// ResolveLauncherRuntimeEnv maps each declared relative environment path into
// the installed tool directory after validating its name and containment.
func ResolveLauncherRuntimeEnv(optDir string, runtimeEnv map[string]string) (map[string]string, error) {
	resolved := make(map[string]string, len(runtimeEnv))
	for key, relativePath := range runtimeEnv {
		if !validEnvironmentName(key) {
			return nil, fmt.Errorf("invalid launcher environment variable %q", key)
		}
		clean := filepath.Clean(relativePath)
		if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("launcher environment path for %s must stay within the tool directory", key)
		}
		resolved[key] = filepath.Join(optDir, clean)
	}
	return resolved, nil
}

func validEnvironmentName(value string) bool {
	if value == "" {
		return false
	}
	for index, r := range value {
		if !(r == '_' || r >= 'A' && r <= 'Z' || index > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// NewToolLauncher validates and captures one managed launcher identity.
func NewToolLauncher(platform, command, optDir, optBinPath string, runtimeEnv map[string]string) (ToolLauncher, error) {
	normalized := hostreqspec.PlatformFromGOOS(platform)
	if normalized == "" {
		return ToolLauncher{}, fmt.Errorf("unsupported launcher platform %q", platform)
	}
	if command == "" || command == "." || command == ".." || filepath.Base(command) != command ||
		strings.ContainsAny(command, `/\`) || strings.ContainsRune(command, 0) {
		return ToolLauncher{}, fmt.Errorf("invalid launcher command %q", command)
	}
	if strings.TrimSpace(optDir) == "" || strings.TrimSpace(optBinPath) == "" {
		return ToolLauncher{}, fmt.Errorf("launcher directory and payload path are required")
	}
	resolved, err := ResolveLauncherRuntimeEnv(optDir, runtimeEnv)
	if err != nil {
		return ToolLauncher{}, err
	}
	return ToolLauncher{
		Platform: string(normalized), Command: command, OptDir: optDir,
		OptBinPath: optBinPath, RuntimeEnv: resolved,
	}, nil
}

// UniqueLauncherTarget resolves the default-channel directory identity for
// an existing account. Pinning ownership needs an unambiguous declaration,
// even when several entries would resolve to the same command.
func UniqueLauncherTarget(source *ToolSource, osName, arch string) (ToolSourceTarget, bool, error) {
	var result ToolSourceTarget
	found := false
	if source == nil {
		return result, false, nil
	}
	for _, target := range source.Targets {
		if strings.TrimSpace(target.Channel) != "" {
			continue
		}
		for key := range target.When {
			if key != "os" && key != "arch" {
				return result, false, fmt.Errorf("unsupported launcher target fact %q", key)
			}
		}
		match, err := targetMatches(target, osName, arch)
		if err != nil {
			return result, false, err
		}
		if !match {
			continue
		}
		if found {
			return result, false, fmt.Errorf("ambiguous launcher target for %s/%s", osName, arch)
		}
		result, found = target, true
	}
	return result, found && result.IsDir() && strings.TrimSpace(result.Unsupported) == "", nil
}

// ToolLauncherForTarget derives the expected launcher identity from one
// resolved directory-layout acquisition target.
func ToolLauncherForTarget(platform, command, optDir string, target ToolSourceTarget) (ToolLauncher, error) {
	if !target.IsDir() {
		return ToolLauncher{}, fmt.Errorf("tool target is not a directory layout")
	}
	entry, err := ManagedToolEntryPath(optDir, target.BinPath)
	if err != nil {
		return ToolLauncher{}, err
	}
	return NewToolLauncher(platform, command, optDir, entry, target.RuntimeEnv)
}

// FileName returns the launcher filename inside the runtime bin directory.
func (l ToolLauncher) FileName() string {
	if l.Platform == string(hostreqspec.PlatformWindows) {
		return l.Command + ".bat"
	}
	return l.Command
}

// Path returns the launcher path inside binDir.
func (l ToolLauncher) Path(binDir string) string {
	return filepath.Join(binDir, l.FileName())
}

// Render returns the deterministic launcher bytes for this identity.
func (l ToolLauncher) Render() []byte {
	dir := filepath.Dir(l.OptBinPath)
	if l.Platform == string(hostreqspec.PlatformWindows) {
		lines := []string{"@echo off", fmt.Sprintf("set \"PATH=%s;%%PATH%%\"", dir)}
		for _, key := range sortedLauncherEnvKeys(l.RuntimeEnv) {
			lines = append(lines, fmt.Sprintf("set \"%s=%s\"", key, l.RuntimeEnv[key]))
		}
		lines = append(lines, fmt.Sprintf("\"%s\" %%*", l.OptBinPath))
		return []byte(strings.Join(lines, "\r\n") + "\r\n")
	}
	lines := []string{"#!/bin/sh", "DIR=" + shellSingleQuote(dir), "export LD_LIBRARY_PATH=\"$DIR:$LD_LIBRARY_PATH\""}
	for _, key := range sortedLauncherEnvKeys(l.RuntimeEnv) {
		lines = append(lines, "export "+key+"="+shellSingleQuote(l.RuntimeEnv[key]))
	}
	lines = append(lines, "exec "+shellSingleQuote(l.OptBinPath)+" \"$@\"")
	return []byte(strings.Join(lines, "\n") + "\n")
}

func sortedLauncherEnvKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
