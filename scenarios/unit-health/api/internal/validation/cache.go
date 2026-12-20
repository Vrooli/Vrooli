package validation

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"unit-health/internal/adapterregistry"
	"unit-health/internal/evidence"
	"unit-health/internal/executor"
)

const defaultAdapterVersion = "unit-health-kernel/2.0.0"

func (s *Service) evidenceKey(invRoot, targetKind string, workspaces []Workspace) (evidence.Key, error) {
	return s.evidenceKeyForMode(invRoot, targetKind, workspaces, false)
}

func (s *Service) evidenceKeyForMode(invRoot, targetKind string, workspaces []Workspace, fastTestOnly bool) (evidence.Key, error) {
	return s.evidenceKeyWithExternalInputs(invRoot, targetKind, workspaces, fastTestOnly, ExternalInputSet{})
}

type ExternalInputSet struct {
	RepositoryRoot string
	TargetRoot     string
	Roots          []ExternalInputRoot
}

func (s *Service) evidenceKeyWithExternalInputs(invRoot, targetKind string, workspaces []Workspace, fastTestOnly bool, external ExternalInputSet) (evidence.Key, error) {
	var roots []string
	var adapterIdentities []string
	var toolchainIdentities []string
	var runnerProfiles []string
	var workspaceScope []string
	coverageMode := "test"
	for _, workspace := range workspaces {
		roots = append(roots, workspace.RootPath)
		workspaceScope = append(workspaceScope, workspace.ID+"="+filepath.Clean(workspace.RootPath))
		if workspace.AdapterID != "" {
			adapterIdentities = append(adapterIdentities, workspace.AdapterID+"@"+workspace.AdapterVersion)
		}
		if workspace.ToolchainIdentity != "" {
			toolchainIdentities = append(toolchainIdentities, workspace.ToolchainIdentity)
		}
		if workspace.RunnerProfile != "" {
			runnerProfiles = append(runnerProfiles, workspace.ID+"="+workspace.RunnerProfile)
		}
		if !fastTestOnly && workspace.CoverageCommand != "" {
			coverageMode = "coverage"
		}
	}
	sort.Strings(adapterIdentities)
	sort.Strings(toolchainIdentities)
	sort.Strings(runnerProfiles)
	sort.Strings(workspaceScope)
	if s.ToolchainIdentity != "" {
		toolchainIdentities = append(toolchainIdentities, s.ToolchainIdentity)
		sort.Strings(toolchainIdentities)
	}
	sourceDigest, configDigest, lockDigest, err := digestWorkspaceInputs(roots)
	if err != nil {
		return evidence.Key{}, err
	}
	if len(external.Roots) > 0 {
		sourceDigest, configDigest, lockDigest, err = digestExternalInputs(sourceDigest, configDigest, lockDigest, external)
		if err != nil {
			return evidence.Key{}, err
		}
	}
	runnerProfile := strings.Join(runnerProfiles, ",")
	if s.RunnerProfile != "" {
		if runnerProfile != "" {
			runnerProfile += ","
		}
		runnerProfile += s.RunnerProfile
	}
	hermetic := executor.HostHermeticCapabilities()
	return evidence.NewKey(evidence.KeyInput{
		SourceDigest:         sourceDigest,
		ConfigDigest:         configDigest,
		DependencyLockDigest: lockDigest,
		ToolchainIdentity:    strings.Join(toolchainIdentities, ","),
		AdapterID:            strings.Join(adapterIdentities, ","),
		AdapterVersion:       defaultAdapterVersion,
		PolicyDigest:         s.PolicyDigest,
		RunnerProfile:        runnerProfile,
		OS:                   runtime.GOOS,
		Architecture:         runtime.GOARCH,
		Environment: map[string]string{
			"target_kind":                targetKind,
			"root":                       filepath.Clean(invRoot),
			"workspace_scope":            strings.Join(workspaceScope, ","),
			"hermetic_network_deny":      strconv.FormatBool(hermetic.NetworkDeny),
			"hermetic_declared_net":      strconv.FormatBool(hermetic.AllowDeclaredNet),
			"hermetic_workspace_ro":      strconv.FormatBool(hermetic.WorkspaceReadonly),
			"hermetic_child_leak":        strconv.FormatBool(hermetic.ChildLeakDetection),
			"hermetic_open_handles":      strconv.FormatBool(hermetic.OpenHandleDetection),
			"hermetic_order_independent": strconv.FormatBool(hermetic.OrderIndependent),
			"hermetic_environment":       strconv.FormatBool(hermetic.RestoreEnvironment),
		},
		CoverageMode:   coverageMode,
		ArtifactSchema: "unit-health.response.v1",
	})
}

