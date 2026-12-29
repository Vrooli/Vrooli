package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestGoBuildContextBindsCompilerSelectedInputsAndInvocation(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport (\n _ \"embed\"\n \"fmt\"\n)\n//go:embed base.txt\nvar base string\nfunc main() { fmt.Print(base) }\n")
	writeTestFile(t, root, "cmd/vrooli/base.txt", "base v1")
	writeTestFile(t, root, "cmd/vrooli/linux.go", "//go:build linux\n\npackage main\n")
	writeTestFile(t, root, "cmd/vrooli/windows.go", "//go:build windows\n\npackage main\n")
	writeTestFile(t, root, "cmd/vrooli/cgo.go", "//go:build cgo\n\npackage main\nimport \"C\"\n")
	writeTestFile(t, root, "cmd/vrooli/feature.go", "//go:build feature\n\npackage main\nimport _ \"embed\"\n//go:embed feature.txt\nvar feature string\n")
	writeTestFile(t, root, "cmd/vrooli/feature.txt", "feature v1")
	base := GoBuildContextOptions{
		Root:                        root,
		GoCommand:                   "go",
		Environment:                 []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target:                      "./cmd/vrooli",
		BuildFlags:                  []string{"-trimpath", "-buildvcs=false"},
		IncludeRuntimeHomeAuthority: true,
	}
	buildFixtureWithInvocation(t, base)
	original, err := ResolveGoBuildContext(base)
	if err != nil {
		t.Fatal(err)
	}
	if original.GOOS != "linux" || original.GOARCH != "amd64" || original.CGOEnabled != "0" {
		t.Fatalf("resolved target = %s/%s CGO=%s", original.GOOS, original.GOARCH, original.CGOEnabled)
	}
	if !slicesContain(original.CompilerInputTargets, "example.test/root/cmd/vrooli") {
		t.Fatalf("closure targets = %v", original.CompilerInputTargets)
	}
	originalFiles := originalClosureFiles(t, base)
	if !slicesContain(originalFiles, "example.test/root/cmd/vrooli/base.txt") {
		t.Fatal("base embed was not included in the closure")
	}
	if !slicesContain(originalFiles, "fmt/print.go") {
		t.Fatal("selected standard-library source was not included in the closure")
	}
	originalClosure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: base.Environment, Target: base.Target, BuildFlags: base.BuildFlags,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"driver", "tool:compile", "tool:link", "tool:asm"} {
		if !slicesContainAuthority(originalClosure.Authorities, "go-toolchain", kind) {
			t.Fatalf("selected Go toolchain authority %q missing: %+v", kind, originalClosure.Authorities)
		}
	}
	standardPackage, rootPackage := false, false
	for _, pkg := range originalClosure.Packages {
		if pkg.ImportPath == "fmt" {
			standardPackage = pkg.Standard
		}
		if pkg.ImportPath == "example.test/root/cmd/vrooli" {
			rootPackage = !pkg.Standard
		}
	}
	if !standardPackage || !rootPackage {
		t.Fatalf("package metadata did not classify standard and repository packages: stdlib=%t root=%t", standardPackage, rootPackage)
	}
	originalFingerprint, err := original.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		mutate func(*GoBuildContextOptions) error
	}{
		{name: "cross target and cgo", mutate: func(options *GoBuildContextOptions) error {
			options.Environment = []string{"GOOS=windows", "GOARCH=arm64", "CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="}
			return nil
		}},
		{name: "cgo-selected file", mutate: func(options *GoBuildContextOptions) error {
			options.Environment = []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=1", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="}
			return nil
		}},
		{name: "build tags select source and embed", mutate: func(options *GoBuildContextOptions) error {
			options.BuildFlags = []string{"-trimpath", "-buildvcs=false", "-tags=feature"}
			return nil
		}},
		{name: "overlay replacement", mutate: func(options *GoBuildContextOptions) error {
			replacement := filepath.Join(root, "testdata", "replacement.go")
			if err := os.MkdirAll(filepath.Dir(replacement), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(replacement, []byte("package main\nconst Replaced = true\n"), 0o644); err != nil {
				return err
			}
			options.Overlays = []GoOverlayEntry{{ReplacedPath: filepath.Join(root, "cmd", "vrooli", "linux.go"), ReplacementPath: replacement}}
			return nil
		}},
		{name: "module authority", mutate: func(_ *GoBuildContextOptions) error {
			return os.WriteFile(filepath.Join(root, "go.sum"), []byte("example.test/dep v1.0.0 h1:new\n"), 0o644)
		}},
		{name: "toolchain process environment", mutate: func(options *GoBuildContextOptions) error {
			options.Environment = append(options.Environment, "GOMAXPROCS=2")
			return nil
		}},
		{name: "selected compiler source", mutate: func(_ *GoBuildContextOptions) error {
			return os.WriteFile(filepath.Join(root, "cmd", "vrooli", "linux.go"), []byte("//go:build linux\n\npackage main\nconst Changed = true\n"), 0o644)
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			writeContextModule(t, root)
			writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport (\n _ \"embed\"\n \"fmt\"\n)\n//go:embed base.txt\nvar base string\nfunc main() { fmt.Print(base) }\n")
			writeTestFile(t, root, "cmd/vrooli/base.txt", "base v1")
			writeTestFile(t, root, "cmd/vrooli/linux.go", "//go:build linux\n\npackage main\n")
			writeTestFile(t, root, "cmd/vrooli/windows.go", "//go:build windows\n\npackage main\n")
			writeTestFile(t, root, "cmd/vrooli/cgo.go", "//go:build cgo\n\npackage main\nimport \"C\"\n")
			writeTestFile(t, root, "cmd/vrooli/feature.go", "//go:build feature\n\npackage main\nimport _ \"embed\"\n//go:embed feature.txt\nvar feature string\n")
			writeTestFile(t, root, "cmd/vrooli/feature.txt", "feature v1")
			options := base
			options.Environment = append([]string(nil), base.Environment...)
			options.BuildFlags = append([]string(nil), base.BuildFlags...)
			options.Overlays = nil
			if err := test.mutate(&options); err != nil {
				t.Fatal(err)
			}
			buildFixtureWithInvocation(t, options)
			changed, err := ResolveGoBuildContext(options)
			if err != nil {
				t.Fatal(err)
			}
			fingerprint, err := changed.Fingerprint()
			if err != nil {
				t.Fatal(err)
			}
			if fingerprint == originalFingerprint {
				t.Fatal("context digest did not change when compiler authority changed")
			}
			if test.name == "cross target and cgo" {
				files := originalClosureFiles(t, options)
				if !slicesContain(files, "example.test/root/cmd/vrooli/windows.go") || slicesContain(files, "example.test/root/cmd/vrooli/linux.go") {
					t.Fatalf("cross-target closure selected wrong files: %v", files)
				}
			}
			if test.name == "build tags select source and embed" {
				files := originalClosureFiles(t, options)
				if !slicesContain(files, "example.test/root/cmd/vrooli/feature.go") || !slicesContain(files, "example.test/root/cmd/vrooli/feature.txt") {
					t.Fatalf("tagged source/embed missing from closure: %v", files)
				}
			}
			if test.name == "cgo-selected file" {
				files := originalClosureFiles(t, options)
				if !slicesContain(files, "example.test/root/cmd/vrooli/cgo.go") {
					t.Fatalf("CGO_ENABLED=1 file missing from closure: %v", files)
				}
			}
		})
	}
}

