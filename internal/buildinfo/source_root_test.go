//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/testenv"
	"github.com/vrooli/vrooli/internal/values"
)

func TestResolveSourceRootFindsModuleRootFromWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	child := filepath.Join(root, "cmd", "vrooli-api")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(child); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalWD)
	})

	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")

	resolved, err := ResolveSourceRoot()
	if err != nil {
		t.Fatalf("resolve source root: %v", err)
	}

	if resolved != root {
		t.Fatalf("ResolveSourceRoot = %s, want %s", resolved, root)
	}
}

func TestResolveSourceRootEnvironmentPrecedence(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		primary  bool
		fallback bool
		want     string
	}{
		{name: "primary only", primary: true, want: "primary"},
		{name: "fallback only", fallback: true, want: "fallback"},
		{name: "primary wins", primary: true, fallback: true, want: "primary"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			home := testenv.RuntimeHome(t)
			primary := filepath.Join(home, "primary")
			fallback := filepath.Join(home, "fallback")
			t.Setenv(SourceRootEnvVar, "")
			t.Setenv(SourceRootFallbackEnvVar, "")
			if testCase.primary {
				t.Setenv(SourceRootEnvVar, primary)
			}
			if testCase.fallback {
				t.Setenv(SourceRootFallbackEnvVar, fallback)
			}

			resolved, err := ResolveSourceRoot()
			if err != nil {
				t.Fatalf("ResolveSourceRoot: %v", err)
			}
			want := map[string]string{"primary": primary, "fallback": fallback}[testCase.want]
			if resolved != want {
				t.Fatalf("ResolveSourceRoot = %q, want %q", resolved, want)
			}
		})
	}
}

func TestResolveSourceRootFailsWithoutHints(t *testing.T) {
	temp := t.TempDir()
	testenv.RuntimeHome(t)
	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(temp); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalWD)
	})

	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")

	if _, err := ResolveSourceRoot(); err == nil {
		t.Fatalf("expected ResolveSourceRoot to fail without env hints or a module root")
	}
}

func TestResolveSourceRootUsesInstalledSourcePointer(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() { executablePathFn = originalExecutablePathFn })

	home := t.TempDir()
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module github.com/vrooli/vrooli\n\ngo 1.25\n")
	pointer := repocontract.SourceRootPointerPath(home)
	if err := os.MkdirAll(filepath.Dir(pointer), 0o755); err != nil {
		t.Fatalf("mkdir pointer dir: %v", err)
	}
	if err := os.WriteFile(pointer, []byte(root+"\n"), 0o644); err != nil {
		t.Fatalf("write source pointer: %v", err)
	}

	outside := t.TempDir()
	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(outside); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalWD) })
	testenv.SetIdentityEnv(t, map[string]string{"HOME": home})
	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")
	executablePathFn = func() (string, error) { return filepath.Join(outside, "vrooli"), nil }

	resolved, err := ResolveSourceRoot()
	if err != nil {
		t.Fatalf("ResolveSourceRoot: %v", err)
	}
	if resolved != root {
		t.Fatalf("ResolveSourceRoot = %q, want pointer root %q", resolved, root)
	}
}

func TestResolveSourceRootDiscoversCheckoutBelowInvokingHome(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	originalHomeDirFn := homeDirFn
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
		homeDirFn = originalHomeDirFn
	})

	home := t.TempDir()
	root := filepath.Join(home, "Vrooli")
	writeTestFile(t, root, "go.mod", "module github.com/vrooli/vrooli\n\ngo 1.25\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	outside := t.TempDir()
	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(outside); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalWD) })

	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")
	homeDirFn = func() (string, error) { return home, nil }
	executablePathFn = func() (string, error) { return filepath.Join(outside, "vrooli"), nil }

	resolved, err := ResolveSourceRoot()
	if err != nil {
		t.Fatalf("ResolveSourceRoot: %v", err)
	}
	if resolved != root {
		t.Fatalf("ResolveSourceRoot = %q, want discovered root %q", resolved, root)
	}
}

