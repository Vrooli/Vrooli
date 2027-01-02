package bundle

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"scenario-to-cloud/apierrors"
)

// moduleReplace is one filesystem `replace` directive read from a go.mod.
type moduleReplace struct {
	// Module is the module path on the left of the arrow.
	Module string
	// Target is the filesystem path on the right of the arrow, exactly as
	// written (Go resolves it relative to the module directory).
	Target string
	// Line is the 1-based source line, so a refusal points at the directive.
	Line int
}

// workspaceClosureGap is one local replace target the bundle does not ship.
type workspaceClosureGap struct {
	// Module is the workspace module that declares the replace.
	Module string `json:"module"`
	// Replaced is the module path the replace names (the missing module).
	Replaced string `json:"replaced_module"`
	// Target is the replace target as written in the go.mod.
	Target string `json:"replace_target"`
	// Resolved is the repository-relative directory the target resolves to.
	Resolved string `json:"resolved_target,omitempty"`
	// Line is the 1-based line of the directive.
	Line int `json:"line"`
	// Reason states why the target is not in the bundle.
	Reason string `json:"reason"`
}

// VerifyWorkspaceModuleClosure proves the bundle's Go workspace is loadable by
// a target that has nothing but the bundle.
//
// The generated go.work puts every module found under the bundle's include
// roots into one workspace, and Go applies the `replace` directives of every
// workspace module. A filesystem replace whose target the bundle does not ship
// therefore breaks *every* Go build in the release, not only the module that
// declares it. That is exactly how a release whose closure dropped
// `vrooli-bridge` reached step 9 on a live target and died with
// "reading ../../scenarios/vrooli-bridge/api/go.mod: no such file or
// directory" while rebuilding the target's own CLI. Refusing here turns that
// class into a build-time error on the control plane.
//
// A refusal is a typed manifest_invalid naming every missing module, the
// module that requires it, the replace target and why it is absent.
func VerifyWorkspaceModuleClosure(repoRoot string, spec MiniBundleSpec) error {
	moduleDirs, err := discoverGoModDirs(repoRoot, spec.IncludeRoots, spec.Excludes)
	if err != nil {
		return err
	}
	gaps := []workspaceClosureGap{}
	for _, moduleDir := range moduleDirs {
		found, err := moduleClosureGaps(repoRoot, spec, moduleDir)
		if err != nil {
			return err
		}
		gaps = append(gaps, found...)
	}
	if len(gaps) == 0 {
		return nil
	}
	return workspaceClosureError(gaps)
}

// moduleClosureGaps checks every filesystem replace declared by one workspace
// module against what the bundle actually ships.
func moduleClosureGaps(repoRoot string, spec MiniBundleSpec, moduleDir string) ([]workspaceClosureGap, error) {
	contents, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(moduleDir), "go.mod"))
	if err != nil {
		return nil, fmt.Errorf("read %s/go.mod: %w", moduleDir, err)
	}
	gaps := []workspaceClosureGap{}
	for _, replace := range parseLocalReplaces(string(contents)) {
		resolved := resolveReplaceTarget(moduleDir, replace.Target)
		gap := workspaceClosureGap{
			Module: moduleDir, Replaced: replace.Module, Target: replace.Target,
			Resolved: resolved, Line: replace.Line,
		}
		switch {
		case filepath.IsAbs(replace.Target) || resolved == ".." || strings.HasPrefix(resolved, "../"):
			gap.Reason = "the replace target is outside the repository, so no bundle can contain it"
		case !dirExists(filepath.Join(repoRoot, filepath.FromSlash(resolved))):
			gap.Reason = "the replace target does not exist in the repository"
		case !fileExists(filepath.Join(repoRoot, filepath.FromSlash(resolved), "go.mod")):
			gap.Reason = "the replace target is not a Go module (no go.mod)"
		case !bundleIncludesModuleDir(spec, resolved):
			gap.Reason = "the replace target is outside the bundle's include roots or excluded"
		default:
			continue
		}
		gaps = append(gaps, gap)
	}
	return gaps, nil
}

