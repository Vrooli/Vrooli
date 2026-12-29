package lifecycle

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	freshnessNodeModules = "node_modules"
)

const (
	freshnessDist = "dist"
	freshnessTrue = "true"
)

type installDigestRecord struct {
	Digest string `json:"digest"`
}

// installNeeded is the builder-declared install gate. It hashes the declared
// inputs, governed shared-package outputs, and the builder's marker; output
// freshness remains owned by the existing artifact freshness engine.
func installNeeded(repoRoot, root string, component scenario.Component, spec BuilderSpec, probeDeps ...*hostProbeDeps) (bool, string, error) {
	if len(spec.Install) == 0 {
		return false, "", nil
	}
	if len(spec.InstallInputs) == 0 {
		return true, "builder declares no install inputs", nil
	}
	digest, err := installInputsDigest(repoRoot, root, component, spec, probeDeps...)
	if err != nil {
		return true, "unable to digest install inputs", err
	}
	buildDir := component.Build.Dir
	if strings.TrimSpace(buildDir) == "" {
		buildDir = "."
	}
	if spec.InstallStateFile != "" {
		if _, err := os.Stat(filepath.Join(root, buildDir, filepath.FromSlash(spec.InstallStateFile))); err != nil {
			return true, "install state marker missing", nil
		}
	}
	statePath := installDigestPath(root, component, spec)
	data, err := os.ReadFile(statePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return true, "install digest missing", nil
		}
		return true, "install digest unreadable", err
	}
	var record installDigestRecord
	if err := json.Unmarshal(data, &record); err != nil || record.Digest != digest {
		return true, "install inputs changed", nil
	}
	if spec.FollowsWorkspaceFileDeps {
		if gap, incomplete := incompleteSharedPackageInstall(repoRoot, filepath.Join(root, buildDir)); incomplete {
			return true, gap, nil
		}
	}
	return false, "install inputs unchanged", nil
}

// A pnpm file dependency is a snapshot. Matching install inputs alone
// cannot establish that the snapshot contains the outputs this UI needs.
func incompleteSharedPackageInstall(repoRoot, uiDir string) (string, bool) {
	dependencies, err := sharedPackageDependencies(repoRoot, filepath.Join(uiDir, "package.json"))
	if err != nil {
		return "", false
	}
	for _, dependency := range dependencies {
		installed := filepath.Join(uiDir, freshnessNodeModules, filepath.FromSlash(dependency.Name))
		if missing := missingRuntimeDependency(dependency.ConsumerRoot, installed); missing != "" {
			return fmt.Sprintf("installed %s cannot resolve %s", dependency.Name, missing), true
		}
		if gap := missingInstalledOutput(repoRoot, uiDir, dependency, installed); gap != "" {
			return fmt.Sprintf("installed %s is missing or stale %s", dependency.Name, filepath.ToSlash(gap)), true
		}
	}
	return "", false
}

func missingInstalledOutput(repoRoot, uiDir string, dependency sharedPackageDependency, installed string) string {
	source := dependency.ConsumerRoot
	if len(dependency.Package.Manifest.Package.GeneratedOutputs) > 0 {
		// A new import can introduce a whole directory. Follow the canonical
		// imports even if the installed copy does not contain the directory.
		if files, ok := generatedConsumerFiles(repoRoot, uiDir, dependency.Name, source, defaultHostProbeDeps()); ok {
			for _, file := range files {
				if installedOutputDiffers(source, installed, file) {
					return file
				}
			}
			return ""
		}
	}
	if _, err := os.Stat(installed); err != nil {
		return ""
	}
	for _, command := range slices.Concat(dependency.Generation, dependency.Build) {
		files, err := declaredOutputFiles(dependency.Root, command.Outputs)
		if err != nil {
			continue
		}
		for _, file := range files {
			rel, err := filepath.Rel(source, file)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			// pnpm's install marker belongs to the package's build tree.
			if rel == filepath.Join(freshnessNodeModules, ".modules.yaml") {
				continue
			}
			// Build-only directories need not ship with the package.
			if _, err := os.Stat(filepath.Dir(filepath.Join(installed, rel))); err != nil {
				continue
			}
			if installedOutputDiffers(source, installed, rel) {
				return rel
			}
		}
	}
	return ""
}

// A file: package can have current hardlinked outputs but an old pnpm
// dependency tree. Node starts lookup at the real package location.
func missingRuntimeDependency(root, installed string) string {
	var manifest struct {
		Dependencies         map[string]string
		OptionalDependencies map[string]string
	}
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(installed)
	if err != nil {
		return ""
	}
	for name := range manifest.Dependencies {
		if _, optional := manifest.OptionalDependencies[name]; optional || !filepath.IsLocal(name) {
			continue
		}
		for dir := real; ; dir = filepath.Dir(dir) {
			if filepath.Base(dir) != freshnessNodeModules {
				if _, err := os.Stat(filepath.Join(dir, freshnessNodeModules, name, "package.json")); err == nil {
					break
				}
			}
			if dir == filepath.Dir(dir) {
				return name
			}
		}
	}
	return ""
}

