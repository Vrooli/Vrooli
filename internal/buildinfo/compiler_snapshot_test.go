package buildinfo

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompilerClosureIncludesExternalLocalReplacement(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	replacement := filepath.Join(parent, "replacement")
	writeContextModule(t, root)
	writeTestFile(t, root, "go.mod", "module example.test/root\n\ngo 1.22\n\nrequire example.test/replacement v0.0.0\nreplace example.test/replacement => ../replacement\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport _ \"example.test/replacement/pkg\"\nfunc main() {}\n")
	writeTestFile(t, replacement, "go.mod", "module example.test/replacement\n\ngo 1.22\n")
	writeTestFile(t, replacement, "pkg/replacement.go", "package pkg\nconst Value = 1\n")
	closure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	buildFixtureWithInvocation(t, GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	})
	if !slicesContain(closure.Files, "example.test/replacement/pkg/replacement.go") {
		t.Fatalf("external local replacement source missing from closure: %v", closure.Files)
	}
	if len(closure.ResolvedFiles) == 0 || len(closure.Packages) == 0 {
		t.Fatalf("resolved closure metadata missing: %+v", closure)
	}
	foundExternal := false
	for _, file := range closure.ResolvedFiles {
		if file.LogicalName == "example.test/replacement/pkg/replacement.go" {
			foundExternal = filepath.IsAbs(file.SourcePath) && filepath.IsAbs(file.ResolvedPath) && file.Digest != ""
		}
	}
	if !foundExternal {
		t.Fatalf("external replacement absolute source identity missing: %+v", closure.ResolvedFiles)
	}
	foundPackageDir := false
	for _, pkg := range closure.Packages {
		if pkg.ImportPath == "example.test/replacement/pkg" {
			foundPackageDir = pkg.Directory == filepath.Join(replacement, "pkg") && pkg.ResolvedDirectory == pkg.Directory
		}
	}
	if !foundPackageDir {
		t.Fatalf("external replacement package directory missing: %+v", closure.Packages)
	}
	if _, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}, ""); err == nil {
		t.Fatal("snapshot accepted an external mutable local replacement")
	} else {
		var unavailable UncapturableGoCompilerInputError
		if !errors.As(err, &unavailable) || unavailable.Class != "external local replacement" || !strings.HasPrefix(unavailable.Module, "example.test/replacement") || unavailable.RequiredAction == "" || strings.Contains(err.Error(), replacement) {
			t.Fatalf("external local replacement diagnostic = %#v / %v", unavailable, err)
		}
	}
	before := closure.Fingerprint
	writeTestFile(t, replacement, "pkg/replacement.go", "package pkg\nconst Value = 2\n")
	buildFixtureWithInvocation(t, GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	})
	after, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	})
	if err != nil || after.Fingerprint == before {
		t.Fatalf("external local replacement edit did not invalidate closure: %v", err)
	}
}

func TestCompilerSnapshotRejectsExternalWorkspaceWithTypedDiagnostic(t *testing.T) {
	root := t.TempDir()
	workspaceDir := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	workspace := filepath.Join(workspaceDir, "go.work")
	writeTestFile(t, workspaceDir, "go.work", "go 1.24.0\n\nuse "+root+"\n")
	_, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=" + workspace, "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly"},
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	}, "")
	if err == nil {
		t.Fatal("snapshot accepted a workspace outside the repository")
	}
	var unavailable UncapturableGoCompilerInputError
	if !errors.As(err, &unavailable) {
		t.Fatalf("external workspace diagnostic is not typed: %v", err)
	}
	if unavailable.Class != "external workspace" || unavailable.Module != "workspace" || unavailable.ResolvedPath != "<external>/go.work" || unavailable.RequiredAction == "" {
		t.Fatalf("external workspace diagnostic = %+v", unavailable)
	}
	if strings.Contains(err.Error(), workspaceDir) || strings.Contains(err.Error(), root) {
		t.Fatalf("external workspace diagnostic leaks absolute host paths: %v", err)
	}
}

