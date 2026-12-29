package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestGoBuildDiscardsStagedOutputWhenCompilerInputsChangeDuringBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("Go toolchain unavailable: %v", err)
	}
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "mutation")
	apiDir := filepath.Join(scenarioRoot, "api")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "go.mod"), "module example.com/mutation\n\ngo 1.24.0\n")
	sourcePath := filepath.Join(apiDir, "main.go")
	write(sourcePath, "package main\nfunc main() {}\n")

	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")

	component := scenario.Component{Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: "."}}
	item := scenario.Scenario{
		Slug:      "mutation",
		Path:      scenarioRoot,
		SourceDir: scenarioRoot,
		Manifest:  scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}},
	}
	targets, err := componentBuildTargets("api", scenarioRoot, item.Slug, component, builderRegistry["go_module"], runtime.GOOS, item.Variant)
	if err != nil || len(targets) != 1 {
		t.Fatalf("resolve target: targets=%+v err=%v", targets, err)
	}
	output := targets[0].Output
	manifestPath := output + ".freshness.json"
	priorOutput := []byte("previous-artifact")
	priorManifest := []byte("previous-freshness-receipt")
	write(output, string(priorOutput))
	write(manifestPath, string(priorManifest))

	markerPath := filepath.Join(t.TempDir(), "build-ran")
	var snapshotDir string
	runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
	runner.deps.runForegroundStep = func(_ context.Context, _ scenario.Scenario, _ string, step scenario.PhaseStep, _ map[string]string, _ io.Writer) error {
		if slices.Contains(step.Exec, "mod") {
			return nil
		}
		snapshotDir = filepath.Clean(filepath.Join(step.CWD, "..", "..", ".."))
		if !step.InternalAbsoluteCWD {
			return fmt.Errorf("immutable compiler build did not mark its absolute working directory")
		}
		modeInfo, modeErr := os.Stat(filepath.Join(step.CWD, "main.go"))
		if modeErr != nil || modeInfo.Mode().Perm()&0o222 != 0 {
			return fmt.Errorf("captured source is not read-only: mode=%v err=%v", modeInfo, modeErr)
		}
		outputIndex := slices.Index(step.Exec, "-o")
		if outputIndex < 0 || outputIndex+1 >= len(step.Exec) {
			return fmt.Errorf("Go build step lacks an output path: %v", step.Exec)
		}
		if err := os.WriteFile(step.Exec[outputIndex+1], []byte("compiled-from-pre-build-source"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(markerPath, []byte("built"), 0o600); err != nil {
			return err
		}
		return os.WriteFile(sourcePath, []byte("package main\nfunc main() { println(\"changed\") }\n"), 0o644)
	}
	_, buildErr := runner.buildDeclaredComponents(context.Background(), item, nil, io.Discard, componentBuildPlan{force: true})
	if buildErr == nil || !strings.Contains(buildErr.Error(), "compiler inputs changed during build") {
		t.Fatalf("build error = %v, want compiler-input mutation rejection", buildErr)
	}
	if _, err := os.Stat(markerPath); err != nil {
		t.Fatalf("controlled build did not run: %v", err)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != string(priorOutput) {
		t.Fatalf("published output changed after rejected build: content=%q err=%v", got, err)
	}
	if got, err := os.ReadFile(manifestPath); err != nil || string(got) != string(priorManifest) {
		t.Fatalf("freshness receipt changed after rejected build: content=%q err=%v", got, err)
	}
	if pathUnderRoot(root, snapshotDir) {
		t.Fatalf("compiler snapshot leaked into source discovery: %s", snapshotDir)
	}
	if _, err := os.Stat(snapshotDir); !os.IsNotExist(err) {
		t.Fatalf("failed build snapshot was not removed: dir=%s err=%v", snapshotDir, err)
	}
}

func TestGoBuildPinsGOENVAcrossMutationAndRestore(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("Go toolchain unavailable: %v", err)
	}
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "goenv-pin")
	apiDir := filepath.Join(scenarioRoot, "api")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "go.mod"), "module example.com/goenv-pin\n\ngo 1.24.0\n")
	write(filepath.Join(apiDir, "main.go"), "package main\nfunc main() {}\n")
	goEnvPath := filepath.Join(t.TempDir(), "go.env")
	originalGOENV := "GOTOOLCHAIN=local\n"
	write(goEnvPath, originalGOENV)
	priorGoFlags, hadGoFlags := os.LookupEnv("GOFLAGS")
	if err := os.Unsetenv("GOFLAGS"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if hadGoFlags {
			_ = os.Setenv("GOFLAGS", priorGoFlags)
		} else {
			_ = os.Unsetenv("GOFLAGS")
		}
	})
	t.Setenv("GOENV", goEnvPath)
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	component := scenario.Component{Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: "."}}
	item := scenario.Scenario{Slug: "goenv-pin", Path: scenarioRoot, SourceDir: scenarioRoot, Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}}}
	targets, err := componentBuildTargets("api", scenarioRoot, item.Slug, component, builderRegistry["go_module"], runtime.GOOS, item.Variant)
	if err != nil || len(targets) != 1 {
		t.Fatalf("resolve target: %+v %v", targets, err)
	}
	output := targets[0].Output
	var pinnedGoEnvPath string
	runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
	runner.deps.runForegroundStep = func(ctx context.Context, _ scenario.Scenario, _ string, step scenario.PhaseStep, inherited map[string]string, _ io.Writer) error {
		if slices.Contains(step.Exec, "mod") {
			return nil
		}
		for key, value := range step.Env {
			if key == "GOENV" {
				pinnedGoEnvPath = value
			}
		}
		if err := os.WriteFile(goEnvPath, []byte("GOTOOLCHAIN=auto\n"), 0o600); err != nil {
			return err
		}
		defer os.WriteFile(goEnvPath, []byte(originalGOENV), 0o600)
		environment := map[string]string{}
		for _, entry := range lifecycleStepEnv(phasesSetup, inherited) {
			key, value, ok := strings.Cut(entry, "=")
			if ok {
				environment[key] = value
			}
		}
		for key, value := range step.Env {
			environment[key] = value
		}
		cmd := exec.CommandContext(ctx, step.Exec[0], "env", "GOTOOLCHAIN")
		cmd.Dir = step.CWD
		cmd.Env = make([]string, 0, len(environment))
		for key, value := range environment {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		flags, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("read pinned GOFLAGS: %w", err)
		}
		if strings.TrimSpace(string(flags)) != "local" {
			return fmt.Errorf("compiler observed GOTOOLCHAIN %q while live GOENV was mutated", strings.TrimSpace(string(flags)))
		}
		build := exec.CommandContext(ctx, step.Exec[0], step.Exec[1:]...)
		build.Dir, build.Env = step.CWD, cmd.Env
		if output, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("captured build under pinned GOENV: %w\n%s", err, output)
		}
		return nil
	}
	if _, err := runner.buildDeclaredComponents(context.Background(), item, nil, io.Discard, componentBuildPlan{force: true}); err != nil {
		t.Fatalf("GOENV-pinned component build failed: %v", err)
	}
	if pinnedGoEnvPath == "" || filepath.Clean(pinnedGoEnvPath) == filepath.Clean(goEnvPath) {
		t.Fatalf("compiler did not receive a pinned GOENV copy: %q", pinnedGoEnvPath)
	}
	if _, err := os.Stat(pinnedGoEnvPath); !os.IsNotExist(err) {
		t.Fatalf("pinned GOENV copy was not cleaned up: %s err=%v", pinnedGoEnvPath, err)
	}
	if built, err := runner.buildDeclaredComponents(context.Background(), item, nil, io.Discard, componentBuildPlan{}); err != nil {
		t.Fatalf("freshness check after pinned GOENV build: %v", err)
	} else if built != 0 {
		t.Fatalf("pinned GOENV build was immediately stale and rebuilt %d component(s)", built)
	}
	command := exec.Command(output)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("binary built under pinned GOENV did not run: output=%q err=%v", output, err)
	}
}

