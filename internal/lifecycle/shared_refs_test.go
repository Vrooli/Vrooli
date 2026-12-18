package lifecycle

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/baselinefloor"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/packagegov"
	packagefixture "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/scenario"
)

// basShapedRepo mirrors browser-automation-studio's build shape: the api
// replaces the whole repository module and a separately versioned package;
// the ui has pnpm file: dependencies (one governed package that requires
// another, one generated Proto output) and Vite/tsconfig aliases into the
// Proto output.
func basShapedRepo(t *testing.T) (repo string, item scenario.Scenario) {
	t.Helper()
	repo = t.TempDir()
	w := func(rel, content string) {
		testkitgo.WriteFile(t, filepath.Join(repo, filepath.FromSlash(rel)), content)
	}
	w("go.mod", "module example.com/repo\n\ngo 1.22\n")
	w("go.sum", "")
	w("internal/tuning/tuning.go", "package tuning\n\nconst Limit = 1\n")
	w("internal/tuning/deep/deep.go", "package deep\n\nimport \"example.com/repo/internal/tuning\"\n\nconst V = tuning.Limit\n")
	w("internal/unused/unused.go", "package unused\n")
	// A repository-module package outside internal/ (packages/monetization-go
	// in the real repository) that reaches internal packages.
	w("packages/money/money.go", "package money\n\nimport \"example.com/repo/internal/tuning/deep\"\n\nconst Cents = deep.V\n")
	w("packages/apicore/go.mod", "module example.com/apicore\n\ngo 1.22\n")
	w("packages/apicore/server/server.go", "package server\n\nconst Port = 1\n")
	w("packages/proto/gen/typescript/demo/v1/demo.ts", "export const demo = 1;\n")
	w("packages/proto/gen/.vrooli-proto-artifact.json", `{"artifact_id":"art-1"}`)
	packagefixture.WritePackageManifest(t, repo, "widgets", packagefixture.PackageManifest("widgets",
		packagefixture.WithPackageKind(packagegov.KindJSRuntime),
		packagefixture.WithPackageModuleIdentifiers("@vrooli/widgets"),
		packagefixture.WithPackageLifecycle(packagegov.LifecyclePolicy{
			Requires: []string{"icons"},
			Build:    []packagegov.CommandSpec{{Name: "build", Run: []string{"pnpm", "build"}, Outputs: []string{"dist/**"}}},
		}),
	))
	w("packages/widgets/package.json", `{"name":"@vrooli/widgets"}`)
	w("packages/widgets/dist/index.js", "export {};\n")
	packagefixture.WritePackageManifest(t, repo, "icons", packagefixture.PackageManifest("icons",
		packagefixture.WithPackageKind(packagegov.KindJSRuntime),
		packagefixture.WithPackageModuleIdentifiers("@vrooli/icons"),
	))
	w("packages/icons/package.json", `{"name":"@vrooli/icons"}`)

	dir := filepath.Join(repo, "scenarios", "demo")
	w("scenarios/demo/api/go.mod", strings.Join([]string{
		"module example.com/demo",
		"",
		"go 1.22",
		"",
		"require (",
		"\texample.com/repo v0.0.0",
		"\texample.com/apicore v0.0.0",
		")",
		"",
		"replace example.com/repo => ../../..",
		"",
		"replace example.com/apicore => ../../../packages/apicore",
		"",
	}, "\n"))
	w("scenarios/demo/api/main.go", "package main\n\nimport (\n\t\"example.com/apicore/server\"\n\t\"example.com/repo/packages/money\"\n)\n\nfunc main() { _ = server.Port + money.Cents }\n")
	w("scenarios/demo/ui/package.json", `{"dependencies":{"@vrooli/widgets":"file:../../../packages/widgets","@vrooli/proto-types":"file:../../../packages/proto/gen/typescript"}}`)
	w("scenarios/demo/ui/vite.config.ts", "export default { resolve: { alias: { '@vrooli/generated-proto': path.resolve(__dirname, '../../../packages/proto/gen/typescript'), '@local': './src' } } };\n")
	w("scenarios/demo/ui/tsconfig.json", `{"compilerOptions":{"paths":{"@vrooli/proto-types/*":["../../../packages/proto/gen/typescript/*"]}}}`)
	item = scenario.Scenario{
		Slug: "demo",
		Path: dir,
		Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
			"api": {Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}},
			"ui":  {Role: "ui", Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}},
		}},
	}
	return repo, item
}