func digestExternalInputs(source, config, lock string, external ExternalInputSet) (string, string, string, error) {
	repoRoot, err := filepath.Abs(strings.TrimSpace(external.RepositoryRoot))
	if err != nil || strings.TrimSpace(external.RepositoryRoot) == "" {
		return "", "", "", fmt.Errorf("external validation inputs require a repository root")
	}
	realRepoRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve external validation input repository: %w", err)
	}
	repositoryMarker := filepath.Join(realRepoRoot, ".vrooli", "repo-contract.json")
	if info, err := os.Stat(repositoryMarker); err != nil || !info.Mode().IsRegular() {
		return "", "", "", fmt.Errorf("external validation input root is not a Vrooli repository")
	}
	if strings.TrimSpace(external.TargetRoot) == "" {
		return "", "", "", fmt.Errorf("external validation inputs require a target root")
	}
	targetRoot, err := filepath.Abs(external.TargetRoot)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve external validation target: %w", err)
	}
	realTargetRoot, err := filepath.EvalSymlinks(targetRoot)
	if err != nil || !withinPath(realRepoRoot, realTargetRoot) {
		return "", "", "", fmt.Errorf("external validation target must stay inside the repository")
	}
	// Rehash the existing identity values with canonical external input content.
	// This preserves the evidence key's established source/config/lock dimensions.
	sourceHasher, configHasher, lockHasher := sha256.New(), sha256.New(), sha256.New()
	_, _ = sourceHasher.Write([]byte("unit-health-external-inputs:v1\x00" + source))
	_, _ = configHasher.Write([]byte("unit-health-external-config:v1\x00" + config))
	_, _ = lockHasher.Write([]byte("unit-health-external-locks:v1\x00" + lock))
	roots := append([]ExternalInputRoot(nil), external.Roots...)
	sort.Slice(roots, func(i, j int) bool { return roots[i].Name < roots[j].Name })
	seen := make(map[string]struct{}, len(roots))
	for _, input := range roots {
		name := strings.TrimSpace(input.Name)
		if name == "" || strings.ContainsAny(name, "/\\\x00") {
			return "", "", "", fmt.Errorf("external validation input name %q is invalid", input.Name)
		}
		if _, ok := seen[name]; ok {
			return "", "", "", fmt.Errorf("external validation input name %q is duplicated", name)
		}
		seen[name] = struct{}{}
		rootRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(input.Path)))
		if rootRel == "." || filepath.IsAbs(rootRel) || rootRel == ".." || strings.HasPrefix(rootRel, ".."+string(filepath.Separator)) {
			return "", "", "", fmt.Errorf("external validation input %q path must stay within the repository", name)
		}
		root := filepath.Join(repoRoot, rootRel)
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", "", "", fmt.Errorf("resolve external validation input %q: %w", name, err)
		}
		if !withinPath(realRepoRoot, realRoot) {
			return "", "", "", fmt.Errorf("external validation input %q resolves outside the repository", name)
		}
		if len(input.Inputs) == 0 && len(input.Files) == 0 {
			return "", "", "", fmt.Errorf("external validation input %q has no globs or files", name)
		}
		patterns := append([]string(nil), input.Inputs...)
		sort.Strings(patterns)
		files := append([]string(nil), input.Files...)
		sort.Strings(files)
		fileSet := make(map[string]struct{}, len(files))
		for _, file := range files {
			clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(file)))
			if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
				return "", "", "", fmt.Errorf("external validation input %q has invalid file %q", name, file)
			}
			fileSet[filepath.ToSlash(clean)] = struct{}{}
		}
		for _, pattern := range patterns {
			if pattern == "" || filepath.IsAbs(pattern) || hasExternalParentSegment(pattern) {
				return "", "", "", fmt.Errorf("external validation input %q has invalid glob %q", name, pattern)
			}
			for _, segment := range strings.Split(filepath.ToSlash(pattern), "/") {
				if segment != "**" {
					if _, err := filepath.Match(segment, ""); err != nil {
						return "", "", "", fmt.Errorf("external validation input %q has invalid glob %q: %w", name, pattern, err)
					}
				}
			}
		}
		_, _ = fmt.Fprintf(sourceHasher, "\x00root:%s:%s:%s:%s", name, filepath.ToSlash(rootRel), strings.Join(patterns, "\x00"), strings.Join(files, "\x00"))
		seenFiles := make(map[string]struct{}, len(fileSet))
		matchedPatterns := make(map[string]bool, len(patterns))
		err = filepath.WalkDir(realRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != realRoot && ignoredDigestDir(entry.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() || ignoredDigestFile(path) {
				return nil
			}
			rel, err := filepath.Rel(realRoot, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			_, exactFile := fileSet[rel]
			matched := exactFile
			for _, pattern := range patterns {
				ok, err := matchExternalGlob(pattern, rel)
				if err != nil {
					return fmt.Errorf("match external validation input %q glob %q: %w", name, pattern, err)
				}
				if ok {
					matchedPatterns[pattern] = true
				}
				matched = matched || ok
			}
			if !matched {
				return nil
			}
			if exactFile {
				seenFiles[rel] = struct{}{}
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			marker := []byte("external/" + name + "/" + rel + "\x00")
			_, _ = sourceHasher.Write(marker)
			_, _ = sourceHasher.Write(raw)
			base := filepath.Base(path)
			if adapterregistry.IsConfigFile(base) {
				_, _ = configHasher.Write(marker)
				_, _ = configHasher.Write(raw)
			}
			if adapterregistry.IsLockFile(base) {
				_, _ = lockHasher.Write(marker)
				_, _ = lockHasher.Write(raw)
			}
			return nil
		})
		if err != nil {
			return "", "", "", fmt.Errorf("digest external validation input %q: %w", name, err)
		}
		for _, pattern := range patterns {
			if !matchedPatterns[pattern] {
				return "", "", "", fmt.Errorf("external validation input %q glob %q is unavailable", name, pattern)
			}
		}
		for file := range fileSet {
			if _, ok := seenFiles[file]; !ok {
				return "", "", "", fmt.Errorf("external validation input %q file %q is unavailable", name, file)
			}
		}
	}
	return hex.EncodeToString(sourceHasher.Sum(nil)), hex.EncodeToString(configHasher.Sum(nil)), hex.EncodeToString(lockHasher.Sum(nil)), nil
}