func TestGoBuildManifestFailuresPreserveArtifactAndReceipt(t *testing.T) {
	for _, failure := range []string{"compute", "write", "snapshot"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			scenarioRoot := filepath.Join(root, "scenarios", "manifest-failure")
			apiDir := filepath.Join(scenarioRoot, "api")
			if err := os.MkdirAll(apiDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/manifest-failure\n\ngo 1.24.0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOFLAGS", "")
			t.Setenv("GOWORK", "off")
			t.Setenv("GOPROXY", "off")
			t.Setenv("GOSUMDB", "off")
			component := scenario.Component{Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: "."}}
			item := scenario.Scenario{Slug: "manifest-failure", Path: scenarioRoot, SourceDir: scenarioRoot, Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}}}
			targets, err := componentBuildTargets("api", scenarioRoot, item.Slug, component, builderRegistry["go_module"], runtime.GOOS, item.Variant)
			if err != nil || len(targets) != 1 {
				t.Fatalf("resolve target: %+v %v", targets, err)
			}
			artifact, receipt := targets[0].Output, targets[0].Output+".freshness.json"
			for path, contents := range map[string]string{artifact: "prior-artifact", receipt: "prior-receipt"} {
				if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
			if failure == "compute" {
				runner.deps.computeFreshnessManifest = func(artifactFreshness, int64) (cliutil.FreshnessManifest, error) {
					return cliutil.FreshnessManifest{}, errors.New("injected manifest computation failure")
				}
			} else if failure == "write" {
				runner.deps.writeFreshnessManifest = func(string, []byte) error { return errors.New("injected manifest write failure") }
			}
			runner.deps.runForegroundStep = func(_ context.Context, _ scenario.Scenario, _ string, step scenario.PhaseStep, _ map[string]string, _ io.Writer) error {
				if slices.Contains(step.Exec, "mod") {
					return nil
				}
				index := slices.Index(step.Exec, "-o")
				if index < 0 || index+1 >= len(step.Exec) {
					return fmt.Errorf("missing output path in %v", step.Exec)
				}
				if err := os.WriteFile(step.Exec[index+1], []byte("new-artifact"), 0o755); err != nil {
					return err
				}
				if failure == "snapshot" {
					source := filepath.Join(step.CWD, "main.go")
					if err := os.Chmod(source, 0o644); err != nil {
						return err
					}
					return os.WriteFile(source, []byte("package main\nfunc main(){ println(7) }\n"), 0o644)
				}
				return nil
			}
			if _, err := runner.buildDeclaredComponents(context.Background(), item, nil, io.Discard, componentBuildPlan{force: true}); err == nil {
				t.Fatal("build succeeded despite injected manifest failure")
			}
			assertFileContents(t, artifact, "prior-artifact")
			assertFileContents(t, receipt, "prior-receipt")
		})
	}
}

