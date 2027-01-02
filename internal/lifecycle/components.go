package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/buildflags"
	"github.com/vrooli/vrooli/internal/fsx"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	goModuleMemoryReservation = 394 << 20
	pnpmMemoryReservation     = 752 << 20
	componentPlaceholderEnd   = 2
)

// BuilderSpec is the declarative build contract shared by Tier 1 freshness,
// setup derivation, and later Tier 2 projection. Command slices are argv
// templates; the registry never invokes them by itself.
type BuilderSpec struct {
	Kind            string
	Inputs          []string
	SkipSuffixes    []string
	DigestKeys      []string
	KeyResolver     string
	ClosureResolver string
	DefaultOutput   string
	Environment     map[string]string
	Install         []string
	// InstallInputs are build-dir-relative files/globs whose content digest
	// controls whether Install must run. Empty means always install.
	InstallInputs []string
	// SharedSourceInstallSafe marks an install that may refresh its external
	// cache while another scenario variant serves from the same source tree.
	// It does not relax staged-output, setup-step, or install-error admission.
	SharedSourceInstallSafe bool
	// InstallStateFile is a builder-owned marker proving the install completed.
	// Empty means the lifecycle uses its sidecar digest marker only.
	InstallStateFile string
	// MemoryReservationBytes is the conservative peak reservation used by
	// dependency fan-out admission. Zero uses the global fallback budget.
	MemoryReservationBytes int64
	// StagedOutput requests an atomic replacement of the declared artifact.
	// StageArgs are appended to BuildArgv with {stage_output_dir} expanded.
	StagedOutput bool
	StageArgs    []string
	// StageDirectory means the declared output is a directory artifact (for
	// example a Vite dist tree) even when the manifest names a file inside it.
	StageDirectory bool
	Build          []string
	// ProfileBuild is the perf-build channel argv, selected when
	// VROOLI_BUILD_MODE=profile. Empty means the builder has no separate
	// channel and Build is used for every mode. Keeping the channel as its
	// own argv is what lets the selection stay a Go decision instead of a
	// shell conditional inside a package script — see BuildArgv.
	ProfileBuild             []string
	FollowsWorkspaceFileDeps bool
	Reserved                 bool
}

// componentRoleAsset marks a build-only component: setup installs, builds and
// fingerprints its artifact, another component serves it, and the lifecycle
// never launches it (for example a Vite bundle that a Go UI server serves).
const componentRoleAsset = "asset"

func isAssetComponent(component scenario.Component) bool {
	return component.Role == componentRoleAsset
}

// BuildModeEnvVar names the perf-build channel selector. performance-health's
// capture path sets it on `vrooli scenario restart` so a profile bundle is
// produced through the standard lifecycle.
const BuildModeEnvVar = "VROOLI_BUILD_MODE"

// buildModeProfile is the only recognised non-default channel. An unrecognised
// value falls back to the default build rather than selecting a package script
// that is not guaranteed to exist.
const buildModeProfile = "profile"

const goModuleDefaultOutput = "{dir}/{scenario}-api{{ext}}"

const closureResolverGoList = "go_list"

