package hosttools

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The resolver's declared tool list and the service manifest's hostTools entry
// must name exactly the same tools, so an operator reads one list and a new
// dependency is declared in one place.
func TestDeclaredToolsMatchServiceManifest(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		HostTools []struct {
			Name string `json:"name"`
		} `json:"hostTools"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(manifest.HostTools))
	for _, tool := range manifest.HostTools {
		got = append(got, tool.Name)
	}
	want := Tools()
	if len(got) != len(want) {
		t.Fatalf("service.json hostTools = %v, hosttools.Tools() = %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("service.json hostTools = %v, hosttools.Tools() = %v", got, want)
		}
	}
}

func writeTool(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func TestLookupPrefersBundledOverPath(t *testing.T) {
	dir := t.TempDir()
	bundled := writeTool(t, dir, "adb", 0o755)
	got := Lookup("adb", []string{dir}, func(string) (string, error) { return "/usr/bin/adb", nil })
	if !got.Available || got.Source != SourceBundled || got.Path != bundled {
		t.Fatalf("resolution = %+v, want bundled %s", got, bundled)
	}
}

// A tool the app did not ship still resolves when it is on PATH.
func TestLookupFallsBackToPath(t *testing.T) {
	dir := t.TempDir()
	got := Lookup("adb", []string{dir}, func(string) (string, error) { return "/usr/bin/adb", nil })
	if !got.Available || got.Source != SourcePath || got.Path != "/usr/bin/adb" {
		t.Fatalf("resolution = %+v, want PATH /usr/bin/adb", got)
	}
}

// A non-executable file in a tool directory is not a bundle.
func TestLookupIgnoresNonExecutableBundledFile(t *testing.T) {
	dir := t.TempDir()
	writeTool(t, dir, "adb", 0o644)
	got := Lookup("adb", []string{dir}, func(string) (string, error) { return "", errors.New("not found") })
	if got.Available || got.Source != SourceMissing {
		t.Fatalf("resolution = %+v, want missing", got)
	}
	if got.NextAction == "" {
		t.Fatal("a missing tool must name a next action")
	}
}

func TestLookupMissing(t *testing.T) {
	got := Lookup("ffmpeg", nil, func(string) (string, error) { return "", errors.New("not found") })
	if got.Available || got.Path != "" || got.Source != SourceMissing {
		t.Fatalf("resolution = %+v, want missing", got)
	}
}

func TestToolRootsIncludesEnvDir(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	t.Setenv(EnvToolDir, a+string(os.PathListSeparator)+b)
	roots := ToolRoots()
	if len(roots) < 2 || roots[0] != a || roots[1] != b {
		t.Fatalf("roots = %+v, want %s and %s first", roots, a, b)
	}
}

func TestToolRootsIncludesGovernedDirs(t *testing.T) {
	sdk, home := t.TempDir(), t.TempDir()
	t.Setenv("ANDROID_SDK_ROOT", sdk)
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("HOME", home)
	roots := ToolRoots()
	wantSDK := filepath.Join(sdk, "platform-tools")
	wantBin := filepath.Join(home, ".vrooli", "bin")
	var foundSDK, foundBin bool
	for _, root := range roots {
		foundSDK = foundSDK || root == wantSDK
		foundBin = foundBin || root == wantBin
	}
	if !foundSDK || !foundBin {
		t.Fatalf("roots = %+v, want %s and %s", roots, wantSDK, wantBin)
	}
}

func TestBinaryFallsBackToBareNameWhenMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvToolDir, dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("HOME", t.TempDir())
	Invalidate()
	defer Invalidate()
	if got := Binary("ffmpeg"); got != "ffmpeg" {
		t.Fatalf("Binary(missing) = %q, want the bare name so exec names the tool", got)
	}
	if Available("ffmpeg") {
		t.Fatal("ffmpeg must not be available before install")
	}
	tool := writeTool(t, dir, "ffmpeg", 0o755)
	if got := Binary("ffmpeg"); got != tool {
		t.Fatalf("Binary = %q, want the resolved path %q", got, tool)
	}
	if !Available("ffmpeg") {
		t.Fatal("ffmpeg must resolve once installed")
	}
}

func TestResolveIsolatesBundledFromPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvToolDir, dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("HOME", t.TempDir())
	Invalidate()
	defer Invalidate()
	bundled := writeTool(t, dir, "adb", 0o755)
	got := Resolve("adb")
	if !got.Available || got.Source != SourceBundled || got.Path != bundled {
		t.Fatalf("resolution = %+v, want bundled %s", got, bundled)
	}
}

// A miss is not cached: after a tool appears on disk the next Resolve finds it,
// so an operator who installs the SDK mid-session need not restart.
func TestResolvePicksUpToolAfterInstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EnvToolDir, dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANDROID_SDK_ROOT", "")
	t.Setenv("ANDROID_HOME", "")
	t.Setenv("HOME", t.TempDir())
	Invalidate()
	defer Invalidate()
	if got := Resolve("adb"); got.Available {
		t.Fatalf("expected adb missing before install, got %+v", got)
	}
	writeTool(t, dir, "adb", 0o755)
	got := Resolve("adb")
	if !got.Available || got.Source != SourceBundled {
		t.Fatalf("after install = %+v, want bundled", got)
	}
}

func TestComponentCatalogNamesTheSameHostTools(t *testing.T) {
	// The strategy component catalog is the shared declaration consumed by
	// readiness, while hosttools.Tools() is the resolver/CLI source. Keep them
	// equal so a new host binary is added in both places or fails here.
	require := slices.Equal(Tools(), strategy.HostToolComponentNames())
	if !require {
		t.Fatalf("hosttools.Tools() = %v, strategy host-tool components = %v", Tools(), strategy.HostToolComponentNames())
	}
}

func TestComponentRootOverridesAndIsSearchedBeforePath(t *testing.T) {
	root := t.TempDir()
	t.Setenv(EnvComponentDir, root)
	if got := ComponentRoot(); got != root {
		t.Fatalf("ComponentRoot() = %q, want %q", got, root)
	}
	name := "adb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	componentDir := filepath.Join(root, "adb")
	if err := os.MkdirAll(componentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(componentDir, name)
	if err := os.WriteFile(path, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolved := Lookup("adb", ToolRoots(), func(string) (string, error) { return "/usr/bin/adb", nil })
	if !resolved.Available || resolved.Source != SourceBundled || resolved.Path != path {
		t.Fatalf("managed component was not preferred: %+v", resolved)
	}
}