func withinPath(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hasExternalParentSegment(pattern string) bool {
	for _, segment := range strings.Split(filepath.ToSlash(pattern), "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

func matchExternalGlob(pattern, path string) (bool, error) {
	patternParts := strings.Split(strings.Trim(filepath.ToSlash(pattern), "/"), "/")
	pathParts := strings.Split(strings.Trim(filepath.ToSlash(path), "/"), "/")
	var match func(int, int) (bool, error)
	match = func(patternIndex, pathIndex int) (bool, error) {
		if patternIndex == len(patternParts) {
			return pathIndex == len(pathParts), nil
		}
		if patternParts[patternIndex] == "**" {
			for next := pathIndex; next <= len(pathParts); next++ {
				matched, err := match(patternIndex+1, next)
				if err != nil || matched {
					return matched, err
				}
			}
			return false, nil
		}
		if pathIndex >= len(pathParts) {
			return false, nil
		}
		matched, err := filepath.Match(patternParts[patternIndex], pathParts[pathIndex])
		if err != nil || !matched {
			return matched, err
		}
		return match(patternIndex+1, pathIndex+1)
	}
	return match(0, 0)
}

func digestWorkspaceInputs(roots []string) (source, config, lock string, err error) {
	sort.Strings(roots)
	sourceHash, configHash, lockHash := sha256.New(), sha256.New(), sha256.New()
	for _, root := range roots {
		root = filepath.Clean(root)
		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != root && ignoredDigestDir(entry.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() || ignoredDigestFile(path) {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			marker := []byte(filepath.ToSlash(rel) + "\x00")
			_, _ = sourceHash.Write(marker)
			_, _ = sourceHash.Write(raw)
			base := filepath.Base(path)
			if adapterregistry.IsConfigFile(base) {
				_, _ = configHash.Write(marker)
				_, _ = configHash.Write(raw)
			}
			if adapterregistry.IsLockFile(base) {
				_, _ = lockHash.Write(marker)
				_, _ = lockHash.Write(raw)
			}
			return nil
		})
		if walkErr != nil {
			return "", "", "", fmt.Errorf("digest workspace %q: %w", root, walkErr)
		}
	}
	return hex.EncodeToString(sourceHash.Sum(nil)), hex.EncodeToString(configHash.Sum(nil)), hex.EncodeToString(lockHash.Sum(nil)), nil
}

func ignoredDigestDir(name string) bool {
	switch name {
	case ".git", "node_modules", "coverage", "dist", "build", ".cache", "vendor":
		return true
	}
	return false
}

func ignoredDigestFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasSuffix(base, ".log") || strings.HasSuffix(base, ".tmp") || base == "coverage.out"
}