var builderRegistry = map[string]BuilderSpec{
	"go_module": {
		Kind:                    "go_module",
		Inputs:                  []string{"**/*.go", "go.mod", "go.sum"},
		KeyResolver:             "go_env",
		DigestKeys:              []string{"toolchain", "goos", "goarch", "cgo_enabled", "goamd64", "goarm", "goflags"},
		ClosureResolver:         closureResolverGoList,
		DefaultOutput:           goModuleDefaultOutput,
		Environment:             map[string]string{"GOWORK": "off"},
		Install:                 []string{"go", "mod", "download"},
		InstallInputs:           []string{"go.mod", "go.sum"},
		SharedSourceInstallSafe: true,
		MemoryReservationBytes:  goModuleMemoryReservation,
		StagedOutput:            true,
		Build:                   goModuleBuildArgv(),
	},
	"pnpm_vite": {
		Kind:                     "pnpm_vite",
		Inputs:                   []string{"{src}/**", "public/**", "package.json", "vite.config.*", "tsconfig.json", "index.html"},
		KeyResolver:              "node",
		DigestKeys:               []string{"NODE_ENV", "node_major", "build_mode"},
		DefaultOutput:            "{dir}/dist/index.html",
		Install:                  []string{"pnpm", "install", "--ignore-workspace"},
		InstallInputs:            []string{"package.json", "pnpm-lock.yaml"},
		InstallStateFile:         "node_modules/.modules.yaml",
		MemoryReservationBytes:   pnpmMemoryReservation,
		StagedOutput:             true,
		StageDirectory:           true,
		StageArgs:                []string{"--outDir", "{stage_output_dir}"},
		Build:                    []string{"pnpm", "run", "build"},
		ProfileBuild:             []string{"pnpm", "run", "build:profile"},
		FollowsWorkspaceFileDeps: true,
	},
	// The authoring profile builds a separate static snapshot from current
	// library sources. It never replaces the certified production output.
	"pnpm_vite_preview": {
		Kind: "pnpm_vite_preview",
		Inputs: []string{
			"{src}/**", "public/**", "scripts/**", "../library/**", "../api/handlers/preview/assets/**",
			"package.json", "vite.config.*", "tsconfig.json", "postcss.config.*", "tailwind.config.*", "index.html",
		},
		KeyResolver:      "node",
		DigestKeys:       []string{"NODE_ENV", "node_major"},
		DefaultOutput:    "{dir}/node_modules/.cache/vrooli-preview-{variant}/index.html",
		Install:          []string{"pnpm", "install", "--ignore-workspace"},
		InstallInputs:    []string{"package.json", "pnpm-lock.yaml"},
		InstallStateFile: "node_modules/.modules.yaml",
		// A cold authoring build compiles the library sources with the UI
		// and reaches 1.5 GiB in Vite alone, before esbuild and pnpm.
		MemoryReservationBytes:   2 << 30,
		StagedOutput:             true,
		StageDirectory:           true,
		StageArgs:                []string{"--outDir", "{stage_output_dir}"},
		Build:                    []string{"pnpm", "exec", "vite", "build", "--mode", "authoring-preview"},
		FollowsWorkspaceFileDeps: true,
	},
	"node_bundle": {
		Kind:                     "node_bundle",
		Inputs:                   []string{"{src}/**", "package.json", "tsconfig.json"},
		SkipSuffixes:             []string{"_test.ts", "_test.tsx"},
		DigestKeys:               []string{"NODE_ENV", "node_major", "build_mode"},
		KeyResolver:              "node",
		DefaultOutput:            "{dir}/dist/index.js",
		Install:                  []string{"pnpm", "install", "--ignore-workspace"},
		InstallInputs:            []string{"package.json", "pnpm-lock.yaml"},
		InstallStateFile:         "node_modules/.modules.yaml",
		MemoryReservationBytes:   pnpmMemoryReservation,
		StagedOutput:             true,
		StageDirectory:           true,
		Build:                    []string{"pnpm", "run", "build", "--", "--output-dir", "{output}"},
		ProfileBuild:             []string{"pnpm", "run", "build:profile", "--", "--output-dir", "{output}"},
		FollowsWorkspaceFileDeps: true,
	},
	"protoc_descriptor": {
		MemoryReservationBytes: 128 << 20,
		Kind:                   "protoc_descriptor",
		Inputs:                 []string{"schema.proto"},
		KeyResolver:            "protoc_descriptor",
		DefaultOutput:          "{dir}/schema.pb",
		StagedOutput:           true,
		Build:                  []string{"protoc", "--proto_path=.", "--descriptor_set_out={output}", "schema.proto"},
	},
	"python_uv": {
		Kind:                   "python_uv",
		Inputs:                 []string{"{src}/**", "pyproject.toml", "uv.lock"},
		SkipSuffixes:           []string{"_test.py"},
		DigestKeys:             []string{"python_version", "uv_version"},
		KeyResolver:            "python",
		DefaultOutput:          "{dir}/.venv/pyvenv.cfg",
		Install:                []string{"uv", "sync", "--frozen"},
		InstallInputs:          []string{"pyproject.toml", "uv.lock"},
		InstallStateFile:       ".venv/pyvenv.cfg",
		Build:                  []string{"uv", "sync", "--frozen"},
		MemoryReservationBytes: goModuleMemoryReservation,
	},
	"cargo": {
		Kind:     "cargo",
		Reserved: true,
	},
}

func goModuleBuildArgv() []string {
	return []string{"go", "build", "-trimpath", "-o", "{output}", "{entry}"}
}

func goModuleBuildArgvForRoot(root string) ([]string, error) {
	argv := goModuleBuildArgv()
	policy, err := buildflags.Load(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return argv, nil
		}
		return nil, err
	}
	return withGoBuildFlags(argv, policy.For("scenario")), nil
}

