package lifecycle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/shell"
)

const goExecutablePath = "/usr/bin/go"

// cannedGoList builds a hostProbeDeps whose goListJSON seam returns a fixed
// payload (or error) and whose lookPath resolves "go". Other fields are nil; the
// adapter under test never touches them.
func cannedGoList(payload []byte, listErr error, goFound bool) hostProbeDeps {
	return hostProbeDeps{
		lookPath: func(name string) (string, error) {
			if name == "go" && goFound {
				return goExecutablePath, nil
			}
			return "", exec.ErrNotFound
		},
		goListJSON: func(string) ([]byte, error) { return payload, listErr },
		readFile: func(path string) ([]byte, error) {
			data, err := os.ReadFile(path)
			if err == nil {
				return data, nil
			}
			if strings.HasSuffix(path, ".sum") {
				return nil, os.ErrNotExist
			}
			if strings.HasSuffix(path, ".mod") {
				return []byte("module fixture\n"), nil
			}
			return []byte(filepath.ToSlash(path)), nil
		},
	}
}

const goListFixture = `
{"ImportPath":"example.test/scenario","Dir":"/repo/scenarios/x/api","GoFiles":["main.go"],"Module":{"Path":"example.test/scenario","Dir":"/repo/scenarios/x/api","GoMod":"/repo/scenarios/x/api/go.mod"}}
{"ImportPath":"example.test/api-core/foo","Dir":"/repo/packages/api-core/foo","GoFiles":["foo.go"],"Module":{"Path":"example.test/api-core","Dir":"/repo/packages/api-core","GoMod":"/repo/packages/api-core/go.mod"}}
{"ImportPath":"fmt","Dir":"/usr/lib/go/src/fmt","Standard":true}
{"ImportPath":"github.com/x/bar","Dir":"/home/u/go/pkg/mod/github.com/x@v1/bar","GoFiles":["bar.go"],"Module":{"Path":"github.com/x","GoMod":"/home/u/go/pkg/mod/github.com/x@v1/go.mod"}}
`

// freshGoListFixture gives the shared resolver a real module root and real
// metadata paths. The resolver asks the selected Go toolchain for effective
// settings even when package-list JSON is supplied by this test seam.
func freshGoListFixture(t *testing.T) (string, string, string, []byte) {
	t.Helper()
	root := t.TempDir()
	componentDir := filepath.Join(root, "scenarios", "x", "api")
	sharedDir := filepath.Join(root, "packages", "api-core")
	externalRoot := t.TempDir()
	externalDir := filepath.Join(externalRoot, "bar")
	for _, dir := range []string{componentDir, sharedDir, externalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(componentDir, "go.mod"):     "module example.test/scenario\n\ngo 1.24\n",
		filepath.Join(componentDir, "main.go"):    "package main\nfunc main() {}\n",
		filepath.Join(root, "packages", "go.mod"): "module example.test/api-core\n\ngo 1.24\n",
		filepath.Join(sharedDir, "foo.go"):        "package foo\n",
		filepath.Join(externalRoot, "go.mod"):     "module github.com/x\n\ngo 1.24\n",
		filepath.Join(externalDir, "bar.go"):      "package bar\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fmtDir := filepath.Join(runtime.GOROOT(), "src", "fmt")
	packages := []map[string]any{
		{"ImportPath": "example.test/scenario", "Dir": componentDir, "GoFiles": []string{"main.go"}, "Module": map[string]any{"Path": "example.test/scenario", "Dir": componentDir, "GoMod": filepath.Join(componentDir, "go.mod")}},
		{"ImportPath": "example.test/api-core/foo", "Dir": sharedDir, "GoFiles": []string{"foo.go"}, "Module": map[string]any{"Path": "example.test/api-core", "Dir": filepath.Join(root, "packages"), "GoMod": filepath.Join(root, "packages", "go.mod")}},
		{"ImportPath": "fmt", "Dir": fmtDir, "GoFiles": []string{"fmt.go"}, "Standard": true},
		{"ImportPath": "github.com/x/bar", "Dir": externalDir, "GoFiles": []string{"bar.go"}, "Module": map[string]any{"Path": "github.com/x", "Dir": externalRoot, "GoMod": filepath.Join(externalRoot, "go.mod")}},
	}
	var stream bytes.Buffer
	for _, pkg := range packages {
		wire, err := json.Marshal(pkg)
		if err != nil {
			t.Fatal(err)
		}
		stream.Write(wire)
		stream.WriteByte('\n')
	}
	return root, componentDir, externalRoot, stream.Bytes()
}

func TestGoListFreshnessInputs_PreciseClosure(t *testing.T) {
	root, componentDir, externalRoot, payload := freshGoListFixture(t)
	got, ok := goListFreshnessInputs(componentDir, root, cannedGoList(payload, nil, true))
	if !ok {
		_, err := goListFreshnessProjectionForInvocationContext(context.Background(), goBuildInvocation{Dir: componentDir, Package: ".", Target: filepath.Join(componentDir, "api"), BuildArgv: goModuleBuildArgv(), Env: lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"})}, root, cannedGoList(payload, nil, true))
		t.Fatalf("expected adapter to succeed: %v", err)
	}
	externalRel, err := filepath.Rel(root, externalRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.ToSlash(filepath.Join(externalRel, "bar", "bar.go")),
		filepath.ToSlash(filepath.Join(externalRel, "go.mod")),
		"packages/api-core/foo.go",
		"packages/go.mod",
		"scenarios/x/api/main.go",
		"scenarios/x/api/go.mod",
	}
	slices.Sort(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inputs mismatch:\n got=%v\nwant=%v", got, want)
	}
}

func TestGoListFreshnessInputsContextCancelsResolver(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "x", "api")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"go.mod":  "module example.test/x\n",
		"go.sum":  "",
		"main.go": "package main\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	started := make(chan struct{})
	deps := cannedGoList([]byte(goListFixture), nil, true)
	deps.cache = &hostProbeCache{goToolchain: "go version test", goToolchainOK: true}
	deps.readFile = os.ReadFile
	deps.goListJSONContext = func(ctx context.Context, _ string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan bool, 1)
	go func() {
		_, ok := goListFreshnessInputsContext(ctx, dir, root, deps)
		result <- ok
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(time.Second):
		cancel()
		t.Fatal("go list resolver did not start")
	}
	select {
	case ok := <-result:
		if ok || !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("closure ok=%v context error=%v, want canceled/unavailable", ok, ctx.Err())
		}
	case <-time.After(time.Second):
		t.Fatal("go list resolver kept running after caller cancellation")
	}
}

func TestGoListFreshnessProjectionPropagatesCancellationToCompilerResolver(t *testing.T) {
	root, componentDir, _, payload := freshGoListFixture(t)
	started := make(chan buildinfo.GoCompilerInputOptions, 1)
	deps := cannedGoList(payload, nil, true)
	deps.resolveCompilerInputClosure = func(options buildinfo.GoCompilerInputOptions) (buildinfo.GoCompilerInputClosure, error) {
		started <- options
		<-options.Context.Done()
		return buildinfo.GoCompilerInputClosure{}, options.Context.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	invocation := goBuildInvocation{Dir: componentDir, Package: ".", Target: filepath.Join(componentDir, "api"), BuildArgv: goModuleBuildArgv(), Env: lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"})}
	go func() {
		_, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, root, deps)
		done <- err
	}()
	options := <-started
	if options.Context != ctx {
		t.Fatal("compiler closure resolver received a different context")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled closure resolution error = %v, want context.Canceled", err)
	}
}

func TestFreshnessReportByNameContextReturnsWhenAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (&Runner{}).FreshnessReportByNameContext(ctx, "browser-automation-studio", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("freshness error = %v, want context.Canceled", err)
	}
}

func TestClosureCache_HitSkipsGoList(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.sum"), []byte("sum-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(sourcePath, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := []byte(fmt.Sprintf("{\"ImportPath\":\"example.test/cache\",\"Dir\":%q,\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/cache\",\"Dir\":%q,\"GoMod\":%q}}\n", dir, dir, filepath.Join(dir, "go.mod")))
	calls := 0
	reads := make(map[string]int)
	deps := hostProbeDeps{
		readFile: func(path string) ([]byte, error) {
			reads[filepath.Clean(path)]++
			return os.ReadFile(path)
		},
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListJSON: func(string) ([]byte, error) {
			calls++
			return payload, nil
		},
	}
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("first closure lookup did not succeed")
	}
	reads[filepath.Clean(sourcePath)] = 0
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("cached closure lookup did not succeed")
	}
	if reads[filepath.Clean(sourcePath)] != 1 {
		t.Fatalf("warm cache read main.go %d times, want once", reads[filepath.Clean(sourcePath)])
	}
	if calls != 1 {
		t.Fatalf("go list calls = %d, want one durable-cache miss", calls)
	}
	if _, err := os.Stat(closureCachePath(dir)); err != nil {
		t.Fatalf("closure cache was not written: %v", err)
	}
}