func TestResolveSourceRootReturnsExecutableLookupError(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
	})

	temp := t.TempDir()
	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(temp); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalWD)
	})

	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")
	executablePathFn = func() (string, error) {
		return "", errors.New("boom")
	}

	if _, err := ResolveSourceRoot(); err == nil || !strings.Contains(err.Error(), "resolve executable") {
		t.Fatalf("ResolveSourceRoot error = %v", err)
	}
}

func TestResolveSourceRootFallsBackToExecutableModuleRoot(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
	})

	moduleRoot := t.TempDir()
	writeTestFile(t, moduleRoot, "go.mod", "module example.com/test\n\ngo 1.21\n")
	executableDir := filepath.Join(moduleRoot, "bin")
	if err := os.MkdirAll(executableDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	temp := t.TempDir()
	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(temp); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalWD)
	})

	t.Setenv(SourceRootEnvVar, "")
	t.Setenv(SourceRootFallbackEnvVar, "")
	executablePathFn = func() (string, error) {
		return filepath.Join(executableDir, "vrooli"), nil
	}

	resolved, err := ResolveSourceRoot()
	if err != nil {
		t.Fatalf("ResolveSourceRoot: %v", err)
	}
	if resolved != moduleRoot {
		t.Fatalf("ResolveSourceRoot = %q, want %q", resolved, moduleRoot)
	}
}

func TestBuildTargetForExecutableUsesOverride(t *testing.T) {
	t.Setenv(BuildTargetEnvVar, "./cmd/custom")
	target, err := buildTargetForExecutable("/tmp/vrooli-api")
	if err != nil {
		t.Fatalf("build target: %v", err)
	}
	if target != "./cmd/custom" {
		t.Fatalf("build target = %s, want ./cmd/custom", target)
	}
}

func TestBuildTargetForExecutableRejectsBlankPath(t *testing.T) {
	t.Setenv(BuildTargetEnvVar, "")
	if _, err := buildTargetForExecutable("   "); err == nil {
		t.Fatalf("expected blank executable path to fail")
	}
}

func TestProjectFingerprintIncludesSharedGoAndModuleInputs(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/example.go", "package internal\n")
	writeTestFile(t, root, "packages/cli-core/cliutil/launch.go", "package cliutil\nconst Version = 1\n")
	writeTestFile(t, root, "go.mod", "module example.test/root\n")
	writeTestFile(t, root, "go.sum", "initial\n")
	targets := FingerprintTargetsForExecutable("vrooli")
	previous, err := ComputeSourceFingerprintForPaths(root, targets...)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct{ path, content string }{
		{"packages/cli-core/cliutil/launch.go", "package cliutil\nconst Version = 2\n"},
		{"go.mod", "module example.test/changed\n"},
		{"go.sum", "updated\n"},
		{"packages/cli-core/go.mod", "module example.test/shared\n"},
	} {
		writeTestFile(t, root, change.path, change.content)
		next, err := ComputeSourceFingerprintForPaths(root, targets...)
		if err != nil || next == previous {
			t.Fatalf("linked source/module change %s did not invalidate freshness: %v", change.path, err)
		}
		previous = next
	}
}

func TestInstallerFingerprintIncludesInstallerAndSharedInputs(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli-atomic-install/main.go", "package main\n")
	writeTestFile(t, root, "internal/example.go", "package internal\n")
	writeTestFile(t, root, "packages/cli-core/cliutil/launch.go", "package cliutil\n")
	writeTestFile(t, root, "go.mod", "module example.test/root\n")
	writeTestFile(t, root, "go.sum", "initial\n")
	targets := FingerprintTargetsForExecutable("vrooli-atomic-install")
	previous, err := ComputeSourceFingerprintForPaths(root, targets...)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct{ path, content string }{
		{"cmd/vrooli-atomic-install/main.go", "package main\nconst Version = 2\n"},
		{"internal/example.go", "package internal\nconst Version = 2\n"},
		{"packages/cli-core/cliutil/launch.go", "package cliutil\nconst Version = 2\n"},
		{"go.mod", "module example.test/changed\n"},
		{"go.sum", "updated\n"},
	} {
		writeTestFile(t, root, change.path, change.content)
		next, err := ComputeSourceFingerprintForPaths(root, targets...)
		if err != nil || next == previous {
			t.Fatalf("installer source/module change %s did not invalidate freshness: %v", change.path, err)
		}
		previous = next
	}
}

