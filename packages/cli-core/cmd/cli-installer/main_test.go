package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestCLIInstallerInstallsBinaryManifestAndMetadata(t *testing.T) {
	moduleDir := filepath.Join(t.TempDir(), "demo's CLI")
	installDir := t.TempDir()
	manifestPath := filepath.Join(moduleDir, "resource.json")

	if err := os.MkdirAll(moduleDir, 0o755); err != nil {
		t.Fatalf("mkdir module: %v", err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module example.com/demo-cli\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "main.go"), []byte(`package main

import "fmt"

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func main() { fmt.Print(buildSourceRoot) }
`), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	if err := os.WriteFile(manifestPath, []byte("{\"name\":\"demo\"}\n"), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	cmd := exec.Command("go", "run", ".", "--module", moduleDir, "--manifest", manifestPath, "--install-dir", installDir, "--name", "demo-cli", "--quiet")
	cmd.Dir = "."
	// The demo module lives in a temporary directory that may sit inside an
	// unrelated git work tree (for example a home directory under version
	// control), where Go's VCS stamping fails. The installer stamps its own
	// build identity through ldflags, so VCS stamping is irrelevant here.
	cmd.Env = append(os.Environ(), "GOFLAGS=-buildvcs=false")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run cli-installer failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "installed CLI") || strings.Contains(string(output), "Add to PATH") {
		t.Fatalf("quiet install printed a success notice: %s", output)
	}

	binaryPath := filepath.Join(installDir, cliutil.InstalledExecutableName("demo-cli"))
	if _, err := os.Stat(binaryPath); err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	root, err := exec.Command(binaryPath).Output()
	if err != nil || string(root) != filepath.ToSlash(moduleDir) {
		t.Fatalf("linked root = %q, %v; want %q", root, err, moduleDir)
	}
	installedManifest := cliutil.InstalledManifestPath(binaryPath)
	data, err := os.ReadFile(installedManifest)
	if err != nil {
		t.Fatalf("read installed manifest: %v", err)
	}
	if string(data) != "{\"name\":\"demo\"}\n" {
		t.Fatalf("installed manifest = %q", string(data))
	}
	metaPath := cliutil.InstalledBuildMetadataPath(binaryPath)
	metaData, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("read build metadata: %v", err)
	}
	var meta struct {
		BinaryName string `json:"binary_name"`
		ModulePath string `json:"module_path"`
	}
	if err := json.Unmarshal(metaData, &meta); err != nil {
		t.Fatalf("unmarshal build metadata: %v", err)
	}
	if meta.BinaryName != "demo-cli" {
		t.Fatalf("binary_name = %q, want demo-cli", meta.BinaryName)
	}
	if meta.ModulePath == "" {
		t.Fatal("module_path should not be empty")
	}
	freshness, ok, err := cliutil.ReadFreshnessManifest(cliutil.FreshnessManifestPath(binaryPath))
	if err != nil {
		t.Fatalf("read freshness manifest: %v", err)
	}
	if sha, err := cliutil.ImageSHA256(binaryPath); err != nil || sha != freshness.ImageSHA256 {
		t.Fatalf("image digest = %q, want %q (%v)", freshness.ImageSHA256, sha, err)
	}
	if !ok || freshness.Digest == "" || len(freshness.Files) == 0 {
		t.Fatalf("freshness manifest = %+v, want populated manifest", freshness)
	}
}

func TestBuildFreshnessSpecUsesDeclaredContextAndInputs(t *testing.T) {
	modulePath := filepath.Join(t.TempDir(), "scenario", "cli")
	contextRoot := filepath.Join(filepath.Dir(modulePath))

	spec, err := buildFreshnessSpec(modulePath, contextRoot, []string{"cli/**", ".vrooli/service.json"}, "demo")
	if err != nil {
		t.Fatalf("buildFreshnessSpec: %v", err)
	}
	if spec.SourceRoot != modulePath {
		t.Fatalf("SourceRoot = %q, want %q", spec.SourceRoot, modulePath)
	}
	if spec.ContextRoot != contextRoot {
		t.Fatalf("ContextRoot = %q, want %q", spec.ContextRoot, contextRoot)
	}
	if len(spec.Inputs) != 2 {
		t.Fatalf("Inputs = %v", spec.Inputs)
	}
	if len(spec.SkipFiles) != 1 || spec.SkipFiles[0] != cliutil.InstalledExecutableName("demo") {
		t.Fatalf("SkipFiles = %v", spec.SkipFiles)
	}
}

func TestBuildFreshnessSpecCanonicalizesRelativePaths(t *testing.T) {
	root := t.TempDir()
	modulePath := filepath.Join(root, "scenario", "cli")
	contextRoot := filepath.Join(root, "scenario")

	if err := os.MkdirAll(modulePath, 0o755); err != nil {
		t.Fatalf("mkdir module path: %v", err)
	}

	originalWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(originalWD)
	})

	spec, err := buildFreshnessSpec(filepath.Join("scenario", "cli"), "scenario", []string{"cli/**"}, "demo")
	if err != nil {
		t.Fatalf("buildFreshnessSpec: %v", err)
	}
	if spec.SourceRoot != modulePath {
		t.Fatalf("SourceRoot = %q, want %q", spec.SourceRoot, modulePath)
	}
	if spec.ContextRoot != contextRoot {
		t.Fatalf("ContextRoot = %q, want %q", spec.ContextRoot, contextRoot)
	}
}

func TestLinkerAssignments(t *testing.T) {
	got, err := linkerAssignments(`main.path=C:\project dir\"literal"`, "main.input=a\tb", `main.other='a"b`)
	want := "-X 'main.path=C:\\project dir\\\"literal\"' -X 'main.input=a\tb' -X main.other='a\"b"
	if err != nil || got != want {
		t.Fatalf("flags = %q, %v; want %q", got, err, want)
	}
	if _, err := linkerAssignments(`main.path=both ' and " -X main.overwrite=value`); err == nil {
		t.Fatal("expected rejection for an unrepresentable assignment")
	}
}

func TestPublicationFailurePreservesWorkingFiles(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "é 雪.exe")
	if err := os.WriteFile(dst, []byte("previous"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := publishFile(filepath.Join(dir, "missing"), dst); err == nil {
		t.Fatal("published missing stage")
	}
	if err := writeSidecar(dst, func(f *os.File) error {
		if _, err := f.WriteString("partial"); err != nil {
			t.Fatal(err)
		}
		return os.ErrPermission
	}); err == nil {
		t.Fatal("published partial metadata")
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "previous" {
		t.Fatalf("lost previous generation: %q %v", b, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("staging leak: %v %v", files, err)
	}
}
