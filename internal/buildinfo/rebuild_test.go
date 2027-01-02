//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/shell"
)

func TestRebuildAndReexecBuildsAndExecsCurrentBinary(t *testing.T) {
	home := useTestRebuildHome(t)
	originalFingerprint := Fingerprint
	originalGitCommit := GitCommit
	originalBuildTime := BuildTime
	originalGoBuildFn := goBuildFn
	originalExecFn := execFn
	originalNowFunc := nowFunc
	originalExecutablePathFn := executablePathFn
	originalObservation := beginRebuildObservation
	observation := &testRebuildObservation{}
	beginRebuildObservation = func(string) rebuildObservation { return observation }
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		GitCommit = originalGitCommit
		BuildTime = originalBuildTime
		goBuildFn = originalGoBuildFn
		execFn = originalExecFn
		nowFunc = originalNowFunc
		executablePathFn = originalExecutablePathFn
		beginRebuildObservation = originalObservation
	})

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeExecutable := filepath.Join(binDir, "vrooli")
	executablePathFn = func() (string, error) { return fakeExecutable, nil }
	observation.onFlush = func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		release, err := AcquireBinaryInstallLockContext(ctx, fakeExecutable)
		if err != nil {
			t.Fatalf("observation flushed while install lock held: %v", err)
		}
		release()
	}

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")

	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	buildContext := testResolvedBuildContext(t, root, "./cmd/vrooli")
	contextFingerprint, err := buildContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}

	GitCommit = "abc123"
	nowFunc = func() time.Time {
		return time.Date(2026, time.April, 10, 20, 0, 0, 0, time.UTC)
	}

	var gotBuildDir string
	var gotBuildSpec shell.Spec
	var gotBuildSource string
	var gotBuildArgs []string
	goBuildFn = func(spec shell.Spec) error {
		gotBuildSpec = spec
		dir, args := spec.Dir, spec.Args
		gotBuildDir = dir
		if source, readErr := os.ReadFile(filepath.Join(dir, "cmd", "vrooli", "main.go")); readErr == nil {
			gotBuildSource = string(source)
		} else {
			return readErr
		}
		gotBuildArgs = append([]string(nil), args...)
		// Mimic `go build -o <tempPath>` by creating the requested output so
		// the subsequent atomic rename succeeds.
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				_ = os.WriteFile(args[i+1], []byte("stub-binary"), 0o755)
				break
			}
		}
		return nil
	}

	var gotExecArgv0 string
	var gotExecArgv []string
	var gotExecEnv []string
	execFn = func(argv0 string, argv []string, envv []string) error {
		if !observation.flushed || len(observation.events) == 0 || observation.events[len(observation.events)-1] != "terminal/succeeded" {
			t.Fatalf("publication observation not flushed before exec: %+v", observation)
		}
		gotExecArgv0 = argv0
		gotExecArgv = append([]string(nil), argv...)
		gotExecEnv = append([]string(nil), envv...)
		return nil
	}

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}

	executable := fakeExecutable
	buildDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBuild)
	if err != nil {
		t.Fatalf("resolve build dir: %v", err)
	}
	var tempPath string
	for i := 0; i+1 < len(gotBuildArgs); i++ {
		if gotBuildArgs[i] == "-o" {
			tempPath = gotBuildArgs[i+1]
			break
		}
	}
	if filepath.Dir(tempPath) != buildDir || !strings.HasPrefix(filepath.Base(tempPath), rebuildTempPrefix) {
		t.Fatalf("build output = %q, want %s/%s*", tempPath, buildDir, rebuildTempPrefix)
	}

	if gotBuildDir == root || !strings.HasPrefix(filepath.Base(gotBuildDir), "vrooli-build-") {
		t.Fatalf("build dir = %q, want an immutable vrooli-build snapshot below %q", gotBuildDir, root)
	}
	wantModuleCache := "GOMODCACHE=" + filepath.Join(gotBuildDir, CapturedModuleCacheDir)
	if !filepath.IsAbs(gotBuildSpec.Name) || !strings.Contains("\n"+strings.Join(gotBuildSpec.Env, "\n")+"\n", "\n"+wantModuleCache+"\n") {
		t.Fatalf("compiler invocation did not use its pinned command and snapshot module cache: name=%q GOMODCACHE=%q root=%q", gotBuildSpec.Name, wantModuleCache, gotBuildDir)
	}
	if gotBuildSource != "package main\n" {
		t.Fatalf("build snapshot source = %q, want source captured before compilation", gotBuildSource)
	}
	wantBuildArgs := []string{
		"build",
		"-trimpath",
		"-ldflags",
		"-s -w -X github.com/vrooli/vrooli/internal/buildinfo.Fingerprint=" + current +
			" -X github.com/vrooli/vrooli/internal/buildinfo.GitCommit=abc123" +
			" -X github.com/vrooli/vrooli/internal/buildinfo.BuildTime=2026-04-10T20:00:00Z" +
			" -X github.com/vrooli/vrooli/internal/buildinfo.BuildContextFingerprint=" + contextFingerprint + " " + mustRuntimeHomeBuildFlag(t, root),
		"-o",
		tempPath,
		"./cmd/vrooli",
	}
	if strings.Join(gotBuildArgs, "|") != strings.Join(wantBuildArgs, "|") {
		t.Fatalf("build args = %v, want %v", gotBuildArgs, wantBuildArgs)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("temp file %s should be removed after rename, stat err = %v", tempPath, err)
	}
	if _, err := os.Stat(executable); err != nil {
		t.Fatalf("executable %s missing after rebuild: %v", executable, err)
	}
	if gotExecArgv0 != executable {
		t.Fatalf("exec argv0 = %q, want %q", gotExecArgv0, executable)
	}
	if strings.Join(gotExecArgv, "|") != strings.Join([]string{executable, "scenario", "list"}, "|") {
		t.Fatalf("exec argv = %v", gotExecArgv)
	}

	var foundLoopEnv bool
	for _, entry := range gotExecEnv {
		if entry == RebuildLoopEnvVar+"="+current {
			foundLoopEnv = true
			break
		}
	}
	if !foundLoopEnv {
		t.Fatalf("expected %s to be propagated in exec env", RebuildLoopEnvVar)
	}
}