func TestSharedSourceRootsResolvesBASShapedScenario(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	repo, item := basShapedRepo(t)
	roots, err := SharedSourceRoots(context.Background(), repo, item)
	if err != nil {
		t.Fatalf("SharedSourceRoots: %v", err)
	}
	got := map[string]string{}
	var keptOutputs []string
	for _, root := range roots {
		got[root.Path] = root.Reason
		if root.Path == "packages/widgets" {
			keptOutputs = root.KeepOutputs
		}
	}
	if len(keptOutputs) != 1 || keptOutputs[0] != "dist" {
		t.Fatalf("declared build outputs were not carried into the capture: %v", keptOutputs)
	}
	for _, want := range []string{
		"go.mod",                        // the replaced repository module
		"go.sum",                        //
		"internal/tuning",               // repository-module packages, cut to two levels
		"packages/apicore/go.mod",       // separately versioned module
		"packages/apicore/server",       //
		"packages/money",                // repository-module package outside internal/
		"packages/widgets",              // file: dependency
		"packages/icons",                // its governed requires
		"packages/proto/gen/typescript", // file: + alias + tsconfig paths, cut by nesting
		"packages/proto/gen/.vrooli-proto-artifact.json", // frozen Proto artifact identity
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing root %s (got %v)", want, got)
		}
	}
	for path := range got {
		switch {
		case strings.HasPrefix(path, "scenarios/demo"):
			t.Errorf("the scenario itself is in the restore point, not a shared root: %s", path)
		case path == "internal/unused", path == "packages/proto", path == "packages/proto/gen":
			t.Errorf("a path outside the build closure was frozen: %s", path)
		case strings.HasPrefix(path, "internal/tuning/"), strings.HasPrefix(path, "packages/proto/gen/typescript/"):
			t.Errorf("nested root not compacted: %s", path)
		}
	}
}

// A file: dependency whose declared build outputs are missing cannot be
// frozen: the serving build would read a package nothing rebuilds.
func TestSharedSourceRootsRequiresBuiltOutputs(t *testing.T) {
	repo, item := basShapedRepo(t)
	delete(item.Manifest.Components, "api")
	if err := os.Rename(filepath.Join(repo, "packages/widgets/dist"), filepath.Join(repo, "packages/widgets/unbuilt")); err != nil {
		t.Fatal(err)
	}
	if _, err := SharedSourceRoots(context.Background(), repo, item); err == nil || !strings.Contains(err.Error(), "dist") {
		t.Fatalf("missing outputs: %v", err)
	}
}

// An unresolvable Go closure fails instead of freezing a partial set.
func TestSharedSourceRootsFailsOnBrokenGoClosure(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	repo, item := basShapedRepo(t)
	testkitgo.WriteFile(t, filepath.Join(repo, "scenarios/demo/api/main.go"), "package main\n\nimport \"example.com/missing/pkg\"\n\nfunc main() { pkg.X() }\n")
	if _, err := SharedSourceRoots(context.Background(), repo, item); err == nil || !strings.Contains(err.Error(), "Go compiler closure") {
		t.Fatalf("broken closure: %v", err)
	}
}