func TestCompilerSnapshotClassifiesExternalNativeSDKInput(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native SDK fixture currently targets Linux")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skipf("gcc is unavailable: %v", err)
	}
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "main.go", "package main\n/*\n#include <stdlib.h>\n*/\nimport \"C\"\nfunc main() { p := C.malloc(1); C.free(p) }\n")
	options := GoCompilerInputOptions{
		Context: context.Background(), Root: root, GoCommand: "go",
		Environment: []string{"CGO_ENABLED=1", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target:      ".", BuildFlags: []string{"-buildvcs=false"},
	}
	closure, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatalf("resolve native compiler closure: %v", err)
	}
	if len(closure.NativeIncludeRoots) == 0 {
		t.Fatal("native compiler closure omitted its selected include roots")
	}
	var nativeDriverBound bool
	for _, authority := range closure.Authorities {
		if authority.Module == "cgo-toolchain" && len(authority.Digest) == 64 {
			nativeDriverBound = true
			break
		}
	}
	if !nativeDriverBound {
		t.Fatal("native compiler executable identity is absent from the closure authorities")
	}
	snapshot, err := CaptureGoCompilerInputClosureSnapshot(context.Background(), root, options, closure, "")
	if err != nil {
		t.Fatalf("capture the selected native compiler inputs: %v", err)
	}
	defer snapshot.Remove(context.Background())
	var capturedNativeHeader bool
	if err := filepath.WalkDir(snapshot.Dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(snapshot.Dir, path)
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasPrefix(filepath.ToSlash(relative), ".native-sdk/include-") {
			capturedNativeHeader = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !capturedNativeHeader {
		t.Fatal("snapshot omitted transitive native SDK headers")
	}

	// A synthetic cgo input with an unselected include-root index must not be
	// rebound by guessing a root from the source path suffix.
	externalDir := t.TempDir()
	externalHeader := filepath.Join(externalDir, "not-selected.h")
	if err := os.WriteFile(externalHeader, []byte("/* external header */\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := fileSHA256(externalHeader)
	if err != nil {
		t.Fatal(err)
	}
	unselected := closure
	unselected.ResolvedFiles = append(append([]GoCompilerInputFile(nil), closure.ResolvedFiles...), GoCompilerInputFile{
		LogicalName: "cgo/generated/include-999/not-selected.h", SourcePath: externalHeader,
		ResolvedPath: externalHeader, Digest: digest,
	})
	_, err = CaptureGoCompilerInputClosureSnapshot(context.Background(), root, options, unselected, "")
	var unavailable UncapturableGoCompilerInputError
	if !errors.As(err, &unavailable) || unavailable.Class != "native compiler or SDK input" || unavailable.Module != "native toolchain" || unavailable.RequiredAction == "" {
		t.Fatalf("unselected native SDK root diagnostic = %#v / %v", unavailable, err)
	}
	if strings.Contains(err.Error(), externalDir) || strings.Contains(err.Error(), root) {
		t.Fatalf("unselected native SDK diagnostic leaks absolute paths: %v", err)
	}
}

func TestCompilerSnapshotCapturesRepositoryLocalReplacement(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "go.mod", "module example.test/root\n\ngo 1.22\n\nrequire example.test/replacement v0.0.0\nreplace example.test/replacement => ./packages/replacement\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport _ \"example.test/replacement/pkg\"\nfunc main() {}\n")
	writeTestFile(t, root, "packages/replacement/go.mod", "module example.test/replacement\n\ngo 1.22\n")
	writeTestFile(t, root, "packages/replacement/pkg/replacement.go", "package pkg\nconst Value = 1\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	options := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
	if err != nil {
		t.Fatalf("capture repository-local replacement: %v", err)
	}
	defer snapshot.Remove(context.Background())
	path := filepath.Join(snapshot.Dir, "packages", "replacement", "pkg", "replacement.go")
	if data, err := os.ReadFile(path); err != nil || string(data) != "package pkg\nconst Value = 1\n" {
		t.Fatalf("replacement snapshot bytes = %q (%v)", data, err)
	}
	context, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: snapshot.Dir, GoCommand: "go", Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags, IncludeRuntimeHomeAuthority: true,
	})
	if err != nil || context.CompilerInputFileCount == 0 {
		t.Fatalf("resolve context from captured local replacement: %+v (%v)", context, err)
	}
}

func TestCompilerSnapshotIsolatesSelectedModuleCacheFiles(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "go.mod", "module example.test/root\n\ngo 1.22\n\nrequire example.test/cachedep v1.0.0\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport (\"fmt\"; \"example.test/cachedep/pkg\")\nfunc main() { fmt.Print(pkg.Value) }\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	moduleCache := t.TempDir()
	t.Cleanup(func() {
		_ = filepath.WalkDir(moduleCache, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry == nil {
				return nil
			}
			if entry.IsDir() {
				_ = os.Chmod(path, 0o755)
			} else {
				_ = os.Chmod(path, 0o644)
			}
			return nil
		})
	})
	proxy := t.TempDir()
	writeModuleProxy(t, proxy, "example.test/cachedep", "v1.0.0", "module example.test/cachedep\n\ngo 1.22\n", "package pkg\nconst Value = \"captured-A\"\n")
	environment := []string{
		"GOMODCACHE=" + moduleCache,
		"GOPROXY=file://" + filepath.ToSlash(proxy),
		"GOSUMDB=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=",
	}
	options := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: environment,
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}
	before, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatalf("resolve compiler closure from module cache: %v", err)
	}
	beforeContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: environment, Target: options.Target,
		BuildFlags: options.BuildFlags, IncludeRuntimeHomeAuthority: true,
	})
	if err != nil {
		t.Fatalf("resolve build receipt context from module cache: %v", err)
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
	if err != nil {
		t.Fatalf("capture compiler closure: %v", err)
	}
	defer snapshot.Remove(context.Background())
	packagePath := filepath.Join(moduleCache, "example.test", "cachedep@v1.0.0", "pkg", "pkg.go")
	if err := os.Chmod(packagePath, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packagePath, []byte("package pkg\nconst Value = \"live-B\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// From here on nothing can be fetched any more. A build that still tried
	// would need the network for modules this computer already has.
	if err := os.RemoveAll(proxy); err != nil {
		t.Fatal(err)
	}
	snapshotEnvironment := append([]string(nil), environment...)
	snapshotEnvironment = replaceEnvironmentValue(snapshotEnvironment, "GOMODCACHE", filepath.Join(snapshot.Dir, CapturedModuleCacheDir))
	after, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: snapshot.Dir, GoCommand: "go", Environment: snapshotEnvironment,
		Target: "./cmd/vrooli", BuildFlags: options.BuildFlags,
	})
	if err != nil {
		t.Fatalf("resolve isolated module-cache closure: %v", err)
	}
	if after.Fingerprint != before.Fingerprint {
		t.Fatalf("module cache mutation changed captured closure: before=%s after=%s", before.Fingerprint, after.Fingerprint)
	}
	afterContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: snapshot.Dir, GoCommand: "go", Environment: snapshotEnvironment, Target: options.Target,
		BuildFlags: options.BuildFlags, IncludeRuntimeHomeAuthority: true,
	})
	if err != nil {
		t.Fatalf("resolve build receipt from isolated module cache: %v", err)
	}
	beforeFingerprint, err := beforeContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	afterFingerprint, err := afterContext.Fingerprint()
	if err != nil || afterFingerprint != beforeFingerprint {
		t.Fatalf("captured module-cache receipt fingerprint = %q (%v), want %q", afterFingerprint, err, beforeFingerprint)
	}
	output := filepath.Join(t.TempDir(), "vrooli-fixture")
	args := []string{"build", "-mod=mod", "-buildvcs=false", "-o", output, "./cmd/vrooli"}
	command := exec.Command("go", args...)
	command.Dir = snapshot.Dir
	command.Env = SnapshotCompileEnvironment(mergeEnvironment(os.Environ(), snapshotEnvironment))
	if result, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build from module-cache snapshot: %v\n%s", err, result)
	}
	run := exec.Command(output)
	result, err := run.CombinedOutput()
	if err != nil || string(result) != "captured-A" {
		t.Fatalf("snapshot binary output = %q (%v), want captured-A", result, err)
	}
}

