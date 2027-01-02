package buildinfo

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveLinkFileOperandsCapturesDirectArchivesAndResponseFiles(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "libfixture.a")
	response := filepath.Join(root, "link.rsp")
	if err := os.WriteFile(archive, []byte("archive-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(response, []byte("-Wl,--whole-archive "+archive+" -Wl,--no-whole-archive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs, files, err := resolveLinkFileOperands([]string{archive, "@" + response}, root, "linux", "amd64", 0, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(inputs, " "), "--whole-archive") {
		t.Fatalf("response file options were not expanded: %v", inputs)
	}
	if !resolvedLinkInputContains(files, archive) || !resolvedLinkInputContains(files, response) {
		t.Fatalf("direct archive or response file was omitted: %+v", files)
	}
	before := digestResolvedLinkInput(t, files, archive)
	if err := os.WriteFile(archive, []byte("archive-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, afterFiles, err := resolveLinkFileOperands([]string{archive, "@" + response}, root, "linux", "amd64", 0, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if after := digestResolvedLinkInput(t, afterFiles, archive); before == after {
		t.Fatal("direct archive content change did not alter its resolved linker input")
	}
}

func TestResolveLinkFileOperandsFailsClosedForRelativeAndCyclicResponseFiles(t *testing.T) {
	root := t.TempDir()
	if _, _, err := resolveLinkFileOperands([]string{"librelative.a"}, root, runtime.GOOS, runtime.GOARCH, 0, map[string]bool{}); err == nil || !strings.Contains(err.Error(), "relative linker file operand") {
		t.Fatalf("relative direct archive error = %v", err)
	}
	response := filepath.Join(root, "cycle.rsp")
	if err := os.WriteFile(response, []byte("@"+response), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveLinkFileOperands([]string{"@" + response}, root, runtime.GOOS, runtime.GOARCH, 0, map[string]bool{}); err == nil || !strings.Contains(err.Error(), "cyclic linker response file") {
		t.Fatalf("cyclic response-file error = %v", err)
	}
}

func TestResolveDarwinWeakFrameworkInput(t *testing.T) {
	root := t.TempDir()
	frameworks := filepath.Join(root, "System", "Library", "Frameworks")
	frameworkDir := filepath.Join(frameworks, "Security.framework")
	libDir := filepath.Join(root, "usr", "lib")
	for _, dir := range []string{frameworkDir, libDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, frameworkDir, "Security.tbd", "framework-v1")
	writeTestFile(t, libDir, "libSystem.tbd", "system-v1")
	for _, flags := range [][]string{{"-weak_framework", "Security"}, {"-Wl,-weak_framework,Security"}} {
		files, err := resolveNativeLinkInputs(context.Background(), root, "darwin", "arm64", nil, []string{libDir}, []string{frameworks}, []goListPackage{{ImportPath: "fixture", CgoLDFLAGS: flags}}, map[string]string{}, map[string]GoCompilerInputAuthority{}, nil, false)
		if err != nil {
			t.Fatalf("resolve weak framework flags %v: %v", flags, err)
		}
		if !resolvedLinkInputContains(files, filepath.Join(frameworkDir, "Security.tbd")) {
			t.Fatalf("weak framework was omitted for flags %v: %+v", flags, files)
		}
	}
}

func TestSelectedDarwinSDKRootBindsCompilerSysroot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	selected, ok, err := selectedDarwinSDKRoot(map[string]string{"GOGCCFLAGS": "-fPIC -isysroot " + root}, nil)
	if err != nil || !ok || selected != root {
		t.Fatalf("selected compiler sysroot = %q, %t, %v", selected, ok, err)
	}
	if _, ok, err := selectedDarwinSDKRoot(map[string]string{}, nil); err != nil || ok {
		t.Fatalf("unselected SDK result = %t, %v", ok, err)
	}
	if _, _, err := selectedDarwinSDKRoot(map[string]string{"GOGCCFLAGS": "-isysroot"}, nil); err == nil {
		t.Fatal("incomplete compiler sysroot flag was accepted")
	}
	other := t.TempDir()
	selected, ok, err = selectedDarwinSDKRoot(map[string]string{"SDKROOT": root, "CGO_LDFLAGS": "-Wl,-syslibroot," + other}, nil)
	if err != nil || !ok || selected != other {
		t.Fatalf("selected Darwin linker sysroot = %q, %t, %v", selected, ok, err)
	}
}

func resolvedLinkInputContains(inputs []GoCompilerInputFile, path string) bool {
	path, _ = filepath.Abs(path)
	for _, input := range inputs {
		if filepath.Clean(input.ResolvedPath) == filepath.Clean(resolveExistingSymlinkPath(path)) {
			return true
		}
	}
	return false
}

func digestResolvedLinkInput(t *testing.T, inputs []GoCompilerInputFile, path string) string {
	t.Helper()
	path, _ = filepath.Abs(path)
	for _, input := range inputs {
		if filepath.Clean(input.ResolvedPath) == filepath.Clean(resolveExistingSymlinkPath(path)) {
			return input.Digest
		}
	}
	t.Fatalf("link input %s not found: %+v", path, inputs)
	return ""
}