func TestRebuildAndReexecFallsBackToGitCommandWhenCommitUnknown(t *testing.T) {
	useTestRebuildHome(t)
	originalFingerprint := Fingerprint
	originalGitCommit := GitCommit
	originalBuildTime := BuildTime
	originalGoBuildFn := goBuildFn
	originalExecFn := execFn
	originalNowFunc := nowFunc
	originalCommandOutputFn := commandOutputFn
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		GitCommit = originalGitCommit
		BuildTime = originalBuildTime
		goBuildFn = originalGoBuildFn
		execFn = originalExecFn
		nowFunc = originalNowFunc
		commandOutputFn = originalCommandOutputFn
		executablePathFn = originalExecutablePathFn
	})

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")

	GitCommit = "unknown"
	nowFunc = func() time.Time {
		return time.Date(2026, time.April, 10, 21, 0, 0, 0, time.UTC)
	}

	commandOutputFn = func(dir, name string, args ...string) ([]byte, error) {
		if dir != root {
			t.Fatalf("command dir = %q, want %q", dir, root)
		}
		if name != "git" || strings.Join(args, " ") != "rev-parse HEAD" {
			t.Fatalf("unexpected command: %s %v", name, args)
		}
		return []byte("feedbeef\n"), nil
	}

	binDir := t.TempDir()
	executablePathFn = func() (string, error) { return filepath.Join(binDir, "vrooli"), nil }

	var gotBuildArgs []string
	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		gotBuildArgs = append([]string(nil), args...)
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error {
		return nil
	}

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}

	joined := strings.Join(gotBuildArgs, " ")
	if !strings.Contains(joined, "github.com/vrooli/vrooli/internal/buildinfo.GitCommit=feedbeef") {
		t.Fatalf("expected ldflags to include git fallback commit, got %v", gotBuildArgs)
	}
}