func TestSharedSourceRootsUsesExactGoBuildTargets(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	repo, item := basShapedRepo(t)
	write := func(rel, content string) {
		t.Helper()
		testkitgo.WriteFile(t, filepath.Join(repo, filepath.FromSlash(rel)), content)
	}
	write("scenarios/demo/api/selected.go", "//go:build capture_selected\n\npackage main\n\nimport _ \"example.com/repo/packages/selected/active\"\n")
	write("scenarios/demo/api/inactive.go", "//go:build !capture_selected\n\npackage main\n\nimport _ \"example.com/repo/packages/inactive/only\"\n")
	write("scenarios/demo/api/cmd/health/main.go", "package main\n\nimport _ \"example.com/repo/packages/secondaryonly\"\n\nfunc main() {}\n")
	write("packages/selected/active/active.go", "package active\nconst Value = 1\n")
	write("packages/inactive/only/only.go", "package only\nconst Value = 1\n")
	write("packages/secondaryonly/secondary.go", "package secondaryonly\nconst Value = 1\n")
	// If the closure resolver ignores the build's GOWORK=off policy, this
	// malformed workspace file will make go list fail before package resolution.
	workspace := filepath.Join(repo, "go.work")
	write("go.work", "this is intentionally invalid workspace metadata\n")
	t.Setenv("GOWORK", workspace)
	api := item.Manifest.Components["api"]
	api.Build.Tags = []string{"capture_selected"}
	api.Build.Outputs = []scenario.ComponentBuildOutput{{Entry: "./cmd/health", Output: "api/health-api"}}
	item.Manifest.Components["api"] = api

	roots, err := SharedSourceRoots(context.Background(), repo, item)
	if err != nil {
		t.Fatalf("resolve exact Go targets: %v", err)
	}
	got := map[string]bool{}
	for _, root := range roots {
		got[root.Path] = true
	}
	for _, want := range []string{"packages/selected", "packages/secondaryonly"} {
		if !got[want] {
			t.Errorf("selected Go target input root %q missing from %+v", want, roots)
		}
	}
	if got["packages/inactive"] {
		t.Fatalf("package reachable only through the inactive build-tag source was frozen: %+v", roots)
	}
}

func TestSharedSourceRootsMatchesManifestExpandedBuildEnvironment(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	repo, item := basShapedRepo(t)
	item.Manifest.Environment = map[string]string{
		"GOFLAGS": "-tags=${SCENARIO_NAME}",
		"GOROOT":  runtime.GOROOT(),
		"CC":      "cc",
	}
	testkitgo.WriteFile(t, filepath.Join(repo, ".vrooli", "repo-contract.json"), `{"build.go_flags":{"scenario":["-trimpath","-buildvcs=false"]}}`)
	component := item.Manifest.Components["api"]
	testkitgo.WriteFile(t, filepath.Join(repo, "scenarios", "demo", "api", "manifest_tag.go"), "//go:build demo\n\npackage main\n\nimport _ \"example.com/repo/packages/manifestselected\"\n")
	testkitgo.WriteFile(t, filepath.Join(repo, "packages", "manifestselected", "selected.go"), "package manifestselected\nconst Value = 1\n")

	portManager, err := ports.NewManager(repo, t.TempDir())
	if err != nil {
		t.Fatalf("create port manager: %v", err)
	}
	buildEnvironment, err := portManager.BuildEnvironment(item, nil)
	if err != nil {
		t.Fatalf("expand manifest build environment: %v", err)
	}
	if got, want := buildEnvironment.EnvVars["GOFLAGS"], "-tags=demo"; got != want {
		t.Fatalf("expanded GOFLAGS = %q, want %q", got, want)
	}
	targets, err := componentBuildTargets("api", item.SourcePath(), item.Slug, component, builderRegistry[component.Build.Kind], runtime.GOOS, item.Variant)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := componentGoBuildInvocation(repo, item, component, targets[0], targets[0].Output, buildEnvironment.EnvVars)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(invocation.Env, func(value string) bool { return strings.HasPrefix(value, "GOFLAGS=-tags=demo") }) || !slices.ContainsFunc(invocation.Env, func(value string) bool { return strings.HasPrefix(value, "GOROOT=") }) || !slices.Contains(invocation.Env, "CC=cc") {
		t.Fatalf("typed invocation omitted expanded manifest compiler environment: %+v", invocation.Env)
	}
	build := exec.Command(invocation.BuildArgv[0], invocation.BuildArgv[1:]...)
	build.Dir = invocation.Dir
	build.Env = invocation.Env
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build with manifest compiler environment: %v\n%s", err, out)
	}

	closureFlags, err := invocation.goCompilerBuildFlags()
	if err != nil {
		t.Fatal(err)
	}
	closure, err := buildinfo.ResolveGoCompilerInputClosure(buildinfo.GoCompilerInputOptions{
		Root: invocation.Dir, GoCommand: invocation.BuildArgv[0], Environment: invocation.Env,
		ExactEnvironment: true, Target: invocation.Package, BuildFlags: closureFlags,
	})
	if err != nil {
		t.Fatalf("resolve built target closure: %v", err)
	}
	foundPackage := slices.ContainsFunc(closure.Packages, func(pkg buildinfo.GoCompilerInputPackage) bool {
		return pkg.ImportPath == "example.com/repo/packages/manifestselected"
	})
	if !foundPackage {
		t.Fatalf("actual build closure omitted manifest-selected package: %+v", closure.Packages)
	}

	roots, err := SharedSourceRootsWithBuildEnvironment(context.Background(), repo, item, buildEnvironment.EnvVars)
	if err != nil {
		t.Fatalf("resolve capture roots from expanded build environment: %v", err)
	}
	if !slices.ContainsFunc(roots, func(root SharedSourceRoot) bool { return root.Path == "packages/manifestselected" }) {
		t.Fatalf("capture roots omitted manifest-selected shared package: %+v", roots)
	}
	floorRoots := make([]baselinefloor.SharedRoot, 0, len(roots))
	for _, root := range roots {
		floorRoots = append(floorRoots, baselinefloor.SharedRoot{Path: root.Path, Reason: root.Reason, KeepOutputs: root.KeepOutputs})
	}
	captured := filepath.Join(t.TempDir(), "shared")
	if _, _, err := baselinefloor.CaptureSharedSources(repo, captured, floorRoots, false); err != nil {
		t.Fatalf("capture compiler closure roots: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(captured, "packages", "manifestselected", "selected.go")); err != nil || string(data) != "package manifestselected\nconst Value = 1\n" {
		t.Fatalf("captured manifest-selected source = %q, %v", data, err)
	}
}

