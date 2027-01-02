package build

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestOutputPathsAndPlatformFiltering(t *testing.T) {
	config := &BuildConfig{OutputPattern: "out/{{platform}}/app{{ext}}"}
	if got := ResolveOutputPath("/work", config, SupportedPlatforms[4]); got != filepath.Join("/work", "out/win-x64/app.exe") {
		t.Fatalf("unexpected output path %q", got)
	}
	b := NewBuilder("/work", nil)
	got := b.replacePlaceholders("{{platform}} {{goos}} {{goarch}} {{ext}} {{output}}", SupportedPlatforms[0], "/tmp/a")
	if got != "linux-x64 linux amd64  /tmp/a" {
		t.Fatalf("unexpected replacements %q", got)
	}
	filtered := filterPlatforms([]string{"WIN-X64", "missing", "linux-x64"})
	if len(filtered) != 2 || filtered[0].Name != "linux-x64" || filtered[1].Name != "win-x64" {
		t.Fatalf("unexpected platform filter: %+v", filtered)
	}
}

func TestBuilderBuildsGoAndCustomTargets(t *testing.T) {
	root := t.TempDir()
	goDir := filepath.Join(root, "goapp")
	if err := os.MkdirAll(goDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module example.com/test\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := []string{}
	b := NewBuilder(root, func(level string, fields map[string]interface{}) {
		logs = append(logs, level+":"+fields["msg"].(string))
	})
	result, err := b.BuildAll(context.Background(), "goapp", &BuildConfig{Type: "go", SourceDir: "goapp", OutputPattern: "bin/{{platform}}/app{{ext}}"}, []string{"linux-x64"})
	if err != nil || !result.AllSucceeded || len(result.Results) != 1 {
		t.Fatalf("go build failed: result=%+v err=%v", result, err)
	}
	binary, err := os.ReadFile(result.Results[0].OutputPath)
	if err != nil {
		t.Fatalf("built binary missing: %v", err)
	}
	if len(binary) == 0 || bytes.Contains(binary, []byte(filepath.ToSlash(goDir))) {
		t.Fatal("expected a Go binary without an embedded build directory")
	}
	custom := &BuildConfig{Type: "custom", SourceDir: "goapp", Args: []string{"sh", "-c", "printf custom > '{{output}}'"}, OutputPattern: "bin/{{platform}}/custom"}
	result, err = b.BuildAll(context.Background(), "custom", custom, []string{"linux-x64"})
	if err != nil || !result.AllSucceeded {
		t.Fatalf("custom build failed: result=%+v err=%v", result, err)
	}
	data, err := os.ReadFile(result.Results[0].OutputPath)
	if err != nil || string(data) != "custom" {
		t.Fatalf("unexpected custom output %q (%v)", data, err)
	}
	if len(logs) < 2 || !strings.Contains(logs[0], "build succeeded") {
		t.Fatalf("expected success logs: %v", logs)
	}
}

func TestGoServiceCarriesRuntimeHomeWithoutCheckout(t *testing.T) {
	root := newBuildContractFixtureRepo(t)
	repocontracttest.WriteRelativeFile(t, root, "go.mod", "module github.com/vrooli/vrooli\n\ngo 1.22\n")
	repocontracttest.WriteRelativeFile(t, root, "internal/buildinfo/home.go", "package buildinfo\nvar RuntimeHomeSnapshotBase64 string\n")
	repocontracttest.WriteRelativeFile(t, root, "main.go", `package main
import "github.com/vrooli/vrooli/internal/buildinfo"
func main(){ println(buildinfo.RuntimeHomeSnapshotBase64) }
`)
	flag, err := repocontract.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	_, pin, _ := strings.Cut(flag, "=")
	out := filepath.Join(root, "service")
	if err := NewBuilder(root, nil).buildGo(t.Context(), &BuildConfig{}, SupportedPlatforms[0], out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || pin == "" || !bytes.Contains(data, []byte(pin)) {
		t.Fatalf("missing runtime home in the release executable: %v", err)
	}
}

func TestBuilderRejectsUnsupportedAndInvalidConfigs(t *testing.T) {
	b := NewBuilder(t.TempDir(), func(string, map[string]interface{}) {})
	if _, err := b.BuildAll(context.Background(), "x", nil, nil); err == nil {
		t.Fatal("expected nil config error")
	}
	result, err := b.BuildAll(context.Background(), "x", &BuildConfig{Type: "unknown", SourceDir: "."}, []string{"linux-x64"})
	if err != nil || result.AllSucceeded || result.Results[0].Error == "" {
		t.Fatalf("expected unsupported type result: %+v %v", result, err)
	}
	if err := b.buildRust(context.Background(), &BuildConfig{}, SupportedPlatforms[0], filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("expected missing cargo output error")
	}
	if err := b.buildCustom(context.Background(), &BuildConfig{}, SupportedPlatforms[0], ""); err == nil {
		t.Fatal("expected custom command validation error")
	}
}

func newBuildContractFixtureRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	return root
}
