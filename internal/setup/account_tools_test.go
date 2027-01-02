package setup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	vroolibuild "github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func buildAccountToolFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	source := `package main

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	if message := os.Getenv("ACCOUNT_TOOL_TEST_FAIL"); message != "" {
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
	if raw := os.Getenv("ACCOUNT_TOOL_TEST_SLEEP_MS"); raw != "" {
		if milliseconds, err := strconv.Atoi(raw); err == nil && milliseconds > 0 {
			time.Sleep(time.Duration(milliseconds) * time.Millisecond)
		}
	}
	if version := os.Getenv("ACCOUNT_TOOL_TEST_VERSION"); version != "" {
		fmt.Println(version)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module accounttoolfixture\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("write fixture go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0o644); err != nil {
		t.Fatalf("write fixture main.go: %v", err)
	}
	name := "fixture"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GOFLAGS=")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build account tool fixture: %v: %s", err, output)
	}
	return out
}

func copyAccountToolFixture(t *testing.T, source, destination string) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read account tool fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	if err := os.WriteFile(destination, data, 0o755); err != nil {
		t.Fatalf("write account tool fixture %s: %v", destination, err)
	}
}

func accountToolFixturePath(dir, command string) string {
	path := filepath.Join(dir, command)
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(command), ".exe") {
		path += ".exe"
	}
	return path
}

func snapshotAccountToolTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			snapshot[relative] = "dir:" + info.Mode().String()
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		snapshot[relative] = fmt.Sprintf("file:%s:%x", info.Mode(), sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snapshot
}

func runAccountToolCheck(t *testing.T, home string, tools ...string) (string, error) {
	t.Helper()
	var stdout bytes.Buffer
	err := checkAccountTools(context.Background(), home, tools, &stdout)
	return stdout.String(), err
}

func TestCheckAccountToolsAcceptsProcessPathTools(t *testing.T) {
	fixture := buildAccountToolFixture(t)
	t.Run("git", func(t *testing.T) {
		pathDir := t.TempDir()
		copyAccountToolFixture(t, fixture, accountToolFixturePath(pathDir, "git"))
		home := t.TempDir()
		t.Setenv("PATH", pathDir)
		t.Setenv("ACCOUNT_TOOL_TEST_VERSION", "git version 2.0.0")
		beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

		output, err := runAccountToolCheck(t, home, "git")
		if err != nil {
			t.Fatalf("checkAccountTools(git): %v", err)
		}
		if !strings.Contains(output, "git version 2.0.0") {
			t.Fatalf("output = %q, want observed git version", output)
		}
		if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
			t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
		}
		if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
			t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
		}
	})
	t.Run("pinned node", func(t *testing.T) {
		manifest, err := loadAccountToolManifest("node")
		if err != nil {
			t.Fatal(err)
		}
		pathDir := t.TempDir()
		copyAccountToolFixture(t, fixture, accountToolFixturePath(pathDir, "node"))
		home := t.TempDir()
		t.Setenv("PATH", pathDir)
		t.Setenv("ACCOUNT_TOOL_TEST_VERSION", "v"+manifest.Version)
		beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

		output, err := runAccountToolCheck(t, home, "node")
		if err != nil {
			t.Fatalf("checkAccountTools(node): %v", err)
		}
		if !strings.Contains(output, manifest.Version) {
			t.Fatalf("output = %q, want manifest version %s", output, manifest.Version)
		}
		if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
			t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
		}
		if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
			t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
		}
	})
}

