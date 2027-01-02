package release

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"scenario-to-cloud/apierrors"
)

// withFakePnpm points the frontend asset build at a stub package manager. The
// stub runs in the component's build directory, exactly as the real one does.
func withFakePnpm(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the frontend asset build stub is a POSIX script")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "pnpm")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := frontendPnpmBinary
	frontendPnpmBinary = path
	t.Cleanup(func() { frontendPnpmBinary = previous })
}

const stubPnpmBuildsAssets = `#!/bin/sh
set -eu
case "$1" in
  install) exit 0 ;;
  run)
    mkdir -p dist/assets
    printf '<!doctype html><title>built</title>' > dist/index.html
    printf 'application' > dist/assets/app.js
    ;;
esac
exit 0
`

const stubPnpmBuildsNothing = `#!/bin/sh
set -eu
exit 0
`

// frontendFixtureRepo is the release fixture with one pnpm_vite frontend asset
// component declared for the target scenario.
func frontendFixtureRepo(t *testing.T) string {
	t.Helper()
	root := fixtureRepo(t)
	writeFile(t, root, "scenarios/app/.vrooli/service.json", []byte(`{
  "version": "2.0.0",
  "ports": {"api": {"range": [3000, 3100]}},
  "components": {
    "ui-assets": {"role": "asset", "build": {"kind": "pnpm_vite", "dir": "ui"}},
    "ui": {"role": "ui", "build": {"kind": "pnpm_vite", "dir": "ui"}}
  }
}`))
	writeFile(t, root, "scenarios/app/ui/package.json", []byte(`{"name":"app-ui","private":true}`))
	writeFile(t, root, "scenarios/app/ui/src/main.tsx", []byte("export {}\n"))
	return root
}

func frontendFixtureInputs(t *testing.T, root, store string) BuildInputs {
	t.Helper()
	return BuildInputs{
		RepoRoot:  root,
		StoreDir:  store,
		Manifest:  fixtureManifest(),
		Closure:   fixtureClosure(),
		Platform:  Platform{GOOS: "linux", GOARCH: "amd64"},
		NativeCLI: fixtureNativeOptions(t, false),
		TrustMode: TrustDevelopmentLocal,
		Now:       func() time.Time { return time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC) },
	}
}

// TestFrontendAssetComponentsResolveDeclaredOutputDirectory covers the
// declaration the bundle must follow: an undeclared output is the lifecycle
// default {dir}/dist, and a declared one is honoured.
func TestFrontendAssetComponentsResolveDeclaredOutputDirectory(t *testing.T) {
	root := frontendFixtureRepo(t)
	manifest := fixtureManifest()
	in := BuildInputs{RepoRoot: root, Manifest: manifest}
	components, err := frontendAssetComponentsForScenario(in, "app")
	if err != nil {
		t.Fatal(err)
	}
	// Two components declare the same build directory (an asset component and
	// the UI component); both must resolve to the same output directory.
	if len(components) != 2 {
		t.Fatalf("components = %+v, want the two pnpm_vite declarations", components)
	}
	for _, component := range components {
		if component.BuildDirRel != "scenarios/app/ui" {
			t.Fatalf("build dir = %q", component.BuildDirRel)
		}
		if component.OutputDirRel != "ui/dist" {
			t.Fatalf("output dir = %q, want the lifecycle default ui/dist", component.OutputDirRel)
		}
		if want := "scenarios/app/ui/dist/**"; component.bundleExclude() != want {
			t.Fatalf("exclude = %q, want %q", component.bundleExclude(), want)
		}
	}

	writeFile(t, root, "scenarios/app/.vrooli/service.json", []byte(`{
  "version": "2.0.0",
  "components": {"ui": {"role": "ui", "build": {"kind": "pnpm_vite", "dir": "ui", "output": "ui/dist-{variant}/index.html"}}}
}`))
	components, err = frontendAssetComponentsForScenario(in, "app")
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 1 || components[0].OutputDirRel != "ui/dist-live" {
		t.Fatalf("components = %+v, want ui/dist-live", components)
	}
}