// goModuleBuildArgvForItem is the Go build argv for one scenario instance. An
// instance routed to a serving tree (SourceDir set) builds outside the
// repository checkout, so Go's VCS stamping would probe an unrelated ancestor
// directory (a stray ~/.git fails the build) instead of the repository.
// Stamping is disabled for that build only.
func goModuleBuildArgvForItem(root string, item scenario.Scenario) ([]string, error) {
	argv, err := goModuleBuildArgvForRoot(root)
	if err != nil || strings.TrimSpace(item.SourceDir) == "" {
		return argv, err
	}
	return withGoBuildFlags(argv, []string{"-buildvcs=false"}), nil
}

// withGoBuildFlags inserts each flag that is not already present before -o.
func withGoBuildFlags(argv, flags []string) []string {
	insertAt := len(argv)
	for index, value := range argv {
		if value == "-o" {
			insertAt = index
			break
		}
	}
	for _, flag := range flags {
		found := false
		for _, value := range argv {
			if value == flag {
				found = true
				break
			}
		}
		if !found {
			argv = append(argv, "")
			copy(argv[insertAt+1:], argv[insertAt:])
			argv[insertAt] = flag
			insertAt++
		}
	}
	return argv
}

// NormalizeBuildMode folds a raw VROOLI_BUILD_MODE value to the recognised
// channel name, or "" for the default channel. Unrecognised values normalize to
// "" rather than erroring: the variable is operator-set, and a typo should
// produce the ordinary build, never a lookup for a package script that no
// scenario is required to declare.
func NormalizeBuildMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), buildModeProfile) {
		return buildModeProfile
	}
	return ""
}

// BuildArgv returns the build argv for the requested channel. The selection is
// a Go decision on a declared argv, never a shell conditional inside the
// package script — that is what keeps the perf-build channel reachable on
// Windows, where package scripts run through cmd.exe.
//
// A builder with no ProfileBuild, or a mode with no matching channel, falls
// back to Build.
func (s BuilderSpec) BuildArgv(mode string) []string {
	if NormalizeBuildMode(mode) == buildModeProfile && len(s.ProfileBuild) > 0 {
		return append([]string(nil), s.ProfileBuild...)
	}
	return append([]string(nil), s.Build...)
}

// BuildModeForEnv resolves the requested build channel. A lifecycle override
// wins over the process environment so a caller can pin the channel explicitly;
// otherwise the value inherited from the operator's shell (or from
// performance-health's `vrooli scenario restart`) applies.
func BuildModeForEnv(env map[string]string, getenv func(string) string) string {
	if raw, ok := env[BuildModeEnvVar]; ok {
		return NormalizeBuildMode(raw)
	}
	if getenv == nil {
		return ""
	}
	return NormalizeBuildMode(getenv(BuildModeEnvVar))
}

// BuilderRegistry returns a defensive copy so callers cannot mutate the
// process-wide contract.
func BuilderRegistry() map[string]BuilderSpec {
	out := make(map[string]BuilderSpec, len(builderRegistry))
	for key, spec := range builderRegistry {
		spec.Inputs = append([]string(nil), spec.Inputs...)
		spec.SkipSuffixes = append([]string(nil), spec.SkipSuffixes...)
		spec.DigestKeys = append([]string(nil), spec.DigestKeys...)
		spec.Install = append([]string(nil), spec.Install...)
		spec.InstallInputs = append([]string(nil), spec.InstallInputs...)
		spec.Build = append([]string(nil), spec.Build...)
		spec.ProfileBuild = append([]string(nil), spec.ProfileBuild...)
		spec.StageArgs = append([]string(nil), spec.StageArgs...)
		spec.Environment = cloneStringMap(spec.Environment)
		out[key] = spec
	}
	return out
}

