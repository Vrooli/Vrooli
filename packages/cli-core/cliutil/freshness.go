package cliutil

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	sharedCLICoreFreshnessInput = "../../packages/cli-core"
	// Lifecycle atomically replaces the generated compatibility view when the
	// selected Proto artifact changes. Track its tiny stamp, not the large tree.
	sharedProtoArtifactFreshnessInput = "../../packages/proto/gen/.vrooli-proto-artifact.json"
)

func withSharedCLICoreFreshnessInput(inputs []string) []string {
	inputs = append([]string(nil), inputs...)
	contains := func(want string) bool {
		for _, input := range inputs {
			if input == want {
				return true
			}
		}
		return false
	}
	if !contains(sharedCLICoreFreshnessInput) {
		inputs = append(inputs, sharedCLICoreFreshnessInput)
	}
	if !contains(sharedProtoArtifactFreshnessInput) {
		inputs = append(inputs, sharedProtoArtifactFreshnessInput)
	}
	return inputs
}

// FreshnessSpec defines the exact source contract used to compute a CLI
// freshness fingerprint. Directory-discovered Go sources with embedded assets
// that conflict with exclusions are classified using the current toolchain
// environment. Callers building with a different target environment must pass
// compiler-discovered source files as explicit inputs, so those sources remain
// authoritative regardless of the ambient environment.
type FreshnessSpec struct {
	SourceRoot  string
	ContextRoot string
	Inputs      []string
	// literalInputs holds discovered compiler assets without glob interpretation.
	literalInputs []string
	// observer, when set, records every filesystem object the enumeration
	// consults so the result can carry a FreshnessWatch.
	observer  *freshnessObserver
	SkipFiles []string
	// SkipSuffixes excludes files whose slash-path ends with any listed suffix
	// from both the manifest and legacy fingerprint engines (e.g. "_test.go" so
	// test edits never mark a compiled artifact stale).
	SkipSuffixes []string
	// CaseInsensitive case-folds rel-path comparison in EvaluateFreshness so a
	// manifest recorded on a case-insensitive volume (NTFS, default APFS/HFS+)
	// matches the live input set even when the OS reports a different casing.
	// The lifecycle layer sets this from a capability-flagged volume probe; when
	// the probe is unavailable it stays false (case-sensitive — correctness-safe,
	// it can only over-report staleness, never merge two distinct files).
	CaseInsensitive bool
}

// ResolveFreshnessInputFiles enumerates the canonical input set without hashing
// or writing a manifest. Returned paths are absolute; callers choose their own
// portable root. Reuse the build enumerator so outputs and excluded files cannot
// leak into downstream validation identities.
func ResolveFreshnessInputFiles(spec FreshnessSpec) ([]string, error) {
	entries, err := statFreshnessInputs(spec)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, entry.abs)
	}
	slices.Sort(paths)
	return paths, nil
}

// GoModuleInstallerArgs returns the canonical cli-installer invocation for a
// Go-module CLI. Callers execute it with their cli-core directory as Cmd.Dir.
// Keeping argument construction here prevents scenario, resource, and
// api-core source installs from drifting apart.
func GoModuleInstallerArgs(modulePath, manifestPath, binaryName, installDir string, spec FreshnessSpec) []string {
	args := []string{"run", "./cmd/cli-installer", "--module", modulePath, "--name", binaryName, "--install-dir", installDir, "--quiet"}
	if strings.TrimSpace(manifestPath) != "" {
		args = append(args, "--manifest", manifestPath)
	}
	if strings.TrimSpace(spec.ContextRoot) != "" && filepath.Clean(spec.ContextRoot) != filepath.Clean(modulePath) {
		args = append(args, "--context-root", spec.ContextRoot)
	}
	for _, input := range trimNonEmpty(spec.Inputs) {
		args = append(args, "--freshness-input", input)
	}
	return args
}