// installedOutputDiffers reports whether an installed copy no longer matches the
// package's output. A hard-linked copy (the same inode) always matches; once a
// package build detaches its outputs (packagegov.DetachShippedFiles) the copy
// keeps the old inode and is compared by size, then content.
func installedOutputDiffers(source, installed, relative string) bool {
	canonicalPath := filepath.Join(source, relative)
	copiedPath := filepath.Join(installed, relative)
	canonical, canonicalErr := os.Stat(canonicalPath)
	copied, copiedErr := os.Stat(copiedPath)
	if canonicalErr != nil || copiedErr != nil {
		return true
	}
	if os.SameFile(canonical, copied) {
		return false
	}
	if canonical.Size() != copied.Size() {
		return true
	}
	want, err := os.ReadFile(canonicalPath)
	if err != nil {
		return true
	}
	got, err := os.ReadFile(copiedPath)
	if err != nil {
		return true
	}
	return !bytes.Equal(want, got)
}

func recordInstallDigest(repoRoot, root string, component scenario.Component, spec BuilderSpec, probeDeps ...*hostProbeDeps) error {
	if len(spec.InstallInputs) == 0 {
		return nil
	}
	if spec.FollowsWorkspaceFileDeps {
		if gap, incomplete := incompleteSharedPackageInstall(repoRoot, filepath.Join(root, component.Build.Dir)); incomplete {
			return fmt.Errorf("dependency install incomplete: %s", gap)
		}
	}
	digest, err := installInputsDigest(repoRoot, root, component, spec, probeDeps...)
	if err != nil {
		return err
	}
	path := installDigestPath(root, component, spec)
	if err := os.MkdirAll(filepath.Dir(path), tuning.PermDir); err != nil {
		return err
	}
	data, err := json.Marshal(installDigestRecord{Digest: digest})
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, tuning.PermFile)
}

func installDigestPath(root string, component scenario.Component, spec BuilderSpec) string {
	dir := component.Build.Dir
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	name := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(spec.Kind)
	return filepath.Join(root, dir, ".vrooli-install-"+name+".json")
}