func TestGoBuildCompilesFromImmutableSnapshotAcrossSourceAndPackageABA(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("Go toolchain unavailable: %v", err)
	}
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "mutation")
	apiDir := filepath.Join(scenarioRoot, "api")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "go.mod"), "module example.com/mutation\n\ngo 1.24.0\n")
	sourcePath := filepath.Join(apiDir, "main.go")
	originalSource := "package main\nfunc main() {}\n"
	write(sourcePath, originalSource)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")

	component := scenario.Component{Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: "."}}
	item := scenario.Scenario{
		Slug:      "mutation",
		Path:      scenarioRoot,
		SourceDir: scenarioRoot,
		Manifest:  scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}},
	}
	targets, err := componentBuildTargets("api", scenarioRoot, item.Slug, component, builderRegistry["go_module"], runtime.GOOS, item.Variant)
	if err != nil || len(targets) != 1 {
		t.Fatalf("resolve target: targets=%+v err=%v", targets, err)
	}
	output := targets[0].Output
	manifestPath := output + ".freshness.json"
	transientSource := filepath.Join(apiDir, "during_build.go")
	baselineInvocation, err := componentGoBuildInvocation(root, item, component, targets[0], filepath.Join(t.TempDir(), "baseline"), nil)
	if err != nil {
		t.Fatal(err)
	}
	baselineArgs := append([]string(nil), baselineInvocation.BuildArgv...)
	baselineCommand := exec.CommandContext(context.Background(), baselineArgs[0], baselineArgs[1:]...)
	baselineCommand.Dir = baselineInvocation.Dir
	baselineCommand.Env = baselineInvocation.Env
	baselineStarted := time.Now()
	if output, err := baselineCommand.CombinedOutput(); err != nil {
		t.Fatalf("baseline checkout build failed: %v\n%s", err, output)
	}
	baselineBuildDuration := time.Since(baselineStarted)
	closureDeps := defaultHostProbeDeps()
	closureDeps.disableClosureCache = true
	closureDeps.cache = &hostProbeCache{}
	closureStarted := time.Now()
	projection, err := goListFreshnessProjectionForInvocationContext(context.Background(), baselineInvocation, root, closureDeps)
	if err != nil {
		t.Fatal(err)
	}
	closureDuration := time.Since(closureStarted)
	captureStarted := time.Now()
	measuredSnapshot, err := captureGoBuildInputs(context.Background(), root, baselineInvocation, projection)
	if err != nil {
		t.Fatal(err)
	}
	captureDuration := time.Since(captureStarted)
	var snapshotBytes int64
	type sizedFile struct {
		path string
		size int64
	}
	var largestFiles []sizedFile
	if err := filepath.WalkDir(measuredSnapshot.Dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		snapshotBytes += info.Size()
		largestFiles = append(largestFiles, sizedFile{path: path, size: info.Size()})
		return nil
	}); err != nil {
		_ = measuredSnapshot.Remove(context.Background())
		t.Fatal(err)
	}
	snapshotFiles := measuredSnapshot.inner.Files
	sort.Slice(largestFiles, func(i, j int) bool { return largestFiles[i].size > largestFiles[j].size })
	if len(largestFiles) > 5 {
		largestFiles = largestFiles[:5]
	}
	if err := measuredSnapshot.Remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	observedSnapshot := false
	var snapshotDir string
	runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
	runner.deps.runForegroundStep = func(ctx context.Context, _ scenario.Scenario, _ string, step scenario.PhaseStep, inherited map[string]string, _ io.Writer) error {
		if slices.Contains(step.Exec, "mod") {
			return nil
		}
		if filepath.Clean(step.CWD) == filepath.Clean(apiDir) {
			return fmt.Errorf("Go build used mutable checkout directory %s", step.CWD)
		}
		captured, readErr := os.ReadFile(filepath.Join(step.CWD, "main.go"))
		if readErr != nil || string(captured) != originalSource {
			return fmt.Errorf("Go build did not receive captured pre-build source: content=%q err=%v", captured, readErr)
		}
		if _, statErr := os.Stat(filepath.Join(step.CWD, filepath.Base(transientSource))); !os.IsNotExist(statErr) {
			return fmt.Errorf("snapshot unexpectedly contains transient package member: %v", statErr)
		}
		observedSnapshot = true
		snapshotDir = filepath.Clean(filepath.Join(step.CWD, "..", "..", ".."))
		// Start the real captured compiler, then perform an ABA edit and a
		// transient package-member addition while compilation is active. The
		// immutable CWD and package membership remain unchanged.
		cmd := exec.CommandContext(ctx, step.Exec[0], step.Exec[1:]...)
		cmd.Dir = step.CWD
		environment := make(map[string]string)
		for _, entry := range lifecycleStepEnv(phasesSetup, inherited) {
			key, value, ok := strings.Cut(entry, "=")
			if ok {
				environment[key] = value
			}
		}
		for key, value := range step.Env {
			environment[key] = value
		}
		cmd.Env = make([]string, 0, len(environment))
		for key, value := range environment {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start captured compiler %v: %w", step.Exec, err)
		}
		if err := os.WriteFile(sourcePath, []byte("package main\nfunc main() { println(1) }\n"), 0o644); err != nil {
			_ = cmd.Process.Kill()
			return err
		}
		if err := os.WriteFile(transientSource, []byte("package main\nfunc init() { panic(\"transient\") }\n"), 0o644); err != nil {
			_ = cmd.Process.Kill()
			return err
		}
		if err := os.WriteFile(sourcePath, []byte(originalSource), 0o644); err != nil {
			_ = cmd.Process.Kill()
			return err
		}
		if err := os.Remove(transientSource); err != nil {
			_ = cmd.Process.Kill()
			return err
		}
		if err := cmd.Wait(); err != nil {
			return fmt.Errorf("captured compiler failed during source/package ABA: %w", err)
		}
		return nil
	}
	if _, err := runner.buildDeclaredComponents(context.Background(), item, nil, io.Discard, componentBuildPlan{force: true}); err != nil {
		t.Fatalf("immutable-snapshot build failed: %v", err)
	}
	if !observedSnapshot {
		t.Fatal("controlled build did not inspect its captured compiler inputs")
	}
	if info, err := os.Stat(output); err != nil || info.Size() == 0 {
		t.Fatalf("immutable build did not publish a nonempty artifact: info=%v err=%v", info, err)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("immutable build did not publish freshness receipt: %v", err)
	}
	if pathUnderRoot(root, snapshotDir) {
		t.Fatalf("compiler snapshot leaked into source discovery: %s", snapshotDir)
	}
	if _, err := os.Stat(snapshotDir); !os.IsNotExist(err) {
		t.Fatalf("successful build snapshot was not removed: dir=%s err=%v", snapshotDir, err)
	}
	t.Logf("build snapshot measurement: baseline checkout compile=%s; closure resolution=%s; immutable capture=%s; selected files=%d; captured bytes=%d; largest=%+v", baselineBuildDuration, closureDuration, captureDuration, snapshotFiles, snapshotBytes, largestFiles)
}