func writeModuleProxy(t *testing.T, proxy, modulePath, version, moduleFile, sourceFile string) {
	t.Helper()
	versionDir := filepath.Join(proxy, filepath.FromSlash(modulePath), "@v")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, version+".mod"), []byte(moduleFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, version+".info"), []byte(`{"Version":"`+version+`","Time":"2026-01-01T00:00:00Z"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	zipFile, err := os.Create(filepath.Join(versionDir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(zipFile)
	for name, content := range map[string]string{
		modulePath + "@" + version + "/go.mod":     moduleFile,
		modulePath + "@" + version + "/pkg/pkg.go": sourceFile,
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipFile.Close(); err != nil {
		t.Fatal(err)
	}
}

func replaceEnvironmentValue(environment []string, key, value string) []string {
	updated := append([]string(nil), environment...)
	prefix := key + "="
	for i, item := range updated {
		if strings.HasPrefix(item, prefix) {
			updated[i] = prefix + value
			return updated
		}
	}
	return append(updated, prefix+value)
}

func TestTheCapturedGoHasTheSameDefaults(t *testing.T) {
	goRoot := strings.TrimSpace(runtimeGoRoot(t))
	if _, err := os.Stat(filepath.Join(goRoot, "go.env")); err != nil {
		t.Skip("this Go has no file of defaults")
	}
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/app/main.go", "package main\nfunc main() {}\n")
	// Nobody chose anything here, as on a new computer.
	environment := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GOROOT=" + goRoot, "GOENV=off", "GOWORK=off", "CGO_ENABLED=0",
		"GOMODCACHE=" + t.TempDir(), "GOCACHE=" + t.TempDir(),
	}
	command, err := exec.LookPath(filepath.Join(goRoot, "bin", "go"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(t.Context(), root, "", GoCompilerInputOptions{
		Root: root, GoCommand: command, Environment: environment, ExactEnvironment: true, Target: "./cmd/app",
	}, t.TempDir(), "cmd/app", "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Remove(t.Context())
	asked, err := effectiveGoSettings(t.Context(), root, command, environment, true)
	if err != nil {
		t.Fatal(err)
	}
	captured := append([]string{}, environment...)
	captured = append(captured, "GOROOT="+filepath.Join(snapshot.Dir, CapturedGoRootDir))
	built, err := effectiveGoSettings(t.Context(), snapshot.Dir, CompilerSnapshotGoCommand(snapshot.Dir), captured, true)
	if err != nil {
		t.Fatal(err)
	}
	want, got := canonicalGoEnvironmentSettings(asked), canonicalGoEnvironmentSettings(built)
	for key := range want {
		if want[key] != got[key] {
			t.Errorf("%s is %q in the captured Go, but %q where it was asked: every command would build again", key, got[key], want[key])
		}
	}
}

func runtimeGoRoot(t *testing.T) string {
	t.Helper()
	output, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skip("Go is unavailable")
	}
	return string(output)
}
