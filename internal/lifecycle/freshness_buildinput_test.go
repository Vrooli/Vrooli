package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/packagegov"
	packagegovtest "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestUIFileDependencyFreshnessUsesGeneratedClosureDuringPackageStaging(t *testing.T) {
	root := t.TempDir()
	dependencyRoot := filepath.Join(root, "packages", "react-component-library")
	sourceDir := filepath.Join(root, "scenarios", "consumer", "ui", "src")
	packagegovtest.WritePackageManifest(t, root, "react-component-library", packagegovtest.PackageManifest(
		"react-component-library",
		packagegovtest.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{
			Name:        "react-component-library-runtime",
			Identifiers: []string{"@vrooli/react-component-library"},
			Consumers:   []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI},
		}),
	))
	writeFreshnessBuildInputFile(t, filepath.Join(sourceDir, "App.tsx"), `import { Button } from "@vrooli/react-component-library/Button/2";
export const App = () => <Button />;
`)
	writeFreshnessBuildInputFile(t, filepath.Join(dependencyRoot, "dist", "exports", "Button", "2.js"), "export const Button = () => null;\n")
	writeFreshnessBuildInputFile(t, filepath.Join(dependencyRoot, "package.json"), `{"exports":{"./Button/2":{"import":"./dist/exports/Button/2.js"}}}
`)
	// RCL stages candidates inside its package root and removes them after
	// publication. A freshness input contract must never capture that transient
	// tree as a whole-package dependency.
	writeFreshnessBuildInputFile(t, filepath.Join(dependencyRoot, ".rcl-candidate-test", "package.json"), "{}\n")

	inputs, err := uiFileDependencyFreshnessInputsContext(context.Background(), root, sourceDir, "@vrooli/react-component-library", dependencyRoot, defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"packages/react-component-library/dist/exports/Button/2.js"}
	if !reflect.DeepEqual(inputs, want) {
		t.Fatalf("generated dependency inputs = %v, want %v", inputs, want)
	}
}

func writeFreshnessBuildInputFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFreshnessInputsUsesOwnerEnumerationWithoutStamping(t *testing.T) {
	root, appPath, binary, source := freshnessTestScene(t)
	dependency := filepath.Join(root, "shared", "dependency.go")
	writeFreshnessBuildInputFile(t, dependency, "package shared\n")
	deps := buildInputDeps(fullGoEnv(), "20")
	deps.goListJSONContext = nil
	deps.goListJSON = func(string) ([]byte, error) {
		return []byte(fmt.Sprintf(`{"ImportPath":"example.test/scenario","Dir":%q,"GoFiles":["main.go"],"Module":{"Path":"example.test/scenario","Dir":%q,"GoMod":%q}} {"ImportPath":"example.test/shared","Dir":%q,"GoFiles":["dependency.go"],"Module":{"Path":"example.test/scenario","Dir":%q,"GoMod":%q}}`, filepath.Dir(source), filepath.Dir(source), filepath.Join(filepath.Dir(source), "go.mod"), filepath.Dir(dependency), filepath.Dir(source), filepath.Join(filepath.Dir(source), "go.mod"))), nil
	}
	r := &Runner{Root: root}
	report, err := r.freshnessInputs(freshnessTestItem(appPath), deps)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.Inputs.Paths, []string{"scenarios/alpha/api/go.mod", "scenarios/alpha/api/main.go", "shared/dependency.go"}) {
		t.Fatalf("unexpected inputs: %v", report.Inputs.Paths)
	}
	if report.Inputs.BuildKeys["api/goos"] != "linux" {
		t.Fatalf("missing owner build keys: %v", report.Inputs.BuildKeys)
	}
	if _, err := os.Stat(cliutil.FreshnessManifestPath(binary)); !os.IsNotExist(err) {
		t.Fatalf("input resolution must not stamp: %v", err)
	}
	deps.goListJSON = func(string) ([]byte, error) { return nil, fmt.Errorf("controlled Go list failure") }
	deps.goListJSONContext = nil
	deps.goListInvocation = nil
	deps.cache = nil
	deps.readFile = func(path string) ([]byte, error) {
		if filepath.Clean(path) == closureCachePath(filepath.Dir(binary)) {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}
	if _, err := r.freshnessInputs(freshnessTestItem(appPath), deps); err == nil {
		t.Fatal("incomplete import closure must fail closed")
	}
}