func TestGoBuildCancellationRemovesImmutableCompilerSnapshot(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("Go toolchain unavailable: %v", err)
	}
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "cancel-snapshot")
	apiDir := filepath.Join(scenarioRoot, "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/cancel-snapshot\n\ngo 1.24.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	component := scenario.Component{Role: "api", Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Entry: "."}}
	item := scenario.Scenario{Slug: "cancel-snapshot", Path: scenarioRoot, SourceDir: scenarioRoot, Manifest: scenario.ServiceManifest{Components: map[string]scenario.Component{"api": component}}}
	targets, err := componentBuildTargets("api", scenarioRoot, item.Slug, component, builderRegistry["go_module"], runtime.GOOS, item.Variant)
	if err != nil || len(targets) != 1 {
		t.Fatalf("resolve target: targets=%+v err=%v", targets, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var snapshotDir string
	runner := testBuildRunner(t, root, filepath.Join(t.TempDir(), "capacity.db"))
	runner.deps.runForegroundStep = func(stepCtx context.Context, _ scenario.Scenario, _ string, step scenario.PhaseStep, _ map[string]string, _ io.Writer) error {
		if slices.Contains(step.Exec, "mod") {
			return nil
		}
		snapshotDir = filepath.Clean(filepath.Join(step.CWD, "..", "..", ".."))
		cancel()
		return stepCtx.Err()
	}
	if _, err := runner.buildDeclaredComponents(ctx, item, nil, io.Discard, componentBuildPlan{force: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled compiler build error = %v, want context.Canceled", err)
	}
	if snapshotDir == "" {
		t.Fatal("canceled build never created its immutable snapshot")
	}
	if pathUnderRoot(root, snapshotDir) {
		t.Fatalf("compiler snapshot leaked into source discovery: %s", snapshotDir)
	}
	if _, err := os.Stat(snapshotDir); !os.IsNotExist(err) {
		t.Fatalf("canceled build snapshot was not removed: dir=%s err=%v", snapshotDir, err)
	}
	if _, err := os.Stat(targets[0].Output); !os.IsNotExist(err) {
		t.Fatalf("canceled build published output: err=%v", err)
	}
}