func TestCheckAccountToolsAcceptsCanonicalVrooliLauncher(t *testing.T) {
	fixture := buildAccountToolFixture(t)
	manifest, err := loadAccountToolManifest("node")
	if err != nil {
		t.Fatal(err)
	}
	target, found, err := hostreqkit.UniqueLauncherTarget(manifest.Acquisition, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Skip("node has no canonical directory launcher target on this host")
	}
	home := t.TempDir()
	runtimeRoot, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	binDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	optDir := filepath.Join(runtimeRoot, "opt", "node")
	payload := filepath.Join(optDir, filepath.FromSlash(target.BinPath))
	copyAccountToolFixture(t, fixture, payload)
	launcher, err := hostreqkit.ToolLauncherForTarget(runtime.GOOS, "node", optDir, target)
	if err != nil {
		t.Fatal(err)
	}
	launcherPath := launcher.Path(binDir)
	if err := os.MkdirAll(filepath.Dir(launcherPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcherPath, launcher.Render(), 0o755); err != nil {
		t.Fatal(err)
	}
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	t.Setenv("ACCOUNT_TOOL_TEST_VERSION", manifest.Version)
	before := snapshotAccountToolTree(t, home)

	output, err := runAccountToolCheck(t, home, "node")
	if err != nil {
		t.Fatalf("checkAccountTools(node via canonical launcher): %v", err)
	}
	if !strings.Contains(output, manifest.Version) {
		t.Fatalf("output = %q, want manifest version %s", output, manifest.Version)
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(before, after) {
		t.Fatalf("home changed during check: before=%v after=%v", before, after)
	}
}

func TestCheckAccountToolsVerifiesGoToolchainFromProcessPath(t *testing.T) {
	manifest, err := loadAccountToolManifest("go")
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is unavailable for the test host")
	}
	invocation, err := vroolibuild.ResolveGoToolchainInvocation(goPath, os.Environ())
	if err != nil {
		t.Skipf("go command is not a readable toolchain: %v", err)
	}
	binary, err := buildinfo.ReadFile(invocation.Command)
	if err != nil {
		t.Skipf("go driver build info is unavailable: %v", err)
	}
	if !hostreqkit.VersionMatches(binary.GoVersion, manifest.Version) {
		t.Skipf("test Go %q does not satisfy repository manifest %s", binary.GoVersion, manifest.Version)
	}
	home := t.TempDir()
	pathDir := filepath.Dir(invocation.Command)
	t.Setenv("PATH", pathDir)
	before := snapshotAccountToolTree(t, home)

	output, err := runAccountToolCheck(t, home, "go")
	if err != nil {
		t.Fatalf("checkAccountTools(go): %v", err)
	}
	if !strings.Contains(output, binary.GoVersion) {
		t.Fatalf("output = %q, want Go version %s", output, binary.GoVersion)
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(before, after) {
		t.Fatalf("home changed during check: before=%v after=%v", before, after)
	}
}

func TestCheckAccountToolsRejectsUnavailableToolWithoutMutation(t *testing.T) {
	manifest, err := loadAccountToolManifest("node")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

	output, err := runAccountToolCheck(t, home, "node")
	if err == nil {
		t.Fatal("unavailable tool was accepted")
	}
	for _, want := range []string{"account tool node", "not available", manifest.InstallHint} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want %q", err.Error(), want)
		}
	}
	if output != "" {
		t.Fatalf("unavailable tool wrote to stdout: %q", output)
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
	}
	if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
		t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
	}
}

func TestCheckAccountToolsRejectsVersionMismatchWithoutMutation(t *testing.T) {
	fixture := buildAccountToolFixture(t)
	manifest, err := loadAccountToolManifest("node")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	pathDir := t.TempDir()
	copyAccountToolFixture(t, fixture, accountToolFixturePath(pathDir, "node"))
	t.Setenv("PATH", pathDir)
	t.Setenv("ACCOUNT_TOOL_TEST_VERSION", "v0.0.0")
	beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

	output, err := runAccountToolCheck(t, home, "node")
	if err == nil {
		t.Fatal("version mismatch was accepted")
	}
	for _, want := range []string{"version mismatch", "v0.0.0", manifest.Version} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want %q", err.Error(), want)
		}
	}
	if output != "" {
		t.Fatalf("mismatched tool wrote to stdout: %q", output)
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
	}
	if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
		t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
	}
}

func TestCheckAccountToolsRejectsProbeFailureWithoutMutation(t *testing.T) {
	fixture := buildAccountToolFixture(t)
	home := t.TempDir()
	pathDir := t.TempDir()
	copyAccountToolFixture(t, fixture, accountToolFixturePath(pathDir, "git"))
	t.Setenv("PATH", pathDir)
	t.Setenv("ACCOUNT_TOOL_TEST_FAIL", "fixture probe failure")
	beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

	output, err := runAccountToolCheck(t, home, "git")
	if err == nil {
		t.Fatal("failed version probe was accepted")
	}
	for _, want := range []string{"could not report its version", "fixture probe failure"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want %q", err.Error(), want)
		}
	}
	if output != "" {
		t.Fatalf("failed probe wrote to stdout: %q", output)
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
	}
	if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
		t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
	}
}

func TestCheckAccountToolsRejectsUnknownToolWithoutMutation(t *testing.T) {
	home := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	beforeHome, beforePath := snapshotAccountToolTree(t, home), snapshotAccountToolTree(t, pathDir)

	_, err := runAccountToolCheck(t, home, "not-a-repository-tool")
	if err == nil {
		t.Fatal("unknown tool was accepted")
	}
	if !strings.Contains(err.Error(), "has no repository tool manifest") {
		t.Fatalf("error = %q, want missing manifest", err.Error())
	}
	if after := snapshotAccountToolTree(t, home); !reflect.DeepEqual(beforeHome, after) {
		t.Fatalf("home changed during check: before=%v after=%v", beforeHome, after)
	}
	if after := snapshotAccountToolTree(t, pathDir); !reflect.DeepEqual(beforePath, after) {
		t.Fatalf("PATH directory changed during check: before=%v after=%v", beforePath, after)
	}
}

func TestCheckAccountToolsRespectsCancellation(t *testing.T) {
	fixture := buildAccountToolFixture(t)
	home := t.TempDir()
	pathDir := t.TempDir()
	copyAccountToolFixture(t, fixture, accountToolFixturePath(pathDir, "git"))
	t.Setenv("PATH", pathDir)
	t.Setenv("ACCOUNT_TOOL_TEST_SLEEP_MS", "30000")

	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(150*time.Millisecond, cancel)
	defer timer.Stop()
	started := time.Now()
	var stdout bytes.Buffer
	err := checkAccountTools(ctx, home, []string{"git"}, &stdout)
	elapsed := time.Since(started)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("cancellation took %s, want immediate process termination", elapsed)
	}
}