func installInputsDigest(repoRoot, root string, component scenario.Component, spec BuilderSpec, probeDeps ...*hostProbeDeps) (string, error) {
	dir := component.Build.Dir
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	type inputFile struct{ path string }
	files := make([]inputFile, 0)
	for _, pattern := range spec.InstallInputs {
		matches, err := filepath.Glob(filepath.Join(root, dir, filepath.FromSlash(pattern)))
		if err != nil {
			return "", err
		}
		if len(matches) == 0 {
			files = append(files, inputFile{path: "missing:" + pattern})
			continue
		}
		for _, match := range matches {
			info, statErr := os.Stat(match)
			if statErr != nil {
				return "", statErr
			}
			if info.Mode().IsRegular() {
				files = append(files, inputFile{path: match})
			}
		}
	}
	if spec.FollowsWorkspaceFileDeps {
		var deps *hostProbeDeps
		if len(probeDeps) > 0 {
			deps = probeDeps[0]
		}
		for name, digest := range sharedPackageFreshnessKeyInputs(repoRoot, filepath.Join(root, dir), deps) {
			files = append(files, inputFile{path: "shared-package:" + name + "=" + digest})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	hash := sha256.New()
	// Bind the sidecar to the install operation as well as its input bytes.
	// The prefix intentionally makes records from older readers miss: they
	// cannot know whether a newer builder changed the install semantics.
	contract, err := json.Marshal(struct {
		Version                  int
		Install                  []string
		InstallInputs            []string
		InstallStateFile         string
		Environment              map[string]string
		FollowsWorkspaceFileDeps bool
	}{1, spec.Install, spec.InstallInputs, spec.InstallStateFile, spec.Environment, spec.FollowsWorkspaceFileDeps})
	if err != nil {
		return "", err
	}
	_, _ = fmt.Fprintf(hash, "install-contract:%d:", len(contract))
	_, _ = hash.Write(contract)
	for _, file := range files {
		if strings.HasPrefix(file.path, "missing:") {
			_, _ = fmt.Fprintf(hash, "%s\x00missing\x00", file.path)
			continue
		}
		if strings.HasPrefix(file.path, "shared-package:") {
			_, _ = fmt.Fprintf(hash, "%s\x00", file.path)
			continue
		}
		data, err := os.ReadFile(file.path)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(filepath.Join(root, dir), file.path)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(hash, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
		_, _ = hash.Write(data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// artifactFreshness binds a single build artifact to the content-fingerprint
// contract used to decide whether it is stale. The recorded manifest lives at
// ManifestPath; KeyInputs carries the non-file build inputs (toolchain version,
// NODE_ENV) folded into the digest so an identical source tree built under a
// different toolchain/env still reads as stale.
type artifactFreshness struct {
	Target       string
	ArtifactPath string
	ManifestPath string
	Spec         cliutil.FreshnessSpec
	KeyInputs    map[string]string
	CheckType    string
}

// FreshnessCheckResult is one artifact's freshness verdict within a
// FreshnessReport.
type FreshnessCheckResult struct {
	CheckType string // "binaries" | "ui-bundle"
	Target    string // artifact target path (as declared in the check)
	Stale     bool
	Cause     string // machine cause, e.g. "content changed" / "source newer" / "missing artifact"
	File      string // offending input (rel path) or target, when known
}

// FreshnessDependencyPolicy reports the resolved freshness_policy for one
// declared scenario dependency edge — the answer to "if this dep is stale, will
// it be restarted?". The value is the normalized per-edge policy; runtime
// arbitration may further reduce disruption when other live consumers exist.
type FreshnessDependencyPolicy struct {
	Name   string
	Policy string
}

// FreshnessReport is the structured answer to "is this scenario's build fresh,
// and if not, why?" — the data behind `vrooli scenario freshness`.
type FreshnessReport struct {
	Scenario     string
	Stale        bool
	Checks       []FreshnessCheckResult
	Dependencies []FreshnessDependencyPolicy
	Inputs       *FreshnessInputs
}

// FreshnessInputs exposes the existing lifecycle input resolver to validation
// consumers. Paths are repository-relative; build keys are component-qualified.
type FreshnessInputs struct {
	Paths     []string
	BuildKeys map[string]string
}

func (r *Runner) FreshnessInputsByName(name, customPath string) (FreshnessReport, error) {
	return r.FreshnessInputsByNameContext(context.Background(), name, customPath)
}

// FreshnessInputsByNameContext resolves build inputs until the request is
// canceled. API callers should propagate their request context so abandoned
// validation reads do not keep enumerating source trees or running go list.
func (r *Runner) FreshnessInputsByNameContext(ctx context.Context, name, customPath string) (FreshnessReport, error) {
	if err := ctx.Err(); err != nil {
		return FreshnessReport{}, err
	}
	item, err := r.loadScenario(name, customPath)
	if err != nil {
		return FreshnessReport{}, err
	}
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return FreshnessReport{}, err
	}
	return r.freshnessInputsContext(ctx, item, r.scenarioHostProbeDeps(item), buildEnv)
}

func (r *Runner) freshnessInputs(item scenario.Scenario, deps hostProbeDeps) (FreshnessReport, error) {
	ctx := context.Background()
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return FreshnessReport{}, err
	}
	return r.freshnessInputsContext(ctx, item, deps, buildEnv)
}

func (r *Runner) freshnessInputsContext(ctx context.Context, item scenario.Scenario, deps hostProbeDeps, buildEnv map[string]string) (FreshnessReport, error) {
	inputs := &FreshnessInputs{BuildKeys: map[string]string{}}
	seen := map[string]bool{}
	for name, component := range item.Manifest.Components {
		if err := ctx.Err(); err != nil {
			return FreshnessReport{}, err
		}
		artifacts, err := componentFreshnessArtifactsForItemWithBuildEnv(ctx, r.Root, item, name, component, deps, buildEnv)
		if err != nil {
			return FreshnessReport{}, fmt.Errorf("component %s inputs: %w", name, err)
		}
		for index, artifact := range artifacts {
			if err := ctx.Err(); err != nil {
				return FreshnessReport{}, err
			}
			paths, err := cliutil.ResolveFreshnessInputFiles(artifact.Spec)
			if err != nil {
				return FreshnessReport{}, fmt.Errorf("component %s input enumeration: %w", name, err)
			}
			for _, path := range paths {
				if filepath.IsAbs(path) {
					path, err = filepath.Rel(r.Root, path)
					if err != nil {
						return FreshnessReport{}, err
					}
				}
				path = filepath.ToSlash(filepath.Clean(path))
				if path == ".." || strings.HasPrefix(path, "../") {
					return FreshnessReport{}, fmt.Errorf("component %s input escapes repository: %s", name, path)
				}
				if !seen[path] {
					inputs.Paths = append(inputs.Paths, path)
					seen[path] = true
				}
			}
			// Keep primary keys compatible and qualify each extra output. A
			// second target cannot replace the evidence for the first.
			prefix := name + "/"
			if index > 0 {
				prefix += "outputs/" + artifact.Target + "/"
			}
			for key, value := range artifact.KeyInputs {
				inputs.BuildKeys[prefix+key] = value
			}
		}
	}
	slices.Sort(inputs.Paths)
	return FreshnessReport{Scenario: item.Slug, Inputs: inputs}, nil
}

// FreshnessReport evaluates every freshness check (binaries/ui-bundle) of a
// scenario and returns the per-artifact verdicts, plus the resolved
// freshness_policy of each declared scenario dependency. It mirrors the engine
// the lifecycle uses to decide rebuild/restart, so `--explain` is a faithful
// account of why a dependency would (or would not) be disrupted. Like the start
// path it opportunistically stamps a manifest for an already-fresh artifact that
// has none yet (one-time, self-healing adoption).
// FreshnessReportByName resolves a scenario by name (optionally from customPath)
// and returns its freshness report. It is the entry point used by the
// `vrooli scenario freshness` CLI command.
func (r *Runner) FreshnessReportByName(name, customPath string) (FreshnessReport, error) {
	return r.FreshnessReportByNameContext(context.Background(), name, customPath)
}

// FreshnessReportByNameContext evaluates a scenario's artifact verdicts while
// honoring caller cancellation from discovery through manifest evaluation.
func (r *Runner) FreshnessReportByNameContext(ctx context.Context, name, customPath string) (FreshnessReport, error) {
	if err := ctx.Err(); err != nil {
		return FreshnessReport{}, err
	}
	item, err := r.loadScenario(name, customPath)
	if err != nil {
		return FreshnessReport{}, err
	}
	return r.FreshnessReportContext(ctx, item)
}

func (r *Runner) FreshnessReport(item scenario.Scenario) (FreshnessReport, error) {
	return r.FreshnessReportContext(context.Background(), item)
}

func (r *Runner) FreshnessReportContext(ctx context.Context, item scenario.Scenario) (FreshnessReport, error) {
	if err := ctx.Err(); err != nil {
		return FreshnessReport{}, err
	}
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return FreshnessReport{}, err
	}
	report := FreshnessReport{Scenario: item.Slug}
	deps := r.scenarioHostProbeDeps(item)

	componentNames := make([]string, 0, len(item.Manifest.Components))
	for name := range item.Manifest.Components {
		componentNames = append(componentNames, name)
	}
	slices.Sort(componentNames)
	for _, name := range componentNames {
		if err := ctx.Err(); err != nil {
			return FreshnessReport{}, err
		}
		component := item.Manifest.Components[name]
		artifacts, err := componentFreshnessArtifactsForItemWithBuildEnv(ctx, r.Root, item, name, component, deps, buildEnv)
		if err != nil {
			return FreshnessReport{}, fmt.Errorf("component %s freshness: %w", name, err)
		}
		for _, artifact := range artifacts {
			verdict, err := r.evaluateArtifactFreshnessContext(ctx, artifact, deps)
			if err != nil {
				return FreshnessReport{}, err
			}
			if verdict.needsWatchUpgrade {
				if err := ctx.Err(); err != nil {
					return FreshnessReport{}, err
				}
				// Recheck only legacy receipts in case another writer upgraded one.
				// This is a metadata-only migration: the artifact has already
				// proved fresh, so do not rebuild it, but pay the one-time full
				// hash cost so subsequent gates can confirm it from the watch.
				if manifest, ok, readErr := cliutil.ReadFreshnessManifest(artifact.ManifestPath); readErr == nil && ok && !manifest.WatchRecorded && len(manifest.Files) > 0 {
					if stampErr := r.stampArtifactFreshness(artifact); stampErr != nil {
						return FreshnessReport{}, fmt.Errorf("upgrade freshness manifest %s: %w", artifact.Target, stampErr)
					}
				}
			}
			report.appendVerdict(component.Build.Kind, verdict)
		}
	}

	for name, dep := range item.Manifest.Dependencies.Scenarios {
		report.Dependencies = append(report.Dependencies, FreshnessDependencyPolicy{
			Name:   name,
			Policy: dep.NormalizedFreshnessPolicy(),
		})
	}
	sort.Slice(report.Dependencies, func(i, j int) bool { return report.Dependencies[i].Name < report.Dependencies[j].Name })

	return report, nil
}

func (report *FreshnessReport) appendVerdict(checkType string, verdict artifactVerdict) {
	if verdict.Stale {
		report.Stale = true
	}
	report.Checks = append(report.Checks, FreshnessCheckResult{
		CheckType: checkType,
		Target:    verdict.Target,
		Stale:     verdict.Stale,
		Cause:     verdict.Cause,
		File:      verdict.File,
	})
}

func (r *Runner) stampComponentFreshness(item scenario.Scenario, name string) error {
	component, ok := item.Manifest.Components[name]
	if !ok {
		return nil
	}
	return r.stampComponentFreshnessWithDeps(item, name, component, r.scenarioHostProbeDeps(item))
}