// resolveReplaceTarget resolves a filesystem replace target the way the Go
// toolchain does: relative to the directory holding the go.mod that declares
// it. An absolute target is returned unchanged, because joining it would
// silently make it look repository-relative.
func resolveReplaceTarget(moduleDir, target string) string {
	if filepath.IsAbs(target) {
		return filepath.ToSlash(filepath.Clean(target))
	}
	return filepath.ToSlash(filepath.Clean(filepath.Join(filepath.FromSlash(moduleDir), filepath.FromSlash(target))))
}

// bundleIncludesModuleDir reports whether the module rooted at rel reaches the
// bundle: its go.mod must. The repository root is a module too and the bundle
// carries it as the go.mod file root rather than a directory root, so "." is
// satisfied exactly when that file root is.
func bundleIncludesModuleDir(spec MiniBundleSpec, rel string) bool {
	if rel == "." {
		return bundleIncludesDir(spec, "go.mod")
	}
	return bundleIncludesDir(spec, rel) && !IsExcluded(rel+"/go.mod", spec.Excludes)
}

// bundleIncludesDir reports whether a repository-relative path reaches the
// bundle: it must sit under an include root and not be excluded.
func bundleIncludesDir(spec MiniBundleSpec, rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return false
	}
	if IsExcluded(rel, spec.Excludes) {
		return false
	}
	for _, root := range spec.IncludeRoots {
		root = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(root)), "./")
		if root == "" || root == "." {
			continue
		}
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return true
		}
	}
	return false
}

func workspaceClosureError(gaps []workspaceClosureGap) error {
	sort.Slice(gaps, func(i, j int) bool {
		if gaps[i].Replaced != gaps[j].Replaced {
			return gaps[i].Replaced < gaps[j].Replaced
		}
		if gaps[i].Module != gaps[j].Module {
			return gaps[i].Module < gaps[j].Module
		}
		return gaps[i].Line < gaps[j].Line
	})
	names := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		names = append(names, gap.Replaced)
	}
	names = sortedUniqueStrings(names)
	message := fmt.Sprintf(
		"bundle Go workspace is not self-consistent: %d local replace target(s) are missing from the bundle (%s); every Go build in the release loads the workspace, so the release cannot be built on the target. Add the owning scenario or package to the manifest's bundle closure, or remove the replace.",
		len(gaps), strings.Join(names, ", "))
	return apierrors.New(apierrors.CodeManifestInvalid, message).
		WithDetail("missing_modules", names).
		WithDetail("workspace_gaps", gaps)
}

func sortedUniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// parseLocalReplaces reads the filesystem replace directives of one go.mod.
// Module-path replaces (a version or another module path on the right) are
// ignored: they resolve through the module cache, not through the bundle.
func parseLocalReplaces(contents string) []moduleReplace {
	replaces := []moduleReplace{}
	inBlock := false
	for index, raw := range strings.Split(contents, "\n") {
		line := strings.TrimSpace(stripGoModComment(raw))
		if line == "" {
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
		} else {
			if !strings.HasPrefix(line, "replace") {
				continue
			}
			rest := strings.TrimSpace(strings.TrimPrefix(line, "replace"))
			if rest == "(" {
				inBlock = true
				continue
			}
			if rest == "" {
				continue
			}
			line = rest
		}
		left, right, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		target := firstField(right)
		if !isLocalReplaceTarget(target) {
			continue
		}
		replaces = append(replaces, moduleReplace{Module: firstField(left), Target: target, Line: index + 1})
	}
	return replaces
}

func stripGoModComment(line string) string {
	if index := strings.Index(line, "//"); index >= 0 {
		return line[:index]
	}
	return line
}

func firstField(value string) string {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// isLocalReplaceTarget applies the Go rule for a filesystem replace: the
// target is a local path only when it is absolute or begins with ./ or ../.
func isLocalReplaceTarget(target string) bool {
	switch {
	case target == "":
		return false
	case target == "." || target == "..":
		return true
	case strings.HasPrefix(target, "./"), strings.HasPrefix(target, "../"):
		return true
	default:
		return filepath.IsAbs(target)
	}
}