func TestRebuildAndReexecReturnsBuildFailure(t *testing.T) {
	home := useTestRebuildHome(t)
	originalGoBuildFn := goBuildFn
	originalExecutable := executablePathFn
	originalObservation := beginRebuildObservation
	observation := &testRebuildObservation{}
	beginRebuildObservation = func(string) rebuildObservation { return observation }
	t.Cleanup(func() {
		goBuildFn = originalGoBuildFn
		executablePathFn = originalExecutable
		beginRebuildObservation = originalObservation
	})
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	executablePathFn = func() (string, error) { return filepath.Join(bin, "vrooli"), nil }

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")

	goBuildFn = func(spec shell.Spec) error {
		return errors.New("build failed")
	}

	if err := RebuildAndReexec([]string{"scenario", "list"}); err == nil || !strings.Contains(err.Error(), "rebuild ./cmd/vrooli") {
		t.Fatalf("RebuildAndReexec error = %v", err)
	}
	if !observation.flushed || len(observation.events) < 2 || observation.events[0] != "self_rebuild/started" || observation.events[len(observation.events)-1] != "terminal/failed" {
		t.Fatalf("missing rebuild failure observation: %+v", observation)
	}
}

func TestRebuildAndReexecReturnsExecFailure(t *testing.T) {
	useTestRebuildHome(t)
	originalGoBuildFn := goBuildFn
	originalExecFn := execFn
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		goBuildFn = originalGoBuildFn
		execFn = originalExecFn
		executablePathFn = originalExecutablePathFn
	})

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")

	binDir := t.TempDir()
	executablePathFn = func() (string, error) { return filepath.Join(binDir, "vrooli"), nil }

	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error {
		return errors.New("exec failed")
	}

	if err := RebuildAndReexec([]string{"scenario", "list"}); err == nil || !strings.Contains(err.Error(), "exec failed") {
		t.Fatalf("RebuildAndReexec error = %v", err)
	}
}

// writeStubBinaryAt scans go-build args for `-o <path>` and writes a stub
// file at that path so the subsequent atomic rename in RebuildAndReexec can
// move it into place.
func writeStubBinaryAt(args []string) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			_ = os.WriteFile(args[i+1], []byte("stub-binary"), 0o755)
			return
		}
	}
}

// rebuildTestEnv sets up a fake source tree, a fake executable path inside
// t.TempDir(), and restores all package-level seams on Cleanup. It returns
// the chosen fake executable and the root.
func rebuildTestEnv(t *testing.T) (root, executable string) {
	t.Helper()
	useTestRebuildHome(t)
	originalGoBuildFn := goBuildFn
	originalExecFn := execFn
	originalNowFunc := nowFunc
	originalExecutablePathFn := executablePathFn
	originalOpenFileFn := openFileFn
	originalRenameFn := renameFn
	t.Cleanup(func() {
		goBuildFn = originalGoBuildFn
		execFn = originalExecFn
		nowFunc = originalNowFunc
		executablePathFn = originalExecutablePathFn
		openFileFn = originalOpenFileFn
		renameFn = originalRenameFn
	})

	root = t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	binDir := t.TempDir()
	executable = filepath.Join(binDir, "vrooli")
	executablePathFn = func() (string, error) { return executable, nil }

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	t.Setenv(BuildTargetEnvVar, "./cmd/vrooli")
	return root, executable
}

func useTestRebuildHome(t *testing.T) string {
	t.Helper()
	originalHomeDirFn := homeDirFn
	home := t.TempDir()
	homeDirFn = func() (string, error) { return home, nil }
	t.Cleanup(func() { homeDirFn = originalHomeDirFn })
	return home
}

func testRuntimeBuildDir(t *testing.T) string {
	t.Helper()
	home, err := homeDirFn()
	if err != nil {
		t.Fatalf("resolve test home: %v", err)
	}
	buildDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBuild)
	if err != nil {
		t.Fatalf("resolve test build dir: %v", err)
	}
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("create test build dir: %v", err)
	}
	return buildDir
}