// TestFrontendAssetComponentsSkipUnselectedDependencyUI keeps the release
// bundle's existing rule: a dependency scenario's UI ships only when the
// manifest selects it.
func TestFrontendAssetComponentsSkipUnselectedDependencyUI(t *testing.T) {
	root := frontendFixtureRepo(t)
	writeFile(t, root, "scenarios/dep/.vrooli/service.json", []byte(`{
  "version": "2.0.0",
  "components": {"ui": {"role": "ui", "build": {"kind": "pnpm_vite", "dir": "ui"}}}
}`))
	writeFile(t, root, "scenarios/dep/ui/package.json", []byte(`{"name":"dep-ui"}`))

	manifest := fixtureManifest()
	manifest.Dependencies.Scenarios = []string{"app", "dep"}
	in := BuildInputs{RepoRoot: root, Manifest: manifest}
	components, err := frontendAssetComponentsForScenario(in, "dep")
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 0 {
		t.Fatalf("an unselected dependency UI must not be built: %+v", components)
	}
	manifest.Bundle.UIScenarios = []string{"dep"}
	in = BuildInputs{RepoRoot: root, Manifest: manifest}
	components, err = frontendAssetComponentsForScenario(in, "dep")
	if err != nil {
		t.Fatal(err)
	}
	if len(components) != 1 {
		t.Fatalf("a selected dependency UI must be built: %+v", components)
	}
}

// TestSharedPackageClosureIsOrderedAndSubstitutesScenario proves the release
// builds the shared packages a frontend consumes before it builds the frontend,
// following both `file:` dependencies and the governed requires closure.
func TestSharedPackageClosureIsOrderedAndSubstitutesScenario(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "scenarios/app/ui/package.json", []byte(`{
  "name": "app-ui",
  "dependencies": {"@vrooli/leaf": "file:../../../packages/leaf"},
  "devDependencies": {"@vrooli/unlisted": "file:../../../packages/unlisted"}
}`))
	writeFile(t, root, "packages/leaf/package.json", []byte(`{"name":"@vrooli/leaf","dependencies":{"@vrooli/base":"file:../base"}}`))
	writeFile(t, root, "packages/leaf/.vrooli/package.json", []byte(`{"package":{"name":"leaf","lifecycle":{"build":[{"name":"build","run":["pnpm","build","--scenario","{scenario}"],"outputs":["dist/**"]}]}}}`))
	writeFile(t, root, "packages/base/package.json", []byte(`{"name":"@vrooli/base"}`))
	writeFile(t, root, "packages/base/.vrooli/package.json", []byte(`{"package":{"name":"base","lifecycle":{"build":[{"name":"build","run":["pnpm","build"],"outputs":["dist/**"]}]}}}`))
	writeFile(t, root, "packages/unlisted/package.json", []byte(`{"name":"@vrooli/unlisted"}`))
	writeFile(t, root, "packages/required/package.json", []byte(`{"name":"@vrooli/required"}`))
	writeFile(t, root, "packages/required/.vrooli/package.json", []byte(`{"package":{"name":"required","lifecycle":{"build":[{"name":"build","run":["pnpm","build"],"outputs":["dist/**"]}]}}}`))
	// A generated tree with no governed manifest (the committed proto types)
	// carries nothing to build.
	writeFile(t, root, "packages/generated/package.json", []byte(`{"name":"@vrooli/generated"}`))
	writeFile(t, root, "packages/leaf/package.json", []byte(`{"name":"@vrooli/leaf","dependencies":{"@vrooli/base":"file:../base","@vrooli/generated":"file:../generated"}}`))
	writeFile(t, root, "packages/leaf/.vrooli/package.json", []byte(`{"package":{"name":"leaf","lifecycle":{"requires":["required"],"build":[{"name":"build","run":["pnpm","build","--scenario","{scenario}"],"outputs":["dist/**"]}]}}}`))

	packages, err := sharedPackageClosure(root, filepath.Join(root, "scenarios/app/ui"))
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(packages))
	for _, pkg := range packages {
		got = append(got, pkg.Name)
	}
	// Dependency order: base before leaf, required (a governed `requires` peer)
	// before leaf. `unlisted` and `generated` carry no governed build lifecycle,
	// so there is nothing for the release to build for them.
	want := []string{"base", "required", "leaf"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("closure order = %v, want %v", got, want)
	}
	for _, pkg := range packages {
		if pkg.Name != "leaf" {
			continue
		}
		argv := substituteScenarioArgv(pkg.Commands[0].Run, "app")
		if len(argv) != 4 || argv[3] != "app" {
			t.Fatalf("scenario placeholder not expanded: %v", argv)
		}
	}
}