func TestGoBuildContextBindsSelectedGOENVFileBytesAtSamePath(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/app/main.go", "package main\nfunc main() {}\n")
	goEnvPath := filepath.Join(t.TempDir(), "go.env")
	writeTestFile(t, filepath.Dir(goEnvPath), filepath.Base(goEnvPath), "GOFLAGS=-p=1\n")
	options := GoBuildContextOptions{
		Root: root, GoCommand: "go", ExactEnvironment: true,
		Environment: []string{
			"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=0",
			"GOENV=" + goEnvPath, "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOCACHE=" + t.TempDir(),
		},
		Target: "./cmd/app", BuildFlags: []string{"-buildvcs=false"},
	}
	before, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	beforeFingerprint, err := before.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Dir(goEnvPath), filepath.Base(goEnvPath), "GOFLAGS=-p=2\n")
	after, err := ResolveGoBuildContext(options)
	if err != nil {
		t.Fatal(err)
	}
	afterFingerprint, err := after.Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if beforeFingerprint == afterFingerprint {
		t.Fatal("changing selected GOENV bytes at the same path did not change compiler context identity")
	}
}

func TestResolveGoCompilerInputClosureCancelsPackageProbeWithoutPartialResult(t *testing.T) {
	originalListCommand := compilerInputListCommand
	t.Cleanup(func() { compilerInputListCommand = originalListCommand })
	compilerInputListCommand = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sleep", "30")
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	closure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Context: ctx, Root: root, GoCommand: "go", Target: "./cmd/vrooli",
		EffectiveGoSettings: map[string]string{}, Environment: []string{"GOWORK=off"},
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("closure error = %v, want context deadline", err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("canceled package probe took %s", elapsed)
	}
	if closure.Fingerprint != "" || len(closure.ResolvedFiles) != 0 || len(closure.Packages) != 0 {
		t.Fatalf("canceled resolver returned a partial closure: %+v", closure)
	}
}