func TestFreshnessInputsUsesExpandedManifestGoFlags(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	root := t.TempDir()
	api := filepath.Join(root, "scenarios", "demo", "api")
	writeFreshnessBuildInputFile(t, filepath.Join(api, "go.mod"), "module example.com/demo\n\ngo 1.26.0\n")
	writeFreshnessBuildInputFile(t, filepath.Join(api, "main.go"), "package main\n\nfunc main() { _ = selected }\n")
	writeFreshnessBuildInputFile(t, filepath.Join(api, "selected_demo.go"), "//go:build demo\n\npackage main\n\nconst selected = 1\n")
	writeFreshnessBuildInputFile(t, filepath.Join(api, "selected_default.go"), "//go:build !demo\n\npackage main\n\nconst selected = 2\n")
	item := scenario.Scenario{
		Slug: "demo",
		Path: filepath.Dir(api),
		Manifest: scenario.ServiceManifest{
			Environment: map[string]string{"GOFLAGS": "-tags=demo"},
			Components: map[string]scenario.Component{
				"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: ".", Output: "api/demo-api"}},
			},
		},
	}
	portManager, err := ports.NewManager(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Root: root, Ports: portManager}
	report, err := r.freshnessInputs(item, defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, path := range report.Inputs.Paths {
		paths[path] = true
	}
	if !paths["scenarios/demo/api/selected_demo.go"] || paths["scenarios/demo/api/selected_default.go"] {
		t.Fatalf("freshness did not match manifest GOFLAGS package selection: %v", report.Inputs.Paths)
	}
}

func TestFreshnessInputsUsesSingleValidatedClosureWithoutDurableCache(t *testing.T) {
	root, appPath, _, source := freshnessTestScene(t)
	dependency := filepath.Join(root, "shared", "dependency.go")
	writeFreshnessBuildInputFile(t, dependency, "package shared\n")
	deps := buildInputDeps(fullGoEnv(), "20")
	deps.goListJSONContext = nil
	deps.readFile = func(path string) ([]byte, error) {
		if filepath.Base(path) == ".vrooli-closure-go_module.json" {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}
	calls := 0
	deps.goListJSON = func(string) ([]byte, error) {
		calls++
		if calls > 1 {
			return nil, fmt.Errorf("transient go list failure")
		}
		return []byte(fmt.Sprintf(`{"ImportPath":"example.test/scenario","Dir":%q,"Module":{"Path":"example.test/scenario","Dir":%q,"GoMod":%q}} {"ImportPath":"example.test/shared","Dir":%q,"GoFiles":["dependency.go"]}`, filepath.Dir(source), filepath.Dir(source), filepath.Join(filepath.Dir(source), "go.mod"), filepath.Dir(dependency))), nil
	}
	report, err := (&Runner{Root: root}).freshnessInputs(freshnessTestItem(appPath), deps)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("go list called %d times; want one validated closure", calls)
	}
	if !slices.Contains(report.Inputs.Paths, "shared/dependency.go") {
		t.Fatalf("validated dependency missing from inputs: %v", report.Inputs.Paths)
	}
}

// buildInputDeps returns a hostProbeDeps whose build-environment seams return
// canned values and whose Go package listing uses the typed resolver unless a
// test installs a list fixture. Toolchain lookup remains real and cached.
func buildInputDeps(goEnvVals map[string]string, nodeMajor string) hostProbeDeps {
	deps := defaultHostProbeDeps()
	deps.goListJSON = nil
	deps.goListJSONContext = nil
	deps.goListInvocation = nil
	deps.goEnv = func(keys ...string) map[string]string {
		out := map[string]string{}
		for _, k := range keys {
			if v, ok := goEnvVals[k]; ok && v != "" {
				out[k] = v
			}
		}
		return out
	}
	deps.nodeVersion = func() string { return nodeMajor }
	return deps
}

func fullGoEnv() map[string]string {
	return map[string]string{
		"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "1", "GOAMD64": "v1",
	}
}

// TestFileSetInvariance is the guardrail: the file input set must be byte-identical
// regardless of the keyed build-environment values, so the feature cannot re-create
// the false-positive cascade (which came from the file set, never KeyInputs).
func TestFileSetInvariance(t *testing.T) {
	repoRoot := t.TempDir()
	appRoot := filepath.Join(repoRoot, "scenarios", "demo")
	apiRoot := filepath.Join(appRoot, "api")
	writeFreshnessBuildInputFile(t, filepath.Join(apiRoot, "go.mod"), "module example.test/demo\n\ngo 1.24\n")
	writeFreshnessBuildInputFile(t, filepath.Join(apiRoot, "main.go"), "package main\nfunc main() {}\n")
	check := scenario.ConditionCheck{Type: "binaries", Targets: []string{"api/demo-api"}}

	variants := []hostProbeDeps{
		buildInputDeps(map[string]string{}, ""), // omit-on-unknown (toolchain-only-ish)
		buildInputDeps(fullGoEnv(), "20"),       // full host-native set
		buildInputDeps(map[string]string{"GOOS": "darwin", "GOARCH": "arm64", "CGO_ENABLED": "0"}, "18"),      // cross-compile
		buildInputDeps(map[string]string{"GOOS": "linux", "GOARCH": "amd64", "GOFLAGS": "-mod=vendor"}, "22"), // extra determinant
	}
	var baseline []string
	for i, deps := range variants {
		arts, err := binariesFreshnessArtifacts(appRoot, repoRoot, check, deps)
		if err != nil {
			t.Fatalf("variant %d: %v", i, err)
		}
		if len(arts) != 1 {
			t.Fatalf("variant %d: expected 1 artifact, got %d", i, len(arts))
		}
		got := append([]string(nil), arts[0].Spec.Inputs...)
		sort.Strings(got)
		if i == 0 {
			baseline = got
			continue
		}
		if !reflect.DeepEqual(got, baseline) {
			t.Fatalf("file input set changed across key-input variation:\n base=%v\n var%d=%v", baseline, i, got)
		}
	}
}

// stampThenEvaluate stamps a manifest in tmp dir for a tiny source tree under the
// given key inputs, then evaluates an unchanged source tree under a (possibly
// different) key input set. The source bytes are identical between stamp and
// check; only KeyInputs vary.
func stampThenEvaluate(t *testing.T, stampKeys, checkKeys map[string]string) cliutil.FreshnessVerdict {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := cliutil.FreshnessSpec{SourceRoot: dir, ContextRoot: dir}
	manifest, err := cliutil.ComputeFreshnessManifest(spec, "binaries", stampKeys, 1)
	if err != nil {
		t.Fatalf("compute: %v", err)
	}
	verdict, err := cliutil.EvaluateFreshness(spec, manifest, checkKeys)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return verdict
}

// TestPerKeyFalseNegativeClosure: identical source + a changed build determinant
// ⇒ stale, naming the exact key. This is the false-negative the feature closes.
func TestPerKeyFalseNegativeClosure(t *testing.T) {
	base := map[string]string{
		"goos": "linux", "goarch": "amd64", "cgo_enabled": "1", "goflags": "",
		"goexperiment": "", "goamd64": "v1", "build_tags": "", "ldflags": "", "trimpath": "",
	}
	changes := map[string]string{
		"goos": "darwin", "goarch": "arm64", "cgo_enabled": "0", "goflags": "-mod=vendor",
		"goexperiment": "rangefunc", "goamd64": "v3", "build_tags": "foo", "ldflags": "-s -w", "trimpath": "true",
	}
	for key, newVal := range changes {
		t.Run(key, func(t *testing.T) {
			stamp := map[string]string{}
			check := map[string]string{}
			for k, v := range base {
				if v != "" {
					stamp[k] = v
					check[k] = v
				}
			}
			// Make the determinant present on both sides but differ.
			stamp[key] = base[key]
			if stamp[key] == "" {
				delete(stamp, key)
			}
			check[key] = newVal
			// When base value was empty, the stamp omits the key; an added key must
			// still flip stale (compareKeyInputs treats "" != newVal).
			verdict := stampThenEvaluate(t, stamp, check)
			if !verdict.Stale {
				t.Fatalf("expected stale on %s change", key)
			}
			if verdict.Reason != "build input changed" {
				t.Fatalf("reason = %q, want %q", verdict.Reason, "build input changed")
			}
			if verdict.File != key {
				t.Fatalf("file = %q, want %q", verdict.File, key)
			}
		})
	}
}

// TestIdenticalDeterminantsFresh: identical source + identical determinants ⇒ fresh.
func TestIdenticalDeterminantsFresh(t *testing.T) {
	keys := map[string]string{"goos": "linux", "goarch": "amd64", "cgo_enabled": "1", "toolchain": "go1.25.0"}
	verdict := stampThenEvaluate(t, keys, keys)
	if verdict.Stale {
		t.Fatalf("expected fresh, got stale: %s (%s)", verdict.Reason, verdict.File)
	}
}

// TestOmitOnUnknown: when goEnv resolves nothing (go absent), the env keys are
// absent — no spurious stale, and stamp/evaluate round-trips cleanly.
func TestOmitOnUnknown(t *testing.T) {
	deps := buildInputDeps(map[string]string{}, "")
	keys := goBuildKeyInputs(deps, "")
	for _, banned := range goEnvDeterminants {
		if _, ok := keys[banned]; ok {
			t.Fatalf("determinant %q must be omitted when goEnv is empty", banned)
		}
	}
	// Stamp and evaluate with the omitted set on both sides ⇒ fresh.
	verdict := stampThenEvaluate(t, keys, keys)
	if verdict.Stale {
		t.Fatalf("omit-on-unknown should be fresh, got stale: %s", verdict.Reason)
	}
}

// TestTagNormalization: tag ordering noise must not flap the digest.
func TestTagNormalization(t *testing.T) {
	a := parseBuildCommandFlags("go build -tags b,a -o x .")
	b := parseBuildCommandFlags("go build -tags 'a b' -o x .")
	if a["build_tags"] != b["build_tags"] {
		t.Fatalf("tag normalization mismatch: %q vs %q", a["build_tags"], b["build_tags"])
	}
	if a["build_tags"] != "a,b" {
		t.Fatalf("normalized tags = %q, want a,b", a["build_tags"])
	}
	// Absent GOFLAGS vs present-empty must be treated identically (key omitted).
	full := buildInputDeps(map[string]string{"GOOS": "linux", "GOFLAGS": ""}, "")
	keys := goBuildKeyInputs(full, "")
	if _, ok := keys["goflags"]; ok {
		t.Fatalf("present-empty GOFLAGS must be omitted, got %q", keys["goflags"])
	}
}

func TestGoFlagsIgnoreConcurrencyWidth(t *testing.T) {
	deps := buildInputDeps(map[string]string{
		"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "1",
		"GOFLAGS": "-p=4 -mod=vendor",
	}, "")
	keys := goBuildKeyInputs(deps, "")
	if got := keys["goflags"]; got != "-mod=vendor" {
		t.Fatalf("goflags = %q, want only output-determining flags", got)
	}
	deps.goEnv = func(keys ...string) map[string]string { return map[string]string{"GOFLAGS": "-p 1"} }
	if _, ok := goBuildKeyInputs(deps, "")["goflags"]; ok {
		t.Fatal("a concurrency-only GOFLAGS value must be omitted")
	}
}

// TestParseBuildCommandFlags covers the recognized shapes and the omit-on-ambiguity
// default.
func TestParseBuildCommandFlags(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want map[string]string
	}{
		{"no flags", "go build -o demo-api .", map[string]string{}},
		{"inline tags", "go build -tags=foo,bar .", map[string]string{"build_tags": "bar,foo"}},
		{"spaced ldflags quoted", `go build -ldflags "-s -w" .`, map[string]string{"ldflags": "-s -w"}},
		{"inline ldflags", `go build -ldflags=-X=main.v=1 .`, map[string]string{"ldflags": "-X=main.v=1"}},
		{"trimpath bare", "go build -trimpath -o x .", map[string]string{"trimpath": "true"}},
		{"combined", `go build -trimpath -tags a -ldflags "-w" -o x .`, map[string]string{"trimpath": "true", "build_tags": "a", "ldflags": "-w"}},
		{"empty cmd", "", map[string]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseBuildCommandFlags(tc.cmd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parse(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

// TestUIBuildKeyInputs: node_major keyed when present, omitted when absent.
func TestUIBuildKeyInputs(t *testing.T) {
	t.Setenv("NODE_ENV", "development")
	withNode := buildInputDeps(map[string]string{}, "20")
	keys := uiBuildKeyInputs(withNode)
	if keys["node_major"] != "20" {
		t.Fatalf("node_major = %q, want 20", keys["node_major"])
	}
	if keys["node_env"] == "" {
		t.Fatalf("node_env must be present when explicitly set")
	}
	noNode := buildInputDeps(map[string]string{}, "")
	if _, ok := uiBuildKeyInputs(noNode)["node_major"]; ok {
		t.Fatalf("node_major must be omitted when node absent")
	}
}

func TestUIBuildKeyInputsUsesExactScenarioNodeVersion(t *testing.T) {
	deps := buildInputDeps(map[string]string{}, "22.23.5")
	deps.nodeVersionExact = true
	keys := uiBuildKeyInputs(deps)
	if keys["node_version"] != "22.23.5" {
		t.Fatalf("node_version = %q, want exact selected release", keys["node_version"])
	}
	if _, ok := keys["node_major"]; ok {
		t.Fatalf("explicit scenario Node selection should not use host node_major key: %v", keys)
	}
}

// TestUIBuildKeyInputsKeysBuildMode: the perf-build channel is a keyed build
// input. Without it a scenario already built in the default channel reads as
// fresh when the profile channel is requested, the rebuild is skipped, and the
// served bundle carries no React profiling instrumentation — which surfaces as
// an unavailable capture rather than as a skipped build.
func TestUIBuildKeyInputsKeysBuildMode(t *testing.T) {
	deps := buildInputDeps(map[string]string{}, "20")
	if _, ok := uiBuildKeyInputs(deps)["build_mode"]; ok {
		t.Fatalf("build_mode must be omitted for the default channel")
	}

	profile := buildInputDeps(map[string]string{}, "20")
	base := profile.getenv
	profile.getenv = func(key string) string {
		if key == BuildModeEnvVar {
			return "profile"
		}
		return base(key)
	}
	if got := uiBuildKeyInputs(profile)["build_mode"]; got != "profile" {
		t.Fatalf("build_mode = %q, want profile", got)
	}

	// An unrecognised value is the default channel, not a third digest.
	bogus := buildInputDeps(map[string]string{}, "20")
	bogus.getenv = func(key string) string {
		if key == BuildModeEnvVar {
			return "nonsense"
		}
		return base(key)
	}
	if _, ok := uiBuildKeyInputs(bogus)["build_mode"]; ok {
		t.Fatalf("an unrecognised build mode must not be keyed")
	}
}

// TestNodeMajor covers version-string parsing.
func TestNodeMajor(t *testing.T) {
	cases := map[string]string{
		"v20.11.0\n": "20", "v18.0.0": "18", "20.1.0": "20", "": "", "vX.Y": "", "  v22.3.1 ": "22",
	}
	for in, want := range cases {
		if got := nodeMajor(in); got != want {
			t.Fatalf("nodeMajor(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestBinariesFreshnessBuildDeterminantNamesKeyInExplain proves the full
// lifecycle path (the surface behind `vrooli scenario freshness --explain`) names
// the changed build input as precisely as a changed file: identical source, a
// rewritten determinant in the recorded manifest ⇒ stale with the key in the
// reason. Mirrors the toolchain case but for a curated `go env` determinant.
func TestBinariesFreshnessBuildDeterminantNamesKeyInExplain(t *testing.T) {
	repoRoot, appPath, binPath, _ := freshnessTestScene(t)
	r := &Runner{Root: repoRoot}
	item := freshnessTestItem(appPath)
	check := freshnessBinaryCheck()

	artifacts, err := componentFreshnessArtifacts(appPath, repoRoot, item.Manifest.Components["api"], defaultHostProbeDeps())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.stampArtifactFreshness(artifacts[0]); err != nil {
		t.Fatal(err)
	}

	manifestPath := cliutil.FreshnessManifestPath(binPath)
	m, ok, err := cliutil.ReadFreshnessManifest(manifestPath)
	if err != nil || !ok {
		t.Fatalf("read manifest: ok=%v err=%v", ok, err)
	}
	if m.KeyInputs == nil {
		m.KeyInputs = map[string]string{}
	}
	// Force a determinant disagreement: the live host resolves a real value via
	// `go env`; rewrite the recorded one so they differ.
	m.KeyInputs["cgo_enabled"] = "tampered"
	if err := cliutil.WriteFreshnessManifest(manifestPath, m); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	stale, reason, err := r.binariesFreshness(item, check)
	if err != nil {
		t.Fatalf("binariesFreshness: %v", err)
	}
	if !stale {
		t.Fatalf("determinant change must mark stale, reason=%q", reason)
	}
	if !strings.Contains(reason, "build input changed") || !strings.Contains(reason, "cgo_enabled") {
		t.Fatalf("explain reason must name the changed build input, got %q", reason)
	}
}

// TestGoBuildKeyInputsLowercasing: go env keys are folded to the lower-snake
// contract names and build-command flags merge in.
func TestGoBuildKeyInputsLowercasing(t *testing.T) {
	deps := buildInputDeps(fullGoEnv(), "")
	keys := goBuildKeyInputs(deps, "go build -tags foo -o demo .")
	for _, want := range []string{"goos", "goarch", "cgo_enabled", "goamd64", "build_tags"} {
		if _, ok := keys[want]; !ok {
			t.Fatalf("expected key %q in %v", want, keys)
		}
	}
	for banned := range keys {
		if banned != "build_tags" && banned != "ldflags" && banned != "trimpath" && banned != "toolchain" &&
			banned != "node_env" && banned != "node_major" {
			if banned == "GOOS" || banned == "GOARCH" {
				t.Fatalf("key %q not lower-cased", banned)
			}
		}
	}
	if keys["goos"] != "linux" {
		t.Fatalf("goos = %q, want linux", keys["goos"])
	}
}

func TestGeneratedPackageBuildKeyTracksConsumedSourceAndInstalledCopy(t *testing.T) {
	root := t.TempDir()
	ui := filepath.Join(root, "scenarios", "consumer", "ui")
	dep := filepath.Join(root, "packages", "example")
	installed := filepath.Join(ui, "node_modules", "@vrooli", "example")
	packagegovtest.WritePackageManifest(t, root, "example", packagegovtest.PackageManifest("example",
		packagegovtest.WithPackageModuleIdentifiers("@vrooli/example"),
		packagegovtest.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "runtime", Identifiers: []string{"@vrooli/example"}, Consumers: []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI}}),
		packagegovtest.WithPackageGenerateCommands(packagegov.CommandSpec{Name: "generate", Run: []string{"go", "generate"}, Outputs: []string{"dist/**"}}),
	))
	writeFreshnessBuildInputFile(t, filepath.Join(ui, "package.json"), `{"dependencies":{"@vrooli/example":"file:../../../packages/example"}}`)
	writeFreshnessBuildInputFile(t, filepath.Join(ui, "src", "App.tsx"), `import {value} from "@vrooli/example/used"; export const App=value;`)
	for _, base := range []string{dep, installed} {
		writeFreshnessBuildInputFile(t, filepath.Join(base, "package.json"), `{"exports":{"./used":"./dist/used.js"}}`)
		writeFreshnessBuildInputFile(t, filepath.Join(base, "dist", "used.js"), `export {value} from "./shared.js";`)
		writeFreshnessBuildInputFile(t, filepath.Join(base, "dist", "shared.js"), `export const value=1;`)
		writeFreshnessBuildInputFile(t, filepath.Join(base, "dist", "unrelated.js"), `export const other=1;`)
	}
	keys := func() map[string]string {
		deps := defaultHostProbeDeps()
		return sharedPackageFreshnessKeyInputs(root, ui, &deps)
	}
	baseline := keys()
	if len(baseline) == 0 {
		t.Fatal("no shared package key")
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dep, "dist", "unrelated.js"), `export const other=2;`)
	if !reflect.DeepEqual(baseline, keys()) {
		t.Fatal("unconsumed generated output invalidated consumer")
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dep, "dist", "shared.js"), `export const value=2;`)
	if reflect.DeepEqual(baseline, keys()) {
		t.Fatal("transitively consumed source change ignored")
	}
	canonicalChanged := keys()
	writeFreshnessBuildInputFile(t, filepath.Join(installed, "dist", "shared.js"), `export const value=3;`)
	if reflect.DeepEqual(canonicalChanged, keys()) {
		t.Fatal("installed consumer drift ignored")
	}
	beforeExports := keys()
	writeFreshnessBuildInputFile(t, filepath.Join(installed, "package.json"), `{"exports":{"./used":"./dist/shared.js"}}`)
	if reflect.DeepEqual(beforeExports, keys()) {
		t.Fatal("installed export mapping ignored")
	}
}