func TestFingerprintTargetsInfersTargetsFromExecutableName(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
	})

	t.Setenv(FingerprintPathsEnvVar, "")

	tests := []struct {
		name       string
		executable string
		want       []string
	}{
		{name: "vrooli", executable: "/tmp/vrooli", want: []string{"cmd/vrooli", "cli", "internal", "install", "packages", "go.mod", "go.sum"}},
		{name: "vrooli-api", executable: "/tmp/vrooli-api", want: []string{"cmd/vrooli-api", "internal", "install", "packages", "go.mod", "go.sum"}},
		{name: "unknown", executable: "/tmp/custom-tool", want: nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			executablePathFn = func() (string, error) {
				return tc.executable, nil
			}

			targets, err := fingerprintTargets()
			if err != nil {
				t.Fatalf("fingerprintTargets: %v", err)
			}
			if strings.Join(targets, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("targets = %v, want %v", targets, tc.want)
			}
		})
	}
}

func TestFingerprintTargetsReturnsExecutableResolutionError(t *testing.T) {
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		executablePathFn = originalExecutablePathFn
	})

	t.Setenv(FingerprintPathsEnvVar, "")
	executablePathFn = func() (string, error) {
		return "", errors.New("boom")
	}

	if _, err := fingerprintTargets(); err == nil || !strings.Contains(err.Error(), "resolve executable") {
		t.Fatalf("fingerprintTargets error = %v", err)
	}
}

func TestCurrentFingerprintPropagatesTargetResolutionError(t *testing.T) {
	root := t.TempDir()
	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, " , ")

	if _, err := CurrentFingerprint(); err == nil || !strings.Contains(err.Error(), "no fingerprint paths configured") {
		t.Fatalf("CurrentFingerprint error = %v", err)
	}
}

func TestNormalizeTargetsDeduplicatesAndSorts(t *testing.T) {
	got := normalizeTargets([]string{" internal ", "./cmd/vrooli-api", "internal"})
	want := []string{"cmd/vrooli-api", "internal"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("normalizeTargets = %v, want %v", got, want)
	}
}

func TestResolveTargetPathRejectsAbsoluteAndEscapingTargets(t *testing.T) {
	root := t.TempDir()

	absoluteTarget := filepath.Join(root, "cmd", "vrooli", "main.go")
	if _, err := resolveTargetPath(root, absoluteTarget); err == nil || !strings.Contains(err.Error(), "must be relative") {
		t.Fatalf("absolute target error = %v", err)
	} else {
		var typedErr TargetPathError
		if !errors.As(err, &typedErr) {
			t.Fatalf("expected TargetPathError, got %T", err)
		}
		if typedErr.Reason != TargetPathMustBeRelative {
			t.Fatalf("reason = %q", typedErr.Reason)
		}
	}

	if _, err := resolveTargetPath(root, "../outside"); err == nil || !strings.Contains(err.Error(), "escapes repository root") {
		t.Fatalf("escaping target error = %v", err)
	} else {
		var typedErr TargetPathError
		if !errors.As(err, &typedErr) {
			t.Fatalf("expected TargetPathError, got %T", err)
		}
		if typedErr.Reason != TargetPathEscapesRoot {
			t.Fatalf("reason = %q", typedErr.Reason)
		}
	}
}

func TestSetEnvValueReplacesAndAppends(t *testing.T) {
	updated := values.SetEnv([]string{"A=1", "B=2"}, "B", "3")
	if strings.Join(updated, ",") != "A=1,B=3" {
		t.Fatalf("replaced env = %v", updated)
	}

	appended := values.SetEnv([]string{"A=1"}, "B", "2")
	if strings.Join(appended, ",") != "A=1,B=2" {
		t.Fatalf("appended env = %v", appended)
	}
}

// =============================================================================
// Phase 3: flock + atomic rename tests
// =============================================================================