func TestPinGoEnvironmentConfigUsesCapturedPersistentSettings(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(config, []byte("GOEXPERIMENT=fieldtrack\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", config)
	t.Setenv("GOEXPERIMENT", "")
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	environment, err := PinGoEnvironmentConfig(context.Background(), root, command, directory, os.Environ())
	if err != nil {
		t.Fatalf("PinGoEnvironmentConfig: %v", err)
	}
	pinned := explicitEnvironmentValue(environment, false, "GOENV")
	if pinned == "" || pinned == "off" || pinned == config {
		t.Fatalf("pinned GOENV path = %q, want a copied config", pinned)
	}
	if err := os.WriteFile(config, []byte("GOEXPERIMENT=noloopvar\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := goEnvSetting(t, command, root, environment, "GOEXPERIMENT"); got != "fieldtrack" {
		t.Fatalf("pinned GOEXPERIMENT = %q, want captured value", got)
	}
}

func goEnvSetting(t *testing.T, command, root string, environment []string, setting string) string {
	t.Helper()
	cmd := exec.Command(command, "env", setting)
	cmd.Dir = root
	cmd.Env = compilerEnvironment(environment, false)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go env %s: %v: %s", setting, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestRootCLIContextFailsClosedWithoutRuntimeHomeAuthority(t *testing.T) {
	_, err := ResolveGoBuildContext(GoBuildContextOptions{
		Root: t.TempDir(), GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	})
	if err == nil || !strings.Contains(err.Error(), "requires runtime-home snapshot authority") {
		t.Fatalf("root context without runtime-home authority error = %v", err)
	}
}

func TestGoToolchainInputsBindPatchedSameVersionCompilerBinary(t *testing.T) {
	root := t.TempDir()
	toolDir := filepath.Join(root, "pkg", "tool", runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goBinary := filepath.Join(root, "bin", "go")
	writeTestFile(t, root, "bin/go", "go driver same version")
	goRoot := filepath.Join(root, "selected-goroot")
	writeTestFile(t, goRoot, "bin/go", "selected go driver same version")
	writeTestFile(t, goRoot, "VERSION", "go1.test\n")
	for _, name := range []string{"compile", "link", "asm"} {
		writeTestFile(t, toolDir, name, name+" same version first build")
	}
	settings := map[string]string{"GOROOT": goRoot, "GOTOOLDIR": toolDir, "CGO_ENABLED": "0", "GOOS": runtime.GOOS}
	resolve := func() string {
		t.Helper()
		files := map[string]string{}
		details := map[string]GoCompilerInputFile{}
		authorities := map[string]GoCompilerInputAuthority{}
		if err := addGoToolchainInputs(goBinary, settings, files, details, authorities, os.ReadFile); err != nil {
			t.Fatal(err)
		}
		return authorities["go-toolchain\x00tool:compile"].Digest
	}
	before := resolve()
	writeTestFile(t, toolDir, "compile", "compile same reported version but patched implementation")
	if after := resolve(); before == after {
		t.Fatal("same-version compiler binary patch did not change toolchain input digest")
	}
}

func TestGoEnvironmentFingerprintCanonicalizesTemporaryCgoBuildDirectories(t *testing.T) {
	first := canonicalGoEnvironmentSettings(map[string]string{"GOGCCFLAGS": "-ffile-prefix-map=/tmp/TestBuild/001/go-build123=/tmp/go-build -fPIC"})
	second := canonicalGoEnvironmentSettings(map[string]string{"GOGCCFLAGS": "-ffile-prefix-map=/tmp/TestBuild/002/go-build987=/tmp/go-build -fPIC"})
	firstDigest, err := digestJSON(first)
	if err != nil {
		t.Fatal(err)
	}
	secondDigest, err := digestJSON(second)
	if err != nil {
		t.Fatal(err)
	}
	if firstDigest != secondDigest {
		t.Fatal("ephemeral Go build work directory changed the compiler context identity")
	}
}

func buildFixtureWithInvocation(t *testing.T, options GoBuildContextOptions) string {
	t.Helper()
	command := options.GoCommand
	if command == "" {
		command = "go"
	}
	args := append([]string{"build"}, options.BuildFlags...)
	overlay, cleanup, err := writeCompilerOverlay(options.Overlays)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if overlay != "" {
		args = append(args, "-overlay="+overlay)
	}
	outputPath := filepath.Join(t.TempDir(), "fixture-binary")
	args = append(args, "-o", outputPath, options.Target)
	cmd := exec.Command(command, args...)
	cmd.Dir = options.Root
	cmd.Env = mergeEnvironment(os.Environ(), options.Environment)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compiler rejected fixture invocation: %v\n%s", err, output)
	}
	return outputPath
}

func containsResolvedPath(closure GoCompilerInputClosure, path string) bool {
	path = filepath.Clean(path)
	for _, input := range closure.ResolvedFiles {
		if filepath.Clean(input.ResolvedPath) == path {
			return true
		}
	}
	return false
}

func slicesContainAuthority(authorities []GoCompilerInputAuthority, module, kind string) bool {
	for _, authority := range authorities {
		if authority.Module == module && authority.Kind == kind && isSHA256(authority.Digest) {
			return true
		}
	}
	return false
}

func compilerPackageHasEmbedPattern(packages []GoCompilerInputPackage, importPath, pattern string) bool {
	for _, pkg := range packages {
		if pkg.ImportPath == importPath && slicesContain(pkg.EmbedPatterns, pattern) {
			return true
		}
	}
	return false
}

func digestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func originalClosureFiles(t *testing.T, options GoBuildContextOptions) []string {
	t.Helper()
	closure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: options.Root, GoCommand: options.GoCommand, Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags, Overlays: options.Overlays,
	})
	if err != nil {
		t.Fatal(err)
	}
	return closure.Files
}

