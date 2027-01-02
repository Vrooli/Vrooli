package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"workspace-sandbox/internal/driver"
	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/types"
)

// ToolchainRoot exposes one owner-provisioned read-only toolchain directory.
// Name is an allowlisted role ("go" or "node"); its destination is fixed below
// driver.BuilderToolchainRoot. Callers can never select an arbitrary target.
type ToolchainRoot struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

func addToolchainRoots(cfg *driverexec.BwrapConfig, sb *types.Sandbox, roots []ToolchainRoot) error {
	if len(roots) == 0 {
		return nil
	}
	if cfg.ToolchainRoots == nil {
		cfg.ToolchainRoots = map[string]string{}
	}
	for _, root := range roots {
		if root.Name != "go" && root.Name != "node" {
			return fmt.Errorf("unsupported toolchain root role %q", root.Name)
		}
		if _, exists := cfg.ToolchainRoots[root.Name]; exists {
			return fmt.Errorf("toolchain root role %q is already mounted", root.Name)
		}
		if err := validateToolchainRootSource(sb, root.Source); err != nil {
			return err
		}
		target := driver.BuilderToolchainTarget(root.Name)
		for _, existing := range []string{driver.NamespaceWorkspacePath, sb.MergedDir, sb.LowerDir, sb.ProjectRoot, "/workspace-readonly", "/proc", "/dev"} {
			if existing != "" && (mountPathOverlap(target, existing) || mountPathOverlap(root.Source, existing)) {
				return fmt.Errorf("toolchain root overlaps workspace or runtime filesystem")
			}
		}
		for _, mask := range cfg.MaskPaths {
			if mountPathOverlap(target, mask) || mountPathOverlap(root.Source, mask) {
				return fmt.Errorf("toolchain root overlaps masked path")
			}
		}
		for _, file := range cfg.PolicyFiles {
			for _, path := range []string{file.Source, file.Target} {
				if mountPathOverlap(target, path) || mountPathOverlap(root.Source, path) {
					return fmt.Errorf("toolchain root overlaps a policy file")
				}
			}
		}
		for _, binds := range []map[string]string{cfg.ReadOnlyBinds, cfg.ReadWriteBinds} {
			for source, target2 := range binds {
				if mountPathOverlap(target, source) || mountPathOverlap(target, target2) ||
					mountPathOverlap(root.Source, source) || mountPathOverlap(root.Source, target2) {
					return fmt.Errorf("toolchain root overlaps an existing bind")
				}
			}
		}
		cfg.ToolchainRoots[root.Name] = root.Source
	}
	applyToolchainPathPrecedence(cfg)
	return nil
}

// applyToolchainPathPrecedence makes the provisioned toolchain binaries win
// over the isolation profile baseline (for example the host /usr/bin/go),
// without discarding any other profile PATH entries.
func applyToolchainPathPrecedence(cfg *driverexec.BwrapConfig) {
	if len(cfg.ToolchainRoots) == 0 {
		return
	}
	prefixes := make([]string, 0, 2)
	for _, role := range []string{"go", "node"} {
		if _, ok := cfg.ToolchainRoots[role]; ok {
			prefixes = append(prefixes, driver.BuilderToolchainTarget(role)+"/bin")
		}
	}
	seen := map[string]bool{}
	entries := make([]string, 0, len(prefixes)+4)
	add := func(list string) {
		for _, entry := range filepath.SplitList(list) {
			if entry == "" || seen[entry] {
				continue
			}
			seen[entry] = true
			entries = append(entries, entry)
		}
	}
	add(strings.Join(prefixes, string(os.PathListSeparator)))
	add(cfg.Env["PATH"])
	cfg.Env["PATH"] = strings.Join(entries, string(os.PathListSeparator))
}

func validateToolchainRootSource(sb *types.Sandbox, source string) error {
	if !filepath.IsAbs(source) || filepath.Clean(source) != source || source == "/" {
		return fmt.Errorf("toolchain root source must be a clean absolute path")
	}
	resolved, err := filepath.EvalSymlinks(source)
	if err != nil || resolved != source {
		return fmt.Errorf("toolchain root source must exist without symlink components")
	}
	info, err := os.Lstat(source)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("toolchain root source must be a directory")
	}
	roots := append([]string{sb.ProjectRoot}, sb.AuxiliaryRoots...)
	for _, root := range roots {
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			resolvedRoot = filepath.Clean(root)
		}
		rel, err := filepath.Rel(resolvedRoot, source)
		if err == nil && (rel == "." || (rel != ".." && filepath.IsLocal(rel))) {
			return nil
		}
	}
	return fmt.Errorf("toolchain root source must be below a registered root")
}

func mountPathOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == "/" || b == "/" {
		return filepath.IsAbs(a) && filepath.IsAbs(b)
	}
	return a == b || hasPathPrefix(a, b) || hasPathPrefix(b, a)
}

func hasPathPrefix(parent, child string) bool {
	prefix := parent + string(filepath.Separator)
	return len(child) > len(prefix) && child[:len(prefix)] == prefix
}