// CanonicalScenarioGoModuleFreshnessSpec returns the freshness contract used by
// cli-core's NewStandardScenarioApp (SourceContextPath="..", FreshnessInputs=
// ["<moduleDir>/**", ".vrooli/service.json", "../../packages/cli-core",
// "../../packages/proto/gen/.vrooli-proto-artifact.json"]).
// Both the installer and the runtime StaleChecker must use this same spec to
// produce matching fingerprints, otherwise the installed binary is perpetually
// considered stale.
//
// scenarioRoot is the absolute path to the scenario directory (one level above
// the module). modulePath is the absolute path to the CLI's Go module. Custom
// inputs extend the default while preserving the shared cli-core input: a
// custom manifest must not make a CLI blind to changes in the code that builds
// and runs it. Local replace targets the CLI imports are appended by
// WithGoReplaceFreshnessInputs.
func CanonicalScenarioGoModuleFreshnessSpec(scenarioRoot, modulePath, binaryName string, customInputs []string) FreshnessSpec {
	moduleDir := strings.TrimSpace(filepath.Base(modulePath))
	if moduleDir == "" || moduleDir == "." || moduleDir == string(filepath.Separator) {
		moduleDir = "cli"
	}
	inputs := []string{moduleDir + "/**", ".vrooli/service.json", sharedCLICoreFreshnessInput, sharedProtoArtifactFreshnessInput}
	if trimmed := trimNonEmpty(customInputs); len(trimmed) > 0 {
		inputs = withSharedCLICoreFreshnessInput(trimmed)
	}
	return WithGoReplaceFreshnessInputs(FreshnessSpec{
		SourceRoot:  modulePath,
		ContextRoot: scenarioRoot,
		Inputs:      inputs,
		SkipFiles:   []string{InstalledExecutableName(binaryName)},
	})
}

// CanonicalResourceGoModuleFreshnessSpec returns the freshness contract used
// by cli-core's NewResourceApp (SourceContextPath="..", FreshnessInputs=
// ["<moduleDir>/**", "resource.json", "../../packages/cli-core",
// "../../packages/proto/gen/.vrooli-proto-artifact.json"]). See
// CanonicalScenarioGoModuleFreshnessSpec.
func CanonicalResourceGoModuleFreshnessSpec(resourceRoot, modulePath, binaryName string, customInputs []string) FreshnessSpec {
	moduleDir := strings.TrimSpace(filepath.Base(modulePath))
	if moduleDir == "" || moduleDir == "." || moduleDir == string(filepath.Separator) {
		moduleDir = "cli"
	}
	inputs := []string{moduleDir + "/**", "resource.json", sharedCLICoreFreshnessInput, sharedProtoArtifactFreshnessInput}
	if trimmed := trimNonEmpty(customInputs); len(trimmed) > 0 {
		inputs = withSharedCLICoreFreshnessInput(trimmed)
	}
	return WithGoReplaceFreshnessInputs(FreshnessSpec{
		SourceRoot:  modulePath,
		ContextRoot: resourceRoot,
		Inputs:      inputs,
		SkipFiles:   []string{InstalledExecutableName(binaryName)},
	})
}

// ComputeFreshnessFingerprint computes a deterministic fingerprint from one
// canonical freshness contract. When Inputs are declared, they are resolved
// from ContextRoot. Otherwise the entire SourceRoot is fingerprinted.
func ComputeFreshnessFingerprint(spec FreshnessSpec) (string, error) {
	sourceRoot := filepath.Clean(strings.TrimSpace(spec.SourceRoot))
	if sourceRoot == "" {
		return "", fmt.Errorf("freshness source root must not be empty")
	}

	// Keep the legacy fingerprint API on the same enumeration and exclusion
	// path as the manifest engine. This prevents the installed-CLI checker from
	// quietly becoming a second freshness implementation.
	entries, err := collectFreshnessEntries(FreshnessSpec{
		SourceRoot:   sourceRoot,
		ContextRoot:  spec.ContextRoot,
		Inputs:       spec.Inputs,
		SkipFiles:    spec.SkipFiles,
		SkipSuffixes: spec.SkipSuffixes,
	})
	if err != nil {
		return "", err
	}
	return aggregateManifestDigest(entries, nil), nil
}

func trimNonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, value)
	}
	return out
}

// InstalledExecutableName converts a logical command into the installed filename.
// Explicit output paths remain the caller's choice.
func InstalledExecutableName(name string) string {
	if runtime.GOOS == "windows" && name != "" && !strings.EqualFold(filepath.Ext(name), ".exe") {
		return name + ".exe"
	}
	return name
}