func writeContextModule(t *testing.T, root string) {
	t.Helper()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.test/root\n\ngo 1.22\n")
	writeTestFile(t, root, "go.sum", "example.test/dep v1.0.0 h1:old\n")
}

func isolatedCompilerEnvironment() []string {
	var result []string
	for _, item := range os.Environ() {
		key, _, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		switch key {
		case "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOWORK", "GOTOOLCHAIN":
			continue
		}
		result = append(result, item)
	}
	return append(result, "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=")
}

func slicesContain(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func TestPinnedGoCacheProgramVisibleToLiveAudit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux process audit fixture uses a shell launcher")
	}
	command := filepath.Join(t.TempDir(), "go")
	if err := os.WriteFile(command, []byte(`#!/bin/sh
if [ "$2" = GOENV ]; then echo "$GOENV"; exit 0; fi
[ "$GOCACHEPROG" = "$EXPECTED_HELPER" ] || exit 1
echo '{}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, file, override, want string }{
		{"copied", "/fixture/helper", "", "/fixture/helper"},
		{"override", "/fixture/helper", "/process/helper", "/process/helper"},
		{"unmanaged", "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			config := filepath.Join(root, "env")
			if err := os.WriteFile(config, []byte("GOCACHEPROG="+tt.file+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", config)
			t.Setenv("GOCACHEPROG", tt.override)
			t.Setenv("EXPECTED_HELPER", tt.want)
			env, err := PinGoEnvironmentConfig(context.Background(), root, command, t.TempDir(), os.Environ())
			if err != nil {
				t.Fatal(err)
			}
			if got := explicitEnvironmentValue(env, true, "GOCACHEPROG"); got != tt.want {
				t.Fatalf("audit sees %q, want %q", got, tt.want)
			}
		})
	}
}