// RegisteredBuilderKinds is the stable vocabulary consumed by validation and
// documentation surfaces.
func RegisteredBuilderKinds() []string {
	kinds := make([]string, 0, len(builderRegistry))
	for kind := range builderRegistry {
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	return kinds
}

// ResolveComponentArgv expands Tier 1 component path placeholders without
// invoking a shell. {{bin.<component>}} resolves through build.output (or the
// builder default); {{ext}} is .exe on Windows.
func ResolveComponentArgv(argv []string, scenarioRoot, scenarioName string, components map[string]scenario.Component) ([]string, error) {
	return resolveComponentArgvForOS(argv, scenarioRoot, scenarioName, components, runtime.GOOS, "live")
}

// ResolveComponentArgvForVariant resolves the build artifacts selected for one
// scenario instance. Manifests can use {variant} in build outputs to keep
// artifacts for simultaneously serving variants from replacing one another.
func ResolveComponentArgvForVariant(argv []string, scenarioRoot, scenarioName, variant string, components map[string]scenario.Component) ([]string, error) {
	return resolveComponentArgvForOS(argv, scenarioRoot, scenarioName, components, runtime.GOOS, variant)
}

func componentWorkingDir(root, cwd string) (string, error) {
	root = filepath.Clean(root)
	if strings.TrimSpace(cwd) == "" {
		return root, nil
	}
	target := filepath.Clean(filepath.Join(root, filepath.FromSlash(cwd)))
	contained, err := fsx.Within(root, target)
	if err != nil {
		return "", err
	}
	if !contained {
		return "", fmt.Errorf("cwd %q escapes the scenario root", cwd)
	}
	return target, nil
}

func resolveComponentArgvForOS(argv []string, scenarioRoot, scenarioName string, components map[string]scenario.Component, goos string, variants ...string) ([]string, error) {
	variant := componentVariantOutputLabel(variants)
	out := make([]string, len(argv))
	for index, value := range argv {
		resolved, err := resolveComponentValue(value, scenarioRoot, scenarioName, components, goos, variant)
		if err != nil {
			return nil, fmt.Errorf("argv[%d]: %w", index, err)
		}
		out[index] = resolved
	}
	return out, nil
}

func resolveComponentValue(value, scenarioRoot, scenarioName string, components map[string]scenario.Component, goos, variant string) (string, error) {
	ext := ""
	if strings.EqualFold(strings.TrimSpace(goos), string(hostreqspec.PlatformWindows)) {
		ext = ".exe"
	}
	value = strings.ReplaceAll(value, "{{ext}}", ext)
	for {
		start := strings.Index(value, "{{bin.")
		if start < 0 {
			return value, nil
		}
		endOffset := strings.Index(value[start:], "}}")
		if endOffset < 0 {
			return "", fmt.Errorf("unterminated component binary placeholder in %q", value)
		}
		end := start + endOffset + componentPlaceholderEnd
		name := strings.TrimSpace(value[start+len("{{bin.") : start+endOffset])
		artifact, err := componentArtifact(name, scenarioRoot, scenarioName, components, goos, variant)
		if err != nil {
			return "", err
		}
		value = value[:start] + artifact + value[end:]
	}
}

func componentArtifact(name, scenarioRoot, scenarioName string, components map[string]scenario.Component, goos, variant string) (string, error) {
	component, ok := components[name]
	if !ok {
		return "", fmt.Errorf("component %q does not exist", name)
	}
	if reused := strings.TrimSpace(component.Build.Reuse); reused != "" {
		return "", fmt.Errorf("component %q uses deprecated build.reuse=%q; declare the artifact once and reference it by path", name, reused)
	}
	spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
	if !ok || spec.Reserved {
		return "", fmt.Errorf("component %q has no resolvable builder kind %q", name, component.Build.Kind)
	}
	return componentArtifactWithOutput(name, scenarioRoot, scenarioName, component, spec, component.Build.Output, goos, variant)
}

func componentArtifactWithOutput(name, scenarioRoot, scenarioName string, component scenario.Component, spec BuilderSpec, declaredOutput, goos string, variants ...string) (string, error) {
	output := strings.TrimSpace(declaredOutput)
	if output == "" {
		output = spec.DefaultOutput
	}
	if output == "" {
		return "", fmt.Errorf("component %q build output is required", name)
	}
	variant := componentVariantOutputLabel(variants)
	if strings.Contains(output, "{variant}") && !safeComponentVariant(variant) {
		return "", fmt.Errorf("component %q build output uses {variant} but instance variant %q is not a safe path label", name, variant)
	}
	ext := ""
	if strings.EqualFold(strings.TrimSpace(goos), string(hostreqspec.PlatformWindows)) {
		ext = ".exe"
	}
	output = strings.NewReplacer(
		"{dir}", strings.TrimSpace(component.Build.Dir),
		"{scenario}", strings.TrimSpace(scenarioName),
		"{component}", name,
		"{variant}", variant,
		"{{ext}}", ext,
	).Replace(output)
	if filepath.IsAbs(output) {
		return filepath.Clean(output), nil
	}
	return filepath.Join(scenarioRoot, filepath.FromSlash(output)), nil
}

type componentBuildTarget struct {
	Entry  string
	Output string
	Tags   []string
}

// componentBuildTargets returns the primary component artifact followed by
// explicitly declared secondary artifacts. Keeping this expansion here makes
// run.argv resolution, setup builds, and freshness use the same artifact
// contract instead of each inferring outputs independently.
func componentBuildTargets(name, scenarioRoot, scenarioName string, component scenario.Component, spec BuilderSpec, goos string, variants ...string) ([]componentBuildTarget, error) {
	if strings.TrimSpace(spec.Kind) == "" || spec.Reserved {
		return nil, fmt.Errorf("component %q has no resolvable builder kind %q", name, component.Build.Kind)
	}
	primary, err := componentArtifactWithOutput(name, scenarioRoot, scenarioName, component, spec, component.Build.Output, goos, variants...)
	if err != nil {
		return nil, err
	}
	entry := strings.TrimSpace(component.Build.Entry)
	if entry == "" {
		entry = "."
	}
	targets := []componentBuildTarget{{Entry: entry, Output: primary, Tags: append([]string(nil), component.Build.Tags...)}}
	for index, extra := range component.Build.Outputs {
		if strings.TrimSpace(extra.Output) == "" {
			return nil, fmt.Errorf("component %q build.outputs[%d].output is required", name, index)
		}
		extraOutput, err := componentArtifactWithOutput(name, scenarioRoot, scenarioName, component, spec, extra.Output, goos, variants...)
		if err != nil {
			return nil, fmt.Errorf("component %q build.outputs[%d]: %w", name, index, err)
		}
		extraEntry := strings.TrimSpace(extra.Entry)
		if extraEntry == "" {
			extraEntry = "."
		}
		targets = append(targets, componentBuildTarget{Entry: extraEntry, Output: extraOutput, Tags: append([]string(nil), component.Build.Tags...)})
	}
	return targets, nil
}

func componentVariantOutputLabel(variants []string) string {
	if len(variants) == 0 || strings.TrimSpace(variants[0]) == "" || strings.EqualFold(strings.TrimSpace(variants[0]), "default") {
		return "live"
	}
	return strings.TrimSpace(variants[0])
}

func safeComponentVariant(variant string) bool {
	if variant == "" || variant == "." || variant == ".." {
		return false
	}
	for _, char := range variant {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

func componentFreshnessArtifacts(appRoot, repoRoot string, component scenario.Component, deps hostProbeDeps) ([]artifactFreshness, error) {
	return componentFreshnessArtifactsContextWithName(context.Background(), appRoot, repoRoot, filepath.Base(appRoot), "component", component, deps)
}

func componentFreshnessArtifactsContextWithName(ctx context.Context, appRoot, repoRoot, scenarioName, componentName string, component scenario.Component, deps hostProbeDeps, variants ...string) ([]artifactFreshness, error) {
	item := scenario.Scenario{Path: appRoot, Slug: scenarioName}
	if len(variants) > 0 {
		item.Variant = variants[0]
	}
	return componentFreshnessArtifactsForItem(ctx, repoRoot, item, componentName, component, deps)
}

// componentFreshnessArtifactsForItem adds the identity value embedded by a
// component build to its freshness contract. A source identity can change even
// when a builder's narrower compile inputs do not (for example, an authored
// doc changes the scenario identity), so the artifact must be rebuilt to keep
// its embedded provenance truthful.
func componentFreshnessArtifactsForItem(ctx context.Context, repoRoot string, item scenario.Scenario, componentName string, component scenario.Component, deps hostProbeDeps) ([]artifactFreshness, error) {
	return componentFreshnessArtifactsForItemWithBuildEnv(ctx, repoRoot, item, componentName, component, deps, nil)
}

func componentFreshnessArtifactsForItemWithBuildEnv(ctx context.Context, repoRoot string, item scenario.Scenario, componentName string, component scenario.Component, deps hostProbeDeps, buildEnv map[string]string) ([]artifactFreshness, error) {
	if item.Packaged {
		return nil, nil // Nothing here was built here, so nothing can be stale.
	}
	spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
	if !ok || spec.Reserved {
		return nil, fmt.Errorf("build kind %q has no freshness implementation", component.Build.Kind)
	}
	provider, err := spec.provider()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(component.Build.Dir) == "" {
		return nil, fmt.Errorf("component %q build.dir is required", componentName)
	}
	if strings.TrimSpace(repoRoot) == "" {
		repoRoot = item.SourcePath()
	}
	targets, err := componentBuildTargets(componentName, item.SourcePath(), item.Slug, component, spec, runtimeGOOS(), item.Variant)
	if err != nil {
		return nil, err
	}
	request := buildRequest{root: repoRoot, dir: resolveCheckPath(item.SourcePath(), component.Build.Dir), name: componentName, item: item, component: component, spec: spec, deps: deps, env: buildEnv}
	return request.artifacts(ctx, provider, targets)
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
