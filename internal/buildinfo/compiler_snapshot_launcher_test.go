package buildinfo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompilerSnapshotAllowsGoLauncherOutsideCapturedToolchain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell launcher fixture is Unix-specific")
	}
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	environment := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="}
	settings, err := effectiveGoSettings(context.Background(), root, "go", environment, false)
	if err != nil {
		t.Fatalf("resolve selected Go toolchain: %v", err)
	}
	goRoot := settings["GOROOT"]
	if goRoot == "" {
		t.Fatal("selected Go toolchain has no GOROOT")
	}
	launcher := filepath.Join(t.TempDir(), "go")
	launcherBody := "#!/bin/sh\nDIR='" + filepath.Join(goRoot, "bin") + "'\nexport LD_LIBRARY_PATH=\"$DIR:$LD_LIBRARY_PATH\"\nexport GOROOT='" + goRoot + "'\nexec '" + filepath.Join(goRoot, "bin", "go") + "' \"$@\"\n"
	if err := os.WriteFile(launcher, []byte(launcherBody), 0o755); err != nil {
		t.Fatal(err)
	}
	pinnedEnvironment, err := PinGoEnvironmentConfig(context.Background(), root, launcher, filepath.Join(t.TempDir(), "goenv"), environment)
	if err != nil {
		t.Fatalf("pin launcher Go configuration: %v", err)
	}
	environment = pinnedEnvironment
	options := GoCompilerInputOptions{
		Root: root, GoCommand: launcher, Environment: environment, IncludeRuntimeHomeAuthority: true,
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}
	invocation, err := ResolveGoToolchainInvocation(launcher, compilerEnvironment(environment, false))
	if err != nil {
		t.Fatalf("resolve supported launcher: %v", err)
	}
	liveContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: root, GoCommand: invocation.Command, GoCommandAuthorityPath: invocation.AuthorityPath,
		Environment: invocation.Environment, IncludeRuntimeHomeAuthority: true,
		Target: options.Target, BuildFlags: options.BuildFlags,
	})
	if err != nil {
		t.Fatalf("resolve live launcher context: %v", err)
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
	if err != nil {
		t.Fatalf("capture compiler snapshot through external Go launcher: %v", err)
	}
	defer snapshot.Remove(context.Background())
	if runtime.GOOS == "linux" {
		abiHeader := filepath.Join(snapshot.Dir, CapturedGoRootDir, "pkg", "include", "cgo", "abi_"+runtime.GOARCH+".h")
		if _, err := os.Stat(abiHeader); err != nil {
			t.Fatalf("captured Go toolchain omitted the runtime assembler ABI header %s: %v", filepath.Base(abiHeader), err)
		}
	}
	selectedDriver := filepath.Join(snapshot.Dir, CapturedGoRootDir, "bin", "go")
	if info, err := os.Stat(selectedDriver); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("captured selected Go driver is unavailable: %v", err)
	}
	settings, err = effectiveGoSettings(context.Background(), root, invocation.Command, invocation.Environment, true)
	if err != nil {
		t.Fatalf("resolve normalized compiler settings: %v", err)
	}
	capturedEnvironment := replaceEnvironmentValue(invocation.Environment, "GOROOT", filepath.Join(snapshot.Dir, CapturedGoRootDir))
	cache := settings["GOMODCACHE"]
	if cache == "" {
		cache = filepath.Join(settings["GOPATH"], "pkg", "mod")
	}
	capturedEnvironment = replaceEnvironmentValue(capturedEnvironment, "GOMODCACHE", filepath.Join(snapshot.Dir, CapturedModuleCacheDir))
	capturedEnvironment = RebindGoToolchainEnvironment(capturedEnvironment, invocation.GOROOT, snapshot.Dir)
	capturedContext, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: snapshot.Dir, GoCommand: CompilerSnapshotGoCommand(snapshot.Dir),
		GoCommandAuthorityPath: CapturedGoLauncherPath(snapshot.Dir), Environment: capturedEnvironment,
		ExactEnvironment: true, IncludeRuntimeHomeAuthority: true,
		Target: options.Target, BuildFlags: options.BuildFlags,
	})
	if err != nil {
		t.Fatalf("resolve captured launcher context: %v (module cache %s)", err, cache)
	}
	liveFingerprint, err := liveContext.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	capturedFingerprint, err := capturedContext.Fingerprint()
	if err != nil || liveFingerprint != capturedFingerprint {
		liveSettings, _ := effectiveGoSettings(context.Background(), root, invocation.Command, invocation.Environment, true)
		capturedSettings, _ := effectiveGoSettings(context.Background(), snapshot.Dir, CompilerSnapshotGoCommand(snapshot.Dir), capturedEnvironment, true)
		liveEnvironment := canonicalGoEnvironmentSettings(liveSettings)
		capturedGoEnvironment := canonicalGoEnvironmentSettings(capturedSettings)
		for _, key := range []string{"LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH"} {
			liveEnvironment[key] = canonicalToolchainLibraryPath(explicitEnvironmentValue(invocation.Environment, true, key), liveSettings["GOROOT"])
			capturedGoEnvironment[key] = canonicalToolchainLibraryPath(explicitEnvironmentValue(capturedEnvironment, true, key), capturedSettings["GOROOT"])
		}
		liveEnvironment["GOMAXPROCS"] = explicitEnvironmentValue(invocation.Environment, true, "GOMAXPROCS")
		capturedGoEnvironment["GOMAXPROCS"] = explicitEnvironmentValue(capturedEnvironment, true, "GOMAXPROCS")
		for _, key := range []string{"GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOINSECURE", "GOROOT", "GOMODCACHE", "GOGCCFLAGS"} {
			if liveEnvironment[key] != capturedGoEnvironment[key] {
				t.Logf("environment setting differs %s: live=%q captured=%q", key, liveEnvironment[key], capturedGoEnvironment[key])
			}
		}
		if liveEnvironment["LD_LIBRARY_PATH"] != capturedGoEnvironment["LD_LIBRARY_PATH"] {
			t.Logf("environment setting differs LD_LIBRARY_PATH: live=%q (GOROOT %q) captured=%q (GOROOT %q)", liveEnvironment["LD_LIBRARY_PATH"], liveSettings["GOROOT"], capturedGoEnvironment["LD_LIBRARY_PATH"], capturedSettings["GOROOT"])
		}
		if liveEnvironment["DYLD_LIBRARY_PATH"] != capturedGoEnvironment["DYLD_LIBRARY_PATH"] {
			t.Logf("environment setting differs DYLD_LIBRARY_PATH: live=%q captured=%q", liveEnvironment["DYLD_LIBRARY_PATH"], capturedGoEnvironment["DYLD_LIBRARY_PATH"])
		}
		if liveEnvironment["GOMAXPROCS"] != capturedGoEnvironment["GOMAXPROCS"] {
			t.Logf("environment setting differs GOMAXPROCS: live=%q captured=%q", liveEnvironment["GOMAXPROCS"], capturedGoEnvironment["GOMAXPROCS"])
		}
		t.Fatalf("live/frozen launcher contexts differ: %s != %s (%v); live=%+v captured=%+v", liveFingerprint, capturedFingerprint, err, liveContext, capturedContext)
	}
}