func TestSharedSourceRootsPassesCancellationToCompilerResolver(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	repo, item := basShapedRepo(t)
	previous := resolveSharedGoCompilerClosure
	t.Cleanup(func() { resolveSharedGoCompilerClosure = previous })
	ctx, cancel := context.WithCancel(context.Background())
	var sawContext bool
	resolveSharedGoCompilerClosure = func(options buildinfo.GoCompilerInputOptions) (buildinfo.GoCompilerInputClosure, error) {
		sawContext = options.Context != nil
		cancel()
		return buildinfo.GoCompilerInputClosure{}, options.Context.Err()
	}
	_, err := SharedSourceRoots(ctx, repo, item)
	if !errors.Is(err, context.Canceled) || !sawContext {
		t.Fatalf("resolver context forwarded=%v, error=%v; want forwarded cancellation", sawContext, err)
	}
}

func TestSharedSourceRootsRejectsExternalLocalReplacement(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	repo := t.TempDir()
	componentDir := filepath.Join(repo, "scenarios", "demo", "api")
	externalDir := t.TempDir()
	testkitgo.WriteFile(t, filepath.Join(componentDir, "go.mod"), "module example.com/demo\n\ngo 1.22\n\nrequire example.com/shared v0.0.0\n\nreplace example.com/shared => "+filepath.ToSlash(externalDir)+"\n")
	testkitgo.WriteFile(t, filepath.Join(componentDir, "main.go"), "package main\nimport _ \"example.com/shared\"\nfunc main() {}\n")
	testkitgo.WriteFile(t, filepath.Join(externalDir, "go.mod"), "module example.com/shared\n\ngo 1.22\n")
	testkitgo.WriteFile(t, filepath.Join(externalDir, "shared.go"), "package shared\nconst Value = 1\n")
	item := scenario.Scenario{Slug: "demo", Path: filepath.Join(repo, "scenarios", "demo"), Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
		"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}},
	}}}
	t.Setenv("GOPROXY", "off")
	if _, err := SharedSourceRoots(context.Background(), repo, item); err == nil || !strings.Contains(err.Error(), "local replacement outside the repository") {
		t.Fatalf("external local replacement error = %v; want actionable freeze refusal", err)
	}
}

// Declared build outputs and data directories are excluded from a restore
// point; source is not.
func TestCaptureExcludePatternsCoverOutputsAndDataDirs(t *testing.T) {
	item := scenario.Scenario{Slug: "demo", Path: "/repo/scenarios/demo", Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{
		"api": {Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}, Run: scenario.ComponentRun{DataDirs: []string{"data/executions"}, LogDir: "logs"}},
		"ui":  {Build: scenario.ComponentBuild{Kind: "pnpm_vite", Dir: "ui"}},
	}}}
	got := strings.Join(CaptureExcludePatterns(item), ",")
	for _, want := range []string{"/api/demo-api", "/ui/dist/", "/data/executions/", "/logs/"} {
		if !strings.Contains(got, want) {
			t.Errorf("patterns %q lack %q", got, want)
		}
	}
}
