package buildinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCompilerClosureReturnsBuildSelectedInputsAndEmbedPatternMembership(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOOS", "windows")
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/app/main.go", "package main\nimport _ \"embed\"\n//go:embed assets/*.txt\nvar assets embed.FS\nfunc main() {}\n")
	writeTestFile(t, root, "cmd/app/linux.go", "//go:build linux\n\npackage main\n")
	writeTestFile(t, root, "cmd/app/windows.go", "//go:build windows\n\npackage main\n")
	writeTestFile(t, root, "cmd/app/assets/one.txt", "one")
	options := GoCompilerInputOptions{Root: root, GoCommand: "go", Environment: isolatedCompilerEnvironment(), ExactEnvironment: true, Target: "./cmd/app", BuildFlags: []string{"-buildvcs=false"}}
	first, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatal(err)
	}
	if !slicesContain(first.Files, "example.test/root/cmd/app/linux.go") || slicesContain(first.Files, "example.test/root/cmd/app/windows.go") {
		t.Fatalf("build-selected source set incorrect: %v", first.Files)
	}
	if !compilerPackageHasEmbedPattern(first.Packages, "example.test/root/cmd/app", "assets/*.txt") {
		t.Fatalf("embed pattern metadata missing: %+v", first.Packages)
	}
	writeTestFile(t, root, "cmd/app/assets/two.txt", "two")
	second, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatal(err)
	}
	if first.Fingerprint == second.Fingerprint || !slicesContain(second.Files, "example.test/root/cmd/app/assets/two.txt") {
		t.Fatalf("new embed match did not update closure: first=%v second=%v", first.Files, second.Files)
	}
	if err := os.Remove(filepath.Join(root, "cmd/app/assets/one.txt")); err != nil {
		t.Fatal(err)
	}
	third, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatal(err)
	}
	if second.Fingerprint == third.Fingerprint || slicesContain(third.Files, "example.test/root/cmd/app/assets/one.txt") {
		t.Fatalf("removed embed match remained in closure: second=%v third=%v", second.Files, third.Files)
	}
}

func TestCompilerClosureIgnoresUnrelatedBroadRootSources(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "internal/unrelated/noise.go", "package unrelated\nconst Value = 1\n")
	options := GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-trimpath", "-buildvcs=false"}, IncludeRuntimeHomeAuthority: true,
	}
	beforeSource, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	beforeClosure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: options.Root, GoCommand: options.GoCommand, Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "internal/unrelated/noise.go", "package unrelated\nconst Value = 2\n")
	afterSource, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	afterClosure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: options.Root, GoCommand: options.GoCommand, Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags,
	})
	if err != nil {
		t.Fatal(err)
	}
	if beforeSource == afterSource {
		t.Fatal("fixture edit did not change the legacy broad .fp source digest")
	}
	if beforeClosure.Fingerprint != afterClosure.Fingerprint {
		t.Fatal("unrelated broad-root package changed the compiler-resolved closure")
	}
}

func TestCompilerClosureReadsOverlayFromEffectiveGOFLAGS(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	replacement := filepath.Join(root, "replacement source.go")
	writeTestFile(t, root, "replacement source.go", "package main\nfunc main() {}\nconst Replaced = true\n")
	overlay := filepath.Join(root, "overlay file.json")
	payload := `{"Replace":{"` + filepath.Join(root, "cmd", "vrooli", "main.go") + `":"` + replacement + `"}}`
	if err := os.WriteFile(overlay, []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	closure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS='-overlay=" + overlay + "'"},
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	buildFixtureWithInvocation(t, GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS='-overlay=" + overlay + "'"},
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	})
	if len(closure.Overlays) != 1 || closure.Overlays[0].ReplacementPath != replacement {
		t.Fatalf("GOFLAGS overlay was not resolved: %+v", closure.Overlays)
	}
	before := closure.Fingerprint
	writeTestFile(t, root, "replacement source.go", "package main\nconst Replaced = false\n")
	after, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS='-overlay=" + overlay + "'"},
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	})
	if err != nil || before == after.Fingerprint {
		t.Fatalf("GOFLAGS overlay edit did not invalidate closure: %v", err)
	}
}

func TestCompilerSnapshotFailsClosedForEffectiveGOFLAGSOverlay(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	replacementB := filepath.Join(root, "replacement-b.go")
	writeTestFile(t, root, "replacement-a.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "replacement-b.go", "package main\nfunc main() { _ = 1 }\n")
	overlay := filepath.Join(root, "overlay.json")
	writeOverlay := func(replacement string) {
		t.Helper()
		payload := `{"Replace":{"` + filepath.Join(root, "cmd", "vrooli", "main.go") + `":"` + replacement + `"}}`
		if err := os.WriteFile(overlay, []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	environment := []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-overlay=" + overlay}
	options := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: environment,
		Target: "./cmd/vrooli", BuildFlags: []string{"-buildvcs=false"},
	}
	writeOverlay(filepath.Join(root, "replacement-a.go"))
	before, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatalf("resolve initial overlay closure: %v", err)
	}
	writeOverlay(replacementB)
	after, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatalf("resolve mutated overlay closure: %v", err)
	}
	if before.Fingerprint == after.Fingerprint || before.Overlays[0].ReplacementPath == after.Overlays[0].ReplacementPath {
		t.Fatal("overlay mutation did not change the resolved closure")
	}
	_, err = CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
	var unsupported UncapturableGoOverlayError
	if !errors.As(err, &unsupported) || unsupported.Descriptor != overlay {
		t.Fatalf("capture effective overlay = %v, want actionable fail-closed error for %s", err, overlay)
	}
}

func TestCompilerSnapshotFailsClosedForMutableGoToolExecHelper(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	helper := filepath.Join(t.TempDir(), "toolexec")
	options := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=-toolexec=" + helper},
		Target: "./cmd/vrooli", IncludeRuntimeHomeAuthority: true,
	}
	for _, body := range []string{"#!/bin/sh\nexit 0\n", "#!/bin/sh\nprintf changed\nexit 0\n"} {
		if err := os.WriteFile(helper, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := CaptureExecutableCompilerInputSnapshot(context.Background(), root, "vrooli", options, "")
		var unsupported UncapturableGoToolExecError
		if !errors.As(err, &unsupported) || unsupported.Command != helper {
			t.Fatalf("snapshot error = %v, want typed fail-closed error for mutable helper %s", err, helper)
		}
	}
}

func TestCompilerClosureBindsEffectiveModfileAuthority(t *testing.T) {
	root := t.TempDir()
	writeContextModule(t, root)
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "build.alt.mod", "module example.test/root\n\ngo 1.22\n")
	options := GoCompilerInputOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-modfile=build.alt.mod", "-mod=mod", "-buildvcs=false"},
	}
	before, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatal(err)
	}
	buildFixtureWithInvocation(t, GoBuildContextOptions{
		Root: options.Root, GoCommand: options.GoCommand, Environment: options.Environment,
		Target: options.Target, BuildFlags: options.BuildFlags,
	})
	writeTestFile(t, root, "build.alt.mod", "module example.test/root\n\ngo 1.23\n")
	after, err := ResolveGoCompilerInputClosure(options)
	if err != nil {
		t.Fatal(err)
	}
	if before.Fingerprint == after.Fingerprint {
		t.Fatal("effective -modfile authority change did not invalidate the compiler closure")
	}
}