func TestClosureCache_MissOnGoModChange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	deps := hostProbeDeps{
		readFile: os.ReadFile,
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListJSON: func(string) ([]byte, error) {
			calls++
			return []byte(fmt.Sprintf("{\"ImportPath\":\"example.test/cache\",\"Dir\":%q,\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/cache\",\"Dir\":%q,\"GoMod\":%q}}\n", dir, dir, filepath.Join(dir, "go.mod"))), nil
		},
	}
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("initial closure lookup did not succeed")
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example/v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("post-change closure lookup did not succeed")
	}
	if calls != 2 {
		t.Fatalf("go list calls = %d, want cache miss after go.mod change", calls)
	}
}

func TestClosureCache_MissOnSourceImportChange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	deps := hostProbeDeps{
		readFile: os.ReadFile,
		walkDir:  filepath.WalkDir,
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListJSON: func(string) ([]byte, error) {
			calls++
			return []byte(fmt.Sprintf("{\"ImportPath\":\"example.test/cache\",\"Dir\":%q,\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/cache\",\"Dir\":%q,\"GoMod\":%q}}\n", dir, dir, filepath.Join(dir, "go.mod"))), nil
		},
	}
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("initial closure lookup did not succeed")
	}
	info, err := os.Stat(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"changed\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(mainPath, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, ok := goListFreshnessInputs(dir, dir, deps); !ok {
		t.Fatal("post-source-change closure lookup did not succeed")
	}
	if calls != 2 {
		t.Fatalf("go list calls after source import change = %d, want two", calls)
	}
}

