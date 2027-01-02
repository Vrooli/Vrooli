package lifecycle

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/values"
)

// Planner's API build selects a downloaded toolchain from GOMODCACHE. Exercise
// its real module and lifecycle environment because the ordinary immutable-
// snapshot race test uses the host GOROOT and misses this topology.
func TestGoBuildSnapshotCapturesAutoToolchainNestedInModuleCache(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the checked Go 1.26.11 toolchain fixture is linux/amd64")
	}

	baseGo := exec.Command("go", "env", "GOMODCACHE")
	baseGo.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOENV=off")
	baseOutput, err := baseGo.Output()
	if err != nil {
		t.Fatalf("resolve host module cache: %v", err)
	}
	moduleCache := strings.TrimSpace(string(baseOutput))
	if moduleCache == "" {
		gopath := os.Getenv("GOPATH")
		if gopath == "" {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				t.Fatal(homeErr)
			}
			gopath = filepath.Join(home, "go")
		}
		moduleCache = filepath.Join(gopath, "pkg", "mod")
	}
	autoToolchainRoot := filepath.Join(moduleCache, "golang.org", "toolchain@v0.0.1-go1.26.11.linux-amd64")
	if _, err := os.Stat(filepath.Join(autoToolchainRoot, "bin", "go")); err != nil {
		t.Skipf("Go 1.26.11 auto-toolchain is not cached locally: %v", err)
	}

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve lifecycle test source path")
	}
	repoRoot, err := filepath.Abs(filepath.Join(filepath.Dir(sourceFile), "../.."))
	if err != nil {
		t.Fatal(err)
	}
	moduleDir := filepath.Join(repoRoot, "scenarios", "personal-planner", "api")
	output := filepath.Join(t.TempDir(), "sample")
	env := lifecycleStepEnvFrom(os.Environ(), phasesSetup, map[string]string{
		"GOWORK":      "off",
		"GOTOOLCHAIN": "auto",
		"GOFLAGS":     "",
		"GOMODCACHE":  moduleCache,
	})
	invocation := goBuildInvocation{
		Dir:       moduleDir,
		Package:   ".",
		Target:    output,
		BuildArgv: []string{"go", "build", "-buildvcs=false", "-o", output, "."},
		Env:       env,
	}
	invocation, pinnedEnvDir, err := pinGoBuildInvocationEnvironment(context.Background(), repoRoot, invocation)
	if err != nil {
		t.Fatalf("pin auto-toolchain invocation: %v", err)
	}
	defer os.RemoveAll(pinnedEnvDir)

	goEnv := exec.CommandContext(context.Background(), "go", "env", "GOROOT")
	goEnv.Dir = moduleDir
	goEnv.Env = invocation.Env
	settingsOutput, err := goEnv.Output()
	if err != nil {
		t.Fatalf("resolve fixture GOROOT: %v", err)
	}
	selectedGoRoot := strings.TrimSpace(string(settingsOutput))
	if filepath.Clean(selectedGoRoot) != filepath.Clean(autoToolchainRoot) {
		t.Skipf("fixture selected GOROOT %q instead of cached auto-toolchain %q", selectedGoRoot, autoToolchainRoot)
	}

	deps := defaultHostProbeDeps()
	deps.disableClosureCache = true
	deps.cache = &hostProbeCache{}
	projection, err := goListFreshnessProjectionForInvocationContext(context.Background(), invocation, repoRoot, deps)
	if err != nil {
		t.Fatalf("resolve auto-toolchain compiler closure: %v", err)
	}
	goBin, err := goDriverForInvocation(invocation, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("auto-toolchain probe: command=%s goroot=%s goto=%s ld_library_path=%s", goBin, values.EnvValue(invocation.Env, "GOROOT"), values.EnvValue(invocation.Env, "GOTOOLCHAIN"), values.EnvValue(invocation.Env, "LD_LIBRARY_PATH"))
	for _, authority := range projection.Authorities {
		if authority.Module == "go-toolchain" {
			t.Logf("toolchain authority %s=%s", authority.Kind, authority.Path)
		}
	}
	snapshot, err := captureGoBuildInputs(context.Background(), repoRoot, invocation, projection)
	if err != nil {
		t.Fatalf("capture auto-toolchain compiler closure: %v", err)
	}
	defer snapshot.Remove(context.Background())

	driver := buildinfo.CompilerSnapshotGoCommand(snapshot.Dir)
	info, err := os.Stat(driver)
	if err != nil {
		t.Fatalf("captured Go driver is missing at %s: %v", driver, err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("captured Go driver is not executable: %s mode=%s", driver, info.Mode())
	}
	cmd := exec.CommandContext(context.Background(), driver, "version")
	cmd.Dir = snapshot.WorkDir
	cmd.Env = []string{
		"GOROOT=" + snapshot.GoRootDir,
		"GOMODCACHE=" + snapshot.ModuleCacheDir,
		"GOTOOLCHAIN=local",
		"GOENV=off",
	}
	outputBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run captured Go driver: %v\n%s", err, outputBytes)
	}
	if !strings.Contains(string(outputBytes), "go1.26.11") {
		t.Fatalf("captured driver selected unexpected version: %s", outputBytes)
	}
}