// TestFrontendAssetBuildRefusesAnEmptyOutputDirectory is the regression guard
// for the storefront failure: a release must never ship a UI binary with no
// assets beside it, because that answers 404 Application not built.
func TestFrontendAssetBuildRefusesAnEmptyOutputDirectory(t *testing.T) {
	root := frontendFixtureRepo(t)
	withFakePnpm(t, stubPnpmBuildsNothing)
	in := BuildInputs{RepoRoot: root, Manifest: fixtureManifest()}
	components, err := frontendAssetComponentsForScenario(in, "app")
	if err != nil {
		t.Fatal(err)
	}
	if err := buildFrontendAssetComponent(context.Background(), in, components[0]); err != nil {
		t.Fatalf("the stub build must succeed: %v", err)
	}
	_, _, _, err = collectFrontendAssetOutput(components[0])
	typed := apierrors.As(err)
	if typed == nil || typed.Code != apierrors.CodeInternal {
		t.Fatalf("an empty frontend output must be refused, got %v", err)
	}
	if !strings.Contains(typed.Message, "produced no files") {
		t.Fatalf("refusal must name the empty output: %v", typed.Message)
	}
}

// TestReleaseBuildCarriesBuiltFrontendAssets proves the closure WS-52 b1
// recorded: a clean release build compiles the frontend from its own source and
// carries it, records the asset, and never carries a stale output directory
// beside the freshly built files.
func TestReleaseBuildCarriesBuiltFrontendAssets(t *testing.T) {
	root := frontendFixtureRepo(t)
	// A stale working-tree build must not survive into the release.
	writeFile(t, root, "scenarios/app/ui/dist/stale.js", []byte("stale"))
	withFakePnpm(t, stubPnpmBuildsAssets)

	rel, err := Build(context.Background(), frontendFixtureInputs(t, root, t.TempDir()))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	entries := archiveEntries(t, rel.BundlePath())
	if _, ok := entries["scenarios/app/ui/dist/index.html"]; !ok {
		t.Fatalf("the built frontend is missing from the bundle: %v", distEntries(entries))
	}
	if _, ok := entries["scenarios/app/ui/dist/assets/app.js"]; !ok {
		t.Fatal("the built frontend assets are missing from the bundle")
	}
	if _, ok := entries["scenarios/app/ui/dist/stale.js"]; ok {
		t.Fatal("a stale output file was carried beside the built frontend")
	}
	if rel.Inputs.Source.Dirty {
		t.Fatal("a fixture release must record a clean source")
	}
	if len(rel.Inputs.FrontendAssets) != 1 {
		t.Fatalf("frontend assets recorded = %+v, want one", rel.Inputs.FrontendAssets)
	}
	asset := rel.Inputs.FrontendAssets[0]
	// The fixture declares two pnpm_vite components over one build directory
	// (the asset component and the UI component). The directory is the unit of
	// work, so it is built once and recorded once, named by the first
	// component in sorted order.
	if asset.Scenario != "app" || asset.Component != "ui" || asset.OutputDir != "ui/dist" || asset.FileCount != 2 || asset.SHA256 == "" || asset.SizeBytes <= 0 {
		t.Fatalf("frontend asset record = %+v", asset)
	}
	if asset.Path != "scenarios/app/ui/dist" {
		t.Fatalf("frontend asset path = %q", asset.Path)
	}
	// The asset record must be reproducible: a second build from the same
	// source is the same release.
	second, err := Build(context.Background(), frontendFixtureInputs(t, root, t.TempDir()))
	if err != nil {
		t.Fatalf("second Build: %v", err)
	}
	if second.Digest != rel.Digest {
		t.Fatalf("frontend assets made the release non-reproducible: %s vs %s", rel.Digest, second.Digest)
	}
}

// TestReleaseBuildSkipsTheFrontendBuildWhenNoComponentDeclaresOne keeps every
// scenario without a frontend asset component building exactly as before.
func TestReleaseBuildSkipsTheFrontendBuildWhenNoComponentDeclaresOne(t *testing.T) {
	root := fixtureRepo(t)
	withFakePnpm(t, "#!/bin/sh\nexit 42\n")
	rel, err := Build(context.Background(), frontendFixtureInputs(t, root, t.TempDir()))
	if err != nil {
		t.Fatalf("a release without frontend assets must not run the package manager: %v", err)
	}
	if len(rel.Inputs.FrontendAssets) != 0 {
		t.Fatalf("frontend assets recorded = %+v, want none", rel.Inputs.FrontendAssets)
	}
}

func archiveEntries(t *testing.T, path string) map[string]struct{} {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(gz)
	entries := map[string]struct{}{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		entries[header.Name] = struct{}{}
	}
}

func keysOf(entries map[string]struct{}) []string {
	out := make([]string, 0, len(entries))
	for key := range entries {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// distEntries lists only the frontend output entries, so a failure reads as a
// frontend problem instead of the whole archive.
func distEntries(entries map[string]struct{}) []string {
	out := make([]string, 0)
	for _, key := range keysOf(entries) {
		if strings.Contains(key, "/ui/dist/") {
			out = append(out, key)
		}
	}
	return out
}