func TestClosureCache_ModuleDigestCoversNestedCompilerSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo", "api")
	nested := filepath.Join(dir, "internal", "worker")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		filepath.Join(dir, "go.mod"):       "module example\n",
		filepath.Join(dir, "main.go"):      "package main\n",
		filepath.Join(nested, "worker.go"): "package worker\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	deps := hostProbeDeps{readFile: os.ReadFile, walkDir: filepath.WalkDir}
	inputs := []string{"scenarios/demo/api", "scenarios/demo/api/internal/worker"}
	key := func() string {
		return newClosureFingerprinter(deps).cacheKey(dir, root, "go version test", inputs, deps)
	}
	base := key()
	if err := os.WriteFile(filepath.Join(nested, "worker.go"), []byte("package worker\nfunc changed() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goChanged := key()
	if goChanged == base {
		t.Fatal("nested Go compiler source change did not invalidate the module digest")
	}
	if err := os.WriteFile(filepath.Join(nested, "worker.c"), []byte("int changed(void) { return 1; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cAdded := key()
	if cAdded == goChanged {
		t.Fatal("new nested C compiler source did not invalidate the module digest")
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("documentation only"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := key(); got != cAdded {
		t.Fatal("non-compiler documentation changed the module digest")
	}
}

func TestClosureCache_IncompleteModuleWalkKeepsPackageFallback(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo", "api")
	nested := filepath.Join(dir, "internal", "worker")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		filepath.Join(dir, "go.mod"):       "module example\n",
		filepath.Join(dir, "main.go"):      "package main\n",
		filepath.Join(nested, "worker.go"): "package worker\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	deps := hostProbeDeps{
		readFile: os.ReadFile,
		walkDir: func(walkRoot string, fn fs.WalkDirFunc) error {
			if filepath.Clean(walkRoot) == filepath.Clean(dir) {
				return errors.New("injected component walk failure")
			}
			return filepath.WalkDir(walkRoot, fn)
		},
	}
	inputs := []string{"scenarios/demo/api", "scenarios/demo/api/internal/worker"}
	key := func() string {
		return newClosureFingerprinter(deps).cacheKey(dir, root, "go version test", inputs, deps)
	}
	before := key()
	if err := os.WriteFile(filepath.Join(nested, "worker.go"), []byte("package worker\nfunc changed() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if key() == before {
		t.Fatal("package-level fallback did not preserve nested source invalidation")
	}
}

func TestClosureCache_IgnoresUnrelatedRepositorySource(t *testing.T) {
	repoRoot := t.TempDir()
	moduleDir := filepath.Join(repoRoot, "scenarios", "demo", "api")
	localPackageDir := filepath.Join(repoRoot, "packages", "shared")
	unrelatedDir := filepath.Join(repoRoot, "scenarios", "other", "api")
	for _, dir := range []string{moduleDir, localPackageDir, unrelatedDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "go.mod"), []byte("module github.com/vrooli/vrooli\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	module := "module example\n\nrequire github.com/vrooli/vrooli v0.0.0\n\nreplace github.com/vrooli/vrooli => ../../..\n"
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{
		filepath.Join(moduleDir, "main.go"),
		filepath.Join(localPackageDir, "shared.go"),
		filepath.Join(unrelatedDir, "other.go"),
	} {
		if err := os.WriteFile(file, []byte("package example\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	payload := []byte(fmt.Sprintf(
		"{\"ImportPath\":\"example.test/component\",\"Dir\":%q,\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/component\",\"Dir\":%q,\"GoMod\":%q}}\n{\"ImportPath\":\"github.com/vrooli/vrooli/internal/shared\",\"Dir\":%q,\"GoFiles\":[\"shared.go\"],\"Module\":{\"Path\":\"github.com/vrooli/vrooli\",\"Dir\":%q,\"GoMod\":%q,\"Replace\":{\"Path\":\"github.com/vrooli/vrooli\",\"Dir\":%q}}}\n",
		moduleDir, moduleDir, filepath.Join(moduleDir, "go.mod"),
		localPackageDir, repoRoot, filepath.Join(repoRoot, "go.mod"), repoRoot,
	))
	calls := 0
	deps := hostProbeDeps{
		readFile: os.ReadFile,
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListJSON: func(string) ([]byte, error) {
			calls++
			return payload, nil
		},
	}
	if _, ok := goListFreshnessInputs(moduleDir, repoRoot, deps); !ok {
		t.Fatal("initial closure lookup did not succeed")
	}
	if err := os.WriteFile(filepath.Join(unrelatedDir, "other.go"), []byte("package example\n\nfunc changed() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := goListFreshnessInputs(moduleDir, repoRoot, deps); !ok {
		t.Fatal("closure lookup after unrelated source change did not succeed")
	}
	if calls != 1 {
		t.Fatalf("go list calls after unrelated source change = %d, want cached closure hit", calls)
	}
}

func TestGoListFreshnessInputs_Fallbacks(t *testing.T) {
	tests := []struct {
		name string
		deps hostProbeDeps
	}{
		{"nil seam", hostProbeDeps{lookPath: func(string) (string, error) { return goExecutablePath, nil }}},
		{"go missing", cannedGoList([]byte(goListFixture), nil, false)},
		{"command error", cannedGoList(nil, errors.New("exit 1"), true)},
		{"empty output", cannedGoList([]byte("  \n"), nil, true)},
		{"malformed stream", cannedGoList([]byte(`{"Dir":"/repo/a"} {bogus`), nil, true)},
		{"no repo-local pkgs", cannedGoList([]byte(`{"Dir":"/usr/lib/go/src/fmt","Standard":true}`), nil, true)},
		{"empty repo root", cannedGoList([]byte(goListFixture), nil, true)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := "/repo"
			if tc.name == "empty repo root" {
				repo = ""
			}
			if inputs, ok := goListFreshnessInputs("/repo/scenarios/x/api", repo, tc.deps); ok {
				t.Fatalf("expected fallback (ok=false), got inputs=%v", inputs)
			}
		})
	}
}

func TestBuilderFreshnessFailsClosedOnFirstGoListError(t *testing.T) {
	root := t.TempDir()
	moduleDir := filepath.Join(root, "scenarios", "demo", "api")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module example.test/demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cache := &hostProbeCache{goToolchain: "go version go1.24 linux/amd64", goToolchainOK: true}
	deps := hostProbeDeps{
		cache:    cache,
		readFile: os.ReadFile,
		walkDir:  filepath.WalkDir,
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListJSON: func(string) ([]byte, error) {
			calls++
			return nil, errors.New("controlled go list failure")
		},
	}

	_, err := componentFreshnessArtifacts(filepath.Dir(moduleDir), root, scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}}, deps)
	if err == nil || !strings.Contains(err.Error(), "controlled go list failure") {
		t.Fatalf("builderFreshnessInputs error = %v, want fail-closed closure error", err)
	}
	if calls != 1 {
		t.Fatalf("go list calls = %d, want one failed attempt", calls)
	}
}

// Every compiled package contributes its source, including external module-cache
// source. Dropping it could make a changed compiler input read as fresh.
func TestGoListFreshnessInputs_TracksExternalCompilerInputs(t *testing.T) {
	root, componentDir, _, payload := freshGoListFixture(t)
	deps := cannedGoList(payload, nil, true)
	invocation := goBuildInvocation{Dir: componentDir, Package: ".", Target: filepath.Join(componentDir, "api"), BuildArgv: goModuleBuildArgv(), Env: lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"})}
	projection, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, root, deps)
	if err != nil {
		t.Fatalf("resolve closure: %v", err)
	}
	if !slices.ContainsFunc(projection.AllFiles, func(path string) bool { return strings.HasSuffix(path, "/bar/bar.go") }) {
		t.Fatalf("external package source missing from compatibility inputs: %v", projection.AllFiles)
	}
	if len(projection.ExternalInputs) == 0 || projection.ExternalInputs[0].Digest == "" {
		t.Fatalf("external compiler inputs lack typed digest records: %+v", projection.ExternalInputs)
	}
	if slices.ContainsFunc(projection.RepositoryFiles, func(path string) bool { return strings.HasSuffix(path, "/bar/bar.go") }) {
		t.Fatalf("external compiler input was represented as a repository source: %v", projection.RepositoryFiles)
	}
	if !slices.Contains(projection.RepositoryFiles, "scenarios/x/api/main.go") {
		t.Fatalf("repository source missing from freshness projection: %v", projection.RepositoryFiles)
	}
	if slices.Contains(projection.AllFiles, "../usr/lib/go/src/fmt/fmt.go") {
		t.Fatalf("standard library source leaked into component inputs: %v", projection.AllFiles)
	}
	if projection.AuthorityFingerprint == "" || projection.ClosureFingerprint == "" {
		t.Fatalf("shared compiler authority fingerprints missing: %+v", projection)
	}
}

func TestGoListFreshnessInputs_DifferentVolumeExternalClosureBypassesCache(t *testing.T) {
	root, componentDir, externalRoot, payload := freshGoListFixture(t)
	deps := cannedGoList(payload, nil, true)
	listCalls := 0
	deps.goListJSON = func(string) ([]byte, error) {
		listCalls++
		return payload, nil
	}
	deps.relativePath = func(base, target string) (string, error) {
		if pathUnderRoot(externalRoot, target) {
			return "", errors.New("injected different-volume path")
		}
		return filepath.Rel(base, target)
	}
	invocation := goBuildInvocation{Dir: componentDir, Package: ".", Target: filepath.Join(componentDir, "api"), BuildArgv: goModuleBuildArgv(), Env: lifecycleStepEnv(phasesSetup, map[string]string{"GOWORK": "off"})}
	first, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, root, deps)
	if err != nil {
		t.Fatalf("resolve cross-volume closure: %v", err)
	}
	if !slices.ContainsFunc(first.AllFiles, filepath.IsAbs) {
		t.Fatalf("fixture did not project an unrepresentable external path: %v", first.AllFiles)
	}
	if _, err := os.Stat(closureCachePath(componentDir)); !os.IsNotExist(err) {
		t.Fatalf("closure cache was written for unrepresentable paths: %v", err)
	}
	second, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, root, deps)
	if err != nil {
		t.Fatalf("resolve repeated cross-volume closure: %v", err)
	}
	if listCalls != 2 {
		t.Fatalf("cross-volume closure was served from cache; go list calls=%d", listCalls)
	}
	if err := os.WriteFile(filepath.Join(externalRoot, "bar", "bar.go"), []byte("package bar\nconst Changed = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	third, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, root, deps)
	if err != nil {
		t.Fatalf("resolve mutated cross-volume closure: %v", err)
	}
	if listCalls != 3 || third.ClosureFingerprint == second.ClosureFingerprint {
		t.Fatalf("external source mutation was not re-resolved: calls=%d before=%s after=%s", listCalls, second.ClosureFingerprint, third.ClosureFingerprint)
	}
}

func TestGoCompilerClosureResolverFailureIsTypedAndActionable(t *testing.T) {
	invocation := goBuildInvocation{Dir: "/repo/scenarios/x/api", Package: "./cmd/server", Target: "/repo/scenarios/x/api/server", BuildArgv: []string{"go", "build", "-o", "/tmp/server", "./cmd/server"}, Env: []string{"GOWORK=off"}}
	deps := hostProbeDeps{
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		goListInvocation: func(context.Context, goBuildInvocation) ([]byte, error) {
			return nil, errors.New("fixture resolver failure")
		},
	}
	_, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, "/repo", deps)
	var closureErr *goCompilerClosureError
	if !errors.As(err, &closureErr) {
		t.Fatalf("error = %T %v; want typed Go compiler closure failure", err, err)
	}
	if closureErr.Target != invocation.Target || closureErr.Package != invocation.Package || !strings.Contains(closureErr.Error(), "fixture resolver failure") {
		t.Fatalf("closure error is not actionable: %+v", closureErr)
	}
}

func TestGoBuildInvocationListArgvRetainsPackageSelectionFlags(t *testing.T) {
	invocation := goBuildInvocation{
		Dir:     "/repo/scenarios/demo/api",
		Package: "./cmd/server",
		Target:  "/repo/scenarios/demo/api/server",
		BuildArgv: []string{
			"go", "build", "-trimpath", "-tags", "fast,linux", "-overlay", "overlay.json",
			"-modfile=go.alt.mod", "-buildvcs=false", "-o", "/tmp/server", "./cmd/server",
		},
		Env: []string{"GOWORK=off", "GOFLAGS=-mod=mod"},
	}
	got, err := invocation.goListArgv("/usr/bin/go")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/usr/bin/go", "list", "-deps", "-compiled", "-json", "-trimpath", "-tags", "fast,linux",
		"-overlay", "overlay.json", "-modfile=go.alt.mod", "-buildvcs=false", "./cmd/server",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("go list argv = %q, want %q", got, want)
	}
	if invocation.cacheIdentity() == (goBuildInvocation{Dir: invocation.Dir, Package: ".", Target: invocation.Target, BuildArgv: invocation.BuildArgv, Env: invocation.Env}).cacheIdentity() {
		t.Fatal("package entry must be part of the closure identity")
	}
}

func TestGoDriverResolutionMatchesBuildCommandProcessPath(t *testing.T) {
	fakeBin := t.TempDir()
	fakeGo := filepath.Join(fakeBin, "go")
	if err := os.WriteFile(fakeGo, []byte("#!/bin/sh\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	invocation := goBuildInvocation{
		Dir: filepath.Join(t.TempDir(), "module"), Package: ".", Target: "app",
		BuildArgv: []string{"go", "build", "-o", "app", "."},
		Env:       []string{"PATH=" + fakeBin},
	}
	want, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain unavailable")
	}
	got, err := goDriverForInvocation(invocation, exec.LookPath)
	if err != nil {
		t.Fatal(err)
	}
	command := shell.NewCommandContext(context.Background(), invocation.BuildArgv[0], invocation.BuildArgv[1:]...)
	if got != want || command.Path != want || got == fakeGo {
		t.Fatalf("driver resolution got=%q build-command=%q want lifecycle PATH %q; manifest PATH candidate=%q", got, command.Path, want, fakeGo)
	}
}

func TestGoListClosureTracksExternalLocalReplacement(t *testing.T) {
	repoRoot := t.TempDir()
	componentDir := filepath.Join(repoRoot, "scenarios", "demo", "api")
	replaceRoot := t.TempDir()
	replacePackage := filepath.Join(replaceRoot, "shared")
	for _, dir := range []string{componentDir, replacePackage} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(componentDir, "go.mod"):      "module example.test/demo\n",
		filepath.Join(componentDir, "main.go"):     "package main\n",
		filepath.Join(replaceRoot, "go.mod"):       "module example.test/shared\n",
		filepath.Join(replacePackage, "shared.go"): "package shared\nfunc Value() int { return 1 }\n",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// go list emits a stream of objects, not a JSON array.
	var packageStream bytes.Buffer
	for _, pkg := range []map[string]any{
		{"ImportPath": "example.test/component", "Dir": componentDir, "GoFiles": []string{"main.go"}, "Module": map[string]any{"Path": "example.test/component", "Dir": componentDir, "GoMod": filepath.Join(componentDir, "go.mod")}},
		{"ImportPath": "example.test/shared", "Dir": replacePackage, "GoFiles": []string{"shared.go"}, "Module": map[string]any{"Path": "example.test/shared", "Dir": replaceRoot, "GoMod": filepath.Join(replaceRoot, "go.mod"), "Replace": map[string]any{"Dir": replaceRoot}}},
	} {
		wire, _ := json.Marshal(pkg)
		packageStream.Write(wire)
		packageStream.WriteByte('\n')
	}
	calls := 0
	deps := hostProbeDeps{
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		readFile: os.ReadFile,
		goListInvocation: func(_ context.Context, actual goBuildInvocation) ([]byte, error) {
			calls++
			if actual.Package != "./cmd/server" || !slices.Contains(actual.BuildArgv, "-tags") || !slices.Contains(actual.BuildArgv, "fixture") {
				t.Fatalf("resolver invocation lost target build context: %+v", actual)
			}
			return packageStream.Bytes(), nil
		},
	}
	invocation := goBuildInvocation{Dir: componentDir, Package: "./cmd/server", Target: filepath.Join(componentDir, "server"), BuildArgv: []string{"go", "build", "-tags", "fixture", "-o", filepath.Join(componentDir, "server"), "./cmd/server"}, Env: []string{"GOWORK=off"}}
	inputs, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, repoRoot, deps)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(repoRoot, filepath.Join(replacePackage, "shared.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(inputs, filepath.ToSlash(rel)) {
		t.Fatalf("external local replacement source missing from inputs: %v", inputs)
	}
	spec := cliutil.FreshnessSpec{SourceRoot: componentDir, ContextRoot: repoRoot, Inputs: inputs}
	before, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(replacePackage, "shared.go"), []byte("package shared\nfunc Value() int { return 2 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, repoRoot, deps); err != nil {
		t.Fatal(err)
	}
	after, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if before == after || calls != 2 {
		t.Fatalf("external source fingerprint unchanged or closure resolver calls=%d", calls)
	}
}

func TestGoListClosureTracksOverlayFilesAndRejectsPackageErrors(t *testing.T) {
	root := t.TempDir()
	moduleDir := filepath.Join(root, "api")
	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(moduleDir, "main.go")
	overlaySource := filepath.Join(moduleDir, "generated", "main.go")
	overlayPath := filepath.Join(moduleDir, "overlay.json")
	for path, content := range map[string]string{
		filepath.Join(moduleDir, "go.mod"): "module example.test/overlay\n",
		original:                           "package main\nfunc main() {}\n",
		overlaySource:                      "package main\nfunc main() { println(2) }\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	overlayJSON, _ := json.Marshal(map[string]any{"Replace": map[string]string{original: overlaySource}})
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	payload := []byte(fmt.Sprintf("{\"ImportPath\":\"example.test/overlay\",\"Dir\":%q,\"CompiledGoFiles\":[%q],\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/overlay\",\"Dir\":%q,\"GoMod\":%q}}\n", moduleDir, original, moduleDir, filepath.Join(moduleDir, "go.mod")))
	deps := hostProbeDeps{
		lookPath: func(string) (string, error) { return goExecutablePath, nil },
		readFile: os.ReadFile,
		goListInvocation: func(_ context.Context, actual goBuildInvocation) ([]byte, error) {
			argv, err := actual.goListArgv(goExecutablePath)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(argv, "-overlay") || !slices.Contains(argv, overlayPath) || !slices.Contains(argv, "-tags=overlay_test") {
				t.Fatalf("go list lost overlay or tags: %q", argv)
			}
			return payload, nil
		},
	}
	invocation := goBuildInvocation{Dir: moduleDir, Package: ".", Target: filepath.Join(moduleDir, "api"), BuildArgv: []string{"go", "build", "-tags=overlay_test", "-overlay", overlayPath, "-o", filepath.Join(moduleDir, "api"), "."}, Env: []string{"GOWORK=off"}}
	inputs, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, root, deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.ToSlash(filepath.Join("api", "generated", "main.go"))} {
		if !slices.Contains(inputs, path) {
			t.Errorf("overlay input %q missing from %v", path, inputs)
		}
	}
	var cached closureCache
	cacheData, err := os.ReadFile(closureCachePath(moduleDir))
	if err != nil || json.Unmarshal(cacheData, &cached) != nil {
		t.Fatalf("read overlay closure cache: %v", err)
	}
	if !slices.Contains(cached.Inputs, filepath.ToSlash(filepath.Join("api", "overlay.json"))) || slices.Contains(cached.Files, filepath.ToSlash(filepath.Join("api", "overlay.json"))) {
		t.Fatalf("overlay descriptor should refresh closure cache but not fingerprint compiler output: %+v", cached)
	}
	if slices.Contains(inputs, filepath.ToSlash(filepath.Join("api", "main.go"))) {
		t.Fatalf("overlaid original should not be treated as the compiled file: %v", inputs)
	}

	for index, diagnostic := range []string{
		`{"Dir":"/pkg","GoFiles":["a.go"],"Incomplete":true}`,
		`{"Dir":"/pkg","GoFiles":["a.go"],"Error":{"Err":"bad package"}}`,
		`{"Dir":"/pkg","GoFiles":["a.go"],"DepsErrors":[{"Err":"bad dependency"}]}`,
	} {
		deps.goListInvocation = func(context.Context, goBuildInvocation) ([]byte, error) { return []byte(diagnostic), nil }
		diagnosticInvocation := invocation
		diagnosticInvocation.Target = fmt.Sprintf("%s-error-%d", invocation.Target, index)
		if _, err := goListFreshnessInputsForInvocationContext(context.Background(), diagnosticInvocation, root, deps); err == nil {
			t.Errorf("package diagnostic %s was accepted", diagnostic)
		}
	}
}

func TestGoListInvocationMatchesRealPackageTagsAndOverlay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	repoRoot := t.TempDir()
	moduleDir := filepath.Join(repoRoot, "scenarios", "demo", "api")
	featureDir := filepath.Join(moduleDir, "feature")
	commandDir := filepath.Join(moduleDir, "cmd", "server")
	overlayDir := filepath.Join(moduleDir, "generated")
	assetsDir := filepath.Join(featureDir, "assets")
	for _, dir := range []string{featureDir, commandDir, overlayDir, assetsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	original := filepath.Join(featureDir, "fast.go")
	overlaySource := filepath.Join(overlayDir, "fast.go")
	overlayPath := filepath.Join(moduleDir, "overlay.json")
	for path, content := range map[string]string{
		filepath.Join(moduleDir, "go.mod"):   "module example.test/lifecycle\n\ngo 1.24\n",
		filepath.Join(commandDir, "main.go"): "package main\nimport \"example.test/lifecycle/feature\"\nfunc main() { _ = feature.Value() }\n",
		original:                             "//go:build lifecycle_fast\npackage feature\nimport _ \"embed\"\n//go:embed assets/*.txt\nvar asset string\nfunc Value() int { return 1 }\n",
		filepath.Join(featureDir, "slow.go"): "//go:build !lifecycle_fast\npackage feature\nfunc Value() int { return 0 }\n",
		overlaySource:                        "//go:build lifecycle_fast\npackage feature\nimport _ \"embed\"\n//go:embed assets/*.txt\nvar asset string\nfunc Value() int { return 2 }\n",
		filepath.Join(assetsDir, "one.txt"):  "one",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	overlayJSON, _ := json.Marshal(map[string]any{"Replace": map[string]string{original: overlaySource}})
	if err := os.WriteFile(overlayPath, overlayJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	invocation := goBuildInvocation{
		Dir:       moduleDir,
		Package:   "./cmd/server",
		Target:    filepath.Join(moduleDir, "server"),
		BuildArgv: []string{"go", "build", "-buildvcs=false", "-tags=lifecycle_fast", "-overlay", overlayPath, "-o", filepath.Join(moduleDir, "server"), "./cmd/server"},
		Env:       lifecycleStepEnvFrom(os.Environ(), phasesSetup, map[string]string{"GOWORK": "off"}),
	}
	deps := defaultHostProbeDeps()
	deps.cache = &hostProbeCache{}
	inputs, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, repoRoot, deps)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, input := range inputs {
		paths[filepath.ToSlash(input)] = true
	}
	for _, mustExist := range []string{
		"scenarios/demo/api/cmd/server/main.go",
		"scenarios/demo/api/generated/fast.go",
	} {
		if !paths[mustExist] {
			t.Errorf("exact Go closure missing %q: %v", mustExist, inputs)
		}
	}
	var cached closureCache
	cacheData, err := os.ReadFile(closureCachePath(moduleDir))
	if err != nil || json.Unmarshal(cacheData, &cached) != nil {
		t.Fatalf("read real overlay closure cache: %v", err)
	}
	if !slices.Contains(cached.Inputs, "scenarios/demo/api/overlay.json") || slices.Contains(cached.Files, "scenarios/demo/api/overlay.json") {
		t.Fatalf("overlay descriptor was not separated into cache watches: %+v", cached)
	}
	addedEmbed := filepath.Join(assetsDir, "two.txt")
	if err := os.WriteFile(addedEmbed, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	withAdded, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, repoRoot, deps)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(withAdded, "scenarios/demo/api/feature/assets/two.txt") {
		t.Fatalf("new embed-pattern match was not added: %v", withAdded)
	}
	if err := os.Remove(addedEmbed); err != nil {
		t.Fatal(err)
	}
	withRemoved, err := goListFreshnessInputsForInvocationContext(context.Background(), invocation, repoRoot, deps)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(withRemoved, "scenarios/demo/api/feature/assets/two.txt") {
		t.Fatalf("removed embed-pattern match remained: %v", withRemoved)
	}
	for _, mustNotExist := range []string{
		"scenarios/demo/api/feature/fast.go",
		"scenarios/demo/api/feature/slow.go",
	} {
		if paths[mustNotExist] {
			t.Errorf("non-compiler source %q entered closure: %v", mustNotExist, inputs)
		}
	}
	spec := cliutil.FreshnessSpec{SourceRoot: moduleDir, ContextRoot: repoRoot, Inputs: inputs}
	before, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlaySource, []byte("//go:build lifecycle_fast\npackage feature\nfunc Value() int { return 3 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("changing the active overlay source did not invalidate the compiler fingerprint")
	}
}

// TestGoListFreshnessInputs_RealRepo runs the adapter end-to-end with the real
// Go toolchain against an in-repo scenario, proving the headline correctness
// claims on live data: (1) genuinely-imported repo-root-replace packages (under
// packages/) ARE in the input set — the false negative the static fallback has;
// (2) unrelated scenarios are NOT — the false positive the mtime walk had.
// tidiness-manager is used because it is a self-contained in-repo module with
// a complete go.sum; image-tools is an optional media module whose generated
// protobuf dependency is not part of this lifecycle contract.
func TestGoListFreshnessInputs_RealRepo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real go list in -short mode")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain unavailable")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	apiDir := filepath.Join(repoRoot, "scenarios", "tidiness-manager", "api")
	if _, err := os.Stat(filepath.Join(apiDir, "go.mod")); err != nil {
		t.Skipf("tidiness-manager api module not present: %v", err)
	}

	inputs, ok := goListFreshnessInputs(apiDir, repoRoot, defaultHostProbeDeps())
	if !ok {
		t.Fatal("expected real go list to resolve the import closure")
	}

	var hasOwnSource, hasPackage bool
	for _, in := range inputs {
		switch {
		case in == "scenarios/tidiness-manager/api/main.go":
			hasOwnSource = true
		case strings.HasPrefix(in, "packages/"):
			hasPackage = true
		case strings.HasPrefix(in, "scenarios/") && !strings.HasPrefix(in, "scenarios/tidiness-manager/"):
			t.Errorf("input set leaks an unrelated scenario: %q", in)
		}
	}
	if !hasOwnSource {
		t.Errorf("input set missing the binary's compiled main.go; got %v", inputs)
	}
	if !hasPackage {
		t.Errorf("input set missing imported packages/* (repo-root-replace false-negative not closed); got %v", inputs)
	}
}

func TestPathUnderRoot(t *testing.T) {
	cases := []struct {
		root, target string
		want         bool
	}{
		{"/repo", "/repo", true},
		{"/repo", "/repo/a/b", true},
		{"/repo", "/repository", false}, // prefix-but-not-subpath guard
		{"/repo", "/other", false},
	}
	for _, c := range cases {
		if got := pathUnderRoot(c.root, c.target); got != c.want {
			t.Errorf("pathUnderRoot(%q,%q)=%v want %v", c.root, c.target, got, c.want)
		}
	}
}

func TestGoClosureTracksIndependentComponentSourceOutsideRepo(t *testing.T) {
	repo, component := t.TempDir(), t.TempDir()
	dependency := filepath.Join(repo, "packages", "shared")
	if err := os.MkdirAll(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(component, "main.go")
	for path, data := range map[string]string{source: "package main\nfunc main(){}\n", filepath.Join(component, "go.mod"): "module independent\n", filepath.Join(dependency, "shared.go"): "package shared\n"} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	payload := []byte(fmt.Sprintf("{\"ImportPath\":\"example.test/component\",\"Dir\":%q,\"GoFiles\":[\"main.go\"],\"Module\":{\"Path\":\"example.test/component\",\"GoMod\":%q}}\n{\"ImportPath\":\"example.test/dependency\",\"Dir\":%q,\"GoFiles\":[\"shared.go\"]}\n", component, filepath.Join(component, "go.mod"), dependency))
	deps := cannedGoList(payload, nil, true)
	deps.readFile = os.ReadFile
	inputs, ok := goListFreshnessInputs(component, repo, deps)
	if !ok {
		t.Fatal("closure unavailable")
	}
	spec := cliutil.FreshnessSpec{SourceRoot: component, ContextRoot: repo, Inputs: inputs}
	before, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("package main\nfunc main(){ println(1) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := cliutil.ComputeFreshnessFingerprint(spec)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("independent component source changed but fingerprint stayed fresh")
	}
}

func TestGoClosureExcludesDocsButRetainsEmbeddedAssetsAndNewSources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "api")
	for name, contents := range map[string]string{"go.mod": "module example\n", "main.go": "package main\n", "ordinary_test.go": "package main\n", "DESIGN.md": "documentation", "assets/message_test.go": "one", "assets/payload.log": "\x7fELFasset"} {
		writeFreshnessBuildInputFile(t, filepath.Join(dir, name), contents)
	}
	calls := 0
	deps := defaultHostProbeDeps()
	deps.cache = &hostProbeCache{}
	deps.goListInvocation = nil
	deps.goListJSONContext = nil
	deps.goListJSON = func(string) ([]byte, error) {
		calls++
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		names := []string{}
		for _, file := range files {
			if !strings.HasSuffix(file, "_test.go") {
				names = append(names, filepath.Base(file))
			}
		}
		embeds, _ := filepath.Glob(filepath.Join(dir, "assets", "*"))
		embedded := []string{}
		for _, file := range embeds {
			rel, _ := filepath.Rel(dir, file)
			embedded = append(embedded, rel)
		}
		return json.Marshal(map[string]any{"ImportPath": "example.test/api", "Dir": dir, "GoFiles": names, "EmbedFiles": embedded, "EmbedPatterns": []string{"assets/*"}, "Module": map[string]string{"Path": "example.test/api", "Dir": dir, "GoMod": filepath.Join(dir, "go.mod")}})
	}
	resolve := func() cliutil.FreshnessSpec {
		component := scenario.Component{Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api"}}
		artifacts, err := componentFreshnessArtifactsContextWithName(context.Background(), root, root, "example", "api", component, deps)
		if err != nil || len(artifacts) != 1 {
			t.Fatalf("builder freshness artifacts: %v, %v", artifacts, err)
		}
		return artifacts[0].Spec
	}
	spec := resolve()
	manifest, err := cliutil.ComputeFreshnessManifest(spec, "go_module", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "ordinary_test.go"), "package main\n// edited\n")
	verdict, err := cliutil.EvaluateFreshness(resolve(), manifest, nil)
	if err != nil || verdict.Stale {
		t.Fatalf("ordinary test source invalidated build: %+v %v", verdict, err)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "DESIGN.md"), "changed documentation")
	current := resolve()
	verdict, err = cliutil.EvaluateFreshness(current, manifest, nil)
	if err != nil || verdict.Stale {
		t.Fatalf("uncompiled documentation invalidated build: %+v %v", verdict, err)
	}
	if calls != 1 {
		t.Fatalf("doc edit invalidated dependency cache: calls=%d", calls)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "assets/payload.log"), "\x7fELFchanged")
	verdict, err = cliutil.EvaluateFreshness(resolve(), manifest, nil)
	if err != nil || !verdict.Stale {
		t.Fatalf("output-like binary embedded bytes must invalidate: %+v %v", verdict, err)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "assets/message_test.go"), "two")
	verdict, err = cliutil.EvaluateFreshness(resolve(), manifest, nil)
	if err != nil || !verdict.Stale {
		t.Fatalf("embedded bytes must invalidate: %+v %v", verdict, err)
	}
	if err := os.Remove(filepath.Join(dir, "assets/message_test.go")); err != nil {
		t.Fatal(err)
	}
	verdict, err = cliutil.EvaluateFreshness(resolve(), manifest, nil)
	if err != nil || !verdict.Stale {
		t.Fatalf("removed embedded asset must invalidate: %+v %v", verdict, err)
	}
	// Additions must expand cached file lists even when the import source is unchanged.
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "assets/new.txt"), "new embedded asset")
	spec = resolve()
	if !slices.Contains(spec.Inputs, "api/assets/new.txt") {
		t.Fatalf("new embed missing: %v", spec.Inputs)
	}
	writeFreshnessBuildInputFile(t, filepath.Join(dir, "extra.go"), "package main\n")
	spec = resolve()
	if !slices.Contains(spec.Inputs, "api/extra.go") {
		t.Fatalf("new Go source missing: %v", spec.Inputs)
	}
}