func TestCompilerSnapshotAllowsGoSymlinkOutsideCapturedToolchain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink launcher fixture is Unix-specific")
	}
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	environment := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="}
	settings, err := effectiveGoSettings(context.Background(), root, "go", environment, false)
	if err != nil {
		t.Fatalf("resolve selected Go toolchain: %v", err)
	}
	goRoot := settings["GOROOT"]
	if goRoot == "" {
		t.Fatal("selected Go toolchain has no GOROOT")
	}
	launcher := filepath.Join(t.TempDir(), "go")
	if err := os.Symlink(filepath.Join(goRoot, "bin", "go"), launcher); err != nil {
		t.Fatalf("create external Go symlink: %v", err)
	}
	options := GoCompilerInputOptions{
		Root: root, GoCommand: launcher, Environment: environment,
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}
	snapshot, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
	if err != nil {
		t.Fatalf("capture compiler snapshot through external Go symlink: %v", err)
	}
	defer snapshot.Remove(context.Background())
	selectedDriver := filepath.Join(snapshot.Dir, CapturedGoRootDir, "bin", "go")
	if info, err := os.Stat(selectedDriver); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("captured selected Go driver is unavailable: %v", err)
	}
}

func TestCompilerSnapshotRejectsExternalDirectDriverDifferentFromGOROOT(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	environment := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="}
	settings, err := effectiveGoSettings(context.Background(), root, "go", environment, false)
	if err != nil {
		t.Fatalf("resolve selected Go toolchain: %v", err)
	}
	goRoot := settings["GOROOT"]
	if goRoot == "" {
		t.Fatal("selected Go toolchain has no GOROOT")
	}
	originalDriver := filepath.Join(goRoot, "bin", "go")
	driverBytes, err := os.ReadFile(originalDriver)
	if err != nil {
		t.Fatal(err)
	}
	// A copied driver outside GOROOT remains executable and resolves the same
	// settings, while the trailing bytes make it a distinct compiler authority.
	driverBytes = append(driverBytes, []byte("\nexternal-driver-marker\n")...)
	externalDriver := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(externalDriver, driverBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	environment = append(environment, "GOROOT="+goRoot)
	if output, err := exec.Command(externalDriver, "env", "GOROOT").CombinedOutput(); err != nil || strings.TrimSpace(string(output)) != goRoot {
		t.Fatalf("external Go driver did not resolve selected GOROOT: %q (%v)", output, err)
	}
	_, err = CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", GoCompilerInputOptions{
		Root: root, GoCommand: externalDriver, Environment: environment,
		Target: "./cmd/vrooli", BuildFlags: []string{"-mod=mod", "-buildvcs=false"},
	}, "")
	var unsupported UncapturableGoDriverError
	if !errors.As(err, &unsupported) || unsupported.SelectedDriver != externalDriver || unsupported.GOROOTDriver != originalDriver {
		t.Fatalf("snapshot external driver error = %v, want typed selected-driver mismatch", err)
	}
}

func TestGoLauncherRejectsUnmodeledShellBehavior(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell launcher fixture is Unix-specific")
	}
	launcher := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nunset GOROOT\nexec /usr/local/go/bin/go \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveGoToolchainInvocation(launcher, nil)
	var unsupported UnsupportedGoLauncherError
	if !errors.As(err, &unsupported) || unsupported.Path != launcher || !strings.Contains(unsupported.Error(), "use the resolved Go driver") {
		t.Fatalf("unmodeled Go launcher error = %v, want typed actionable rejection", err)
	}
}
