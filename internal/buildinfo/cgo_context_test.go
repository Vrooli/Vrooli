package buildinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCGOContextBindsTransitiveExternalHeadersAndBuildOutput(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux compiler dependency closure fixture")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("native C compiler is unavailable")
	}
	scratch := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	root := t.TempDir()
	writeContextModule(t, root)
	includeDir := filepath.Join(t.TempDir(), "include")
	if err := os.MkdirAll(includeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkgConfig := filepath.Join(t.TempDir(), "pkg-config")
	pkgConfigScript := func(version string) string {
		return "#!/bin/sh\ncase \"$1\" in\n--version) echo " + version + ";;\n--cflags) echo '-I" + includeDir + "';;\n--libs) echo '';;\n*) exit 2;;\nesac\n"
	}
	writeTestFile(t, filepath.Dir(pkgConfig), filepath.Base(pkgConfig), pkgConfigScript("fixture-1"))
	if err := os.Chmod(pkgConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "cmd/app/main.go", "package main\n/*\n#cgo pkg-config: closure-fixture\n#include \"outer.h\"\nint answer(void);\n*/\nimport \"C\"\nfunc main() { if C.answer() != 17 { panic(\"wrong C value\") } }\n")
	writeTestFile(t, root, "cmd/app/native.c", "#include \"outer.h\"\nint answer(void) { return TRANSITIVE_VALUE; }\n")
	writeTestFile(t, root, "cmd/app/outer.h", "#include \"transitive.h\"\n")
	writeTestFile(t, includeDir, "transitive.h", "#define TRANSITIVE_VALUE 17\n")
	options := GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{
			"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=1",
			"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "PKG_CONFIG=" + pkgConfig,
		},
		Target: "./cmd/app", BuildFlags: []string{"-trimpath", "-buildvcs=false"},
	}
	before, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	closureOptions := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags,
	}
	beforeClosure, err := ResolveGoCompilerInputClosure(closureOptions)
	if err != nil {
		t.Fatal(err)
	}
	if leaked, err := filepath.Glob(filepath.Join(scratch, "vrooli-cgo-closure-*")); err != nil || len(leaked) != 0 {
		t.Fatalf("cgo scratch after dependency scan: %v, error %v", leaked, err)
	}
	for _, kind := range []string{"c:compiler", "c:tool:as", "c:tool:ld", "c:tool:cc1", "c:tool:collect2", "pkg-config"} {
		found := false
		for _, authority := range beforeClosure.Authorities {
			if authority.Module == "cgo-toolchain" && authority.Kind == kind && isSHA256(authority.Digest) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("cgo toolchain authority %q missing: %+v", kind, beforeClosure.Authorities)
		}
	}
	firstContextFingerprint, err := before.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Dir(pkgConfig), filepath.Base(pkgConfig), pkgConfigScript("fixture-2"))
	if err := os.Chmod(pkgConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	changedPkgConfig, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	changedPkgConfigFingerprint, err := changedPkgConfig.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if changedPkgConfigFingerprint == firstContextFingerprint {
		t.Fatal("pkg-config executable change did not invalidate cgo build context")
	}
	writeTestFile(t, filepath.Dir(pkgConfig), filepath.Base(pkgConfig), pkgConfigScript("fixture-1"))
	if err := os.Chmod(pkgConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	beforeBuild := options
	beforeBuild.Environment = append(append([]string(nil), options.Environment...), "GOCACHE="+t.TempDir())
	beforeBinary := buildFixtureWithInvocation(t, beforeBuild)
	transitivePath := filepath.Join(includeDir, "transitive.h")
	writeTestFile(t, includeDir, "transitive.h", "#define TRANSITIVE_VALUE 23\n")
	after, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	afterClosure, err := ResolveGoCompilerInputClosure(closureOptions)
	if err != nil {
		t.Fatal(err)
	}
	afterBuild := options
	afterBuild.Environment = append(append([]string(nil), options.Environment...), "GOCACHE="+t.TempDir())
	afterBinary := buildFixtureWithInvocation(t, afterBuild)
	beforeFingerprint, err := before.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	afterFingerprint, err := after.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if beforeFingerprint == afterFingerprint {
		t.Fatal("transitive external header change did not invalidate cgo build context")
	}
	if before.RuntimeHomeSnapshotDigest != "" || after.RuntimeHomeSnapshotDigest != "" {
		t.Fatal("non-root cgo context unexpectedly gained root runtime-home authority")
	}
	if !containsResolvedPath(beforeClosure, transitivePath) || !containsResolvedPath(afterClosure, transitivePath) {
		t.Fatalf("transitive header is absent from resolved compiler inputs: before=%+v after=%+v", beforeClosure.ResolvedFiles, afterClosure.ResolvedFiles)
	}
	if digestFile(t, beforeBinary) == digestFile(t, afterBinary) {
		t.Fatal("changing a transitive external header did not change the cgo build output")
	}
}

func TestOnlyAPackageThatUsesPkgConfigNeedsIt(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux compiler dependency closure fixture")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("native C compiler is unavailable")
	}
	resolve := func(directive string) error {
		root := t.TempDir()
		writeContextModule(t, root)
		writeTestFile(t, root, "cmd/app/main.go", "package main\n/*\n"+directive+"int answer(void);\n*/\nimport \"C\"\nfunc main() { _ = C.answer() }\n")
		writeTestFile(t, root, "cmd/app/native.c", "int answer(void) { return 17; }\n")
		_, err := ResolveGoBuildContext(GoBuildContextOptions{
			Root: root, GoCommand: "go", Environment: []string{
				"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=1",
				"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "PKG_CONFIG=" + filepath.Join(root, "missing-pkg-config"),
			},
			Target: "./cmd/app", BuildFlags: []string{"-trimpath", "-buildvcs=false"},
		})
		return err
	}
	if err := resolve(""); err != nil {
		t.Errorf("a package without pkg-config can't be built on a computer without it: %v", err)
	}
	if err := resolve("#cgo pkg-config: some-library\n"); err == nil {
		t.Error("a package that needs pkg-config was accepted without it")
	}
}

func TestCGOContextFailsClosedForCrossTargetWithoutNativeToolchainAuthority(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("exercise the unsupported cross-CGO boundary from a non-Darwin host")
	}
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/app/main.go", "package main\n/* int answer(void); */\nimport \"C\"\nfunc main() { _ = C.answer() }\n")
	writeTestFile(t, root, "cmd/app/native.c", "int answer(void) { return 1; }\n")
	_, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{
			"GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=1", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=",
		},
		Target: "./cmd/app", BuildFlags: []string{"-buildvcs=false"},
	})
	if err == nil || (!strings.Contains(err.Error(), "cannot resolve cgo compiler closure for cross target") && !strings.Contains(err.Error(), "C compiler \"clang\" not found")) {
		t.Fatalf("cross-target cgo closure error = %v, want fail-closed native-toolchain diagnostic", err)
	}
}
