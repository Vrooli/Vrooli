package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

func gitFixture(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = root
	command.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func writeSource(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A build compiles the snapshot, not the live checkout. An agent editing the
// shared worktree mid-build cannot change what the artifact contains, so the
// artifact and its fingerprint always describe one moment.
func TestBuildFromSnapshotIgnoresConcurrentEdits(t *testing.T) {
	root := t.TempDir()
	gitFixture(t, root, "init", "--quiet", "--initial-branch=main")
	writeSource(t, root, "go.mod", "module example.invalid/fixture\n\ngo 1.25\n")
	writeSource(t, root, "internal/main.go", "package internal\n\nconst Value = 1\n")
	gitFixture(t, root, "add", "-A")
	gitFixture(t, root, "commit", "--quiet", "-m", "fixture")

	var compiled string
	var compiledFingerprint string
	err := buildFromSnapshot(context.Background(), root, []string{"internal", "go.mod"}, func(buildRoot string) error {
		data, err := os.ReadFile(filepath.Join(buildRoot, "internal", "main.go"))
		if err != nil {
			return err
		}
		compiled = string(data)
		compiledFingerprint, err = buildinfo.ComputeSourceFingerprintForPaths(buildRoot, "internal", "go.mod")
		if err != nil {
			return err
		}
		// A concurrent agent edits the shared checkout while the build runs.
		return os.WriteFile(filepath.Join(root, "internal", "main.go"), []byte("package internal\n\nconst Value = 2\n"), 0o644)
	})
	if err != nil {
		t.Fatalf("build from snapshot: %v", err)
	}
	if !strings.Contains(compiled, "Value = 1") {
		t.Fatalf("the build saw a concurrent edit instead of the snapshot: %q", compiled)
	}
	if compiledFingerprint == "" {
		t.Fatal("the build has no fingerprint")
	}

	// The live checkout has moved on, so the artifact is stale relative to it,
	// but the artifact itself is coherent.
	liveFingerprint, err := buildinfo.ComputeSourceFingerprintForPaths(root, "internal", "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if liveFingerprint == compiledFingerprint {
		t.Fatal("the checkout fingerprint did not move after a real edit")
	}
}

// Compile independent commands with a shared dependency. A pattern that Go
// doesn't match silently drops linker flags, so inspect the actual results.
func TestRootModuleCommandStamps(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeSource(t, root, "go.mod", "module github.com/vrooli/vrooli\n\ngo 1.23\n")
	writeSource(t, root, "cmd/vrooli-policy-runner/go.mod", "module example.test/runner\n\ngo 1.23\n")
	writeSource(t, root, "internal/buildinfo/stamp.go", `package buildinfo
var GitCommit, BuildTime, Fingerprint, RuntimeHomeSnapshotBase64 string
`)
	writeSource(t, root, "packages/sample/assets.go", `package sample
import _ "embed"
//go:embed data.txt
var Data string
`)
	writeSource(t, root, "packages/sample/data.txt", "fixture")
	commands := []string{"vrooli-api", "vrooli-atomic-install", "vrooli-watchdog", "vrooli-agent-launcher", "vrooli-gocacheprog"}
	for _, command := range commands {
		writeSource(t, root, "cmd/"+command+"/main.go", `package main
import (
	"fmt"
	"github.com/vrooli/vrooli/internal/buildinfo"
)
var buildVersion string
func main() {
	fmt.Print(buildinfo.GitCommit, " ", buildinfo.BuildTime, " ", buildinfo.Fingerprint, " ",buildinfo.RuntimeHomeSnapshotBase64, " ", buildVersion)
}
`)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOENV", "off")
	stage := filepath.Join(t.TempDir(), "output with spaces")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	env, err := freezeGoBuildEnvironment(t.Context(), root, stage)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := localCLIBuildFlags(root)
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := buildRootModuleCommands(root, stage, env, flags, "commit", "time", &output, &output); err != nil {
		t.Fatalf("%v\n%s", err, output.String())
	}
	authority, err := buildinfo.RuntimeHomeBuildFlag(root)
	if err != nil {
		t.Fatal(err)
	}
	_, home, ok := strings.Cut(authority, "=")
	if !ok {
		t.Fatal("missing runtime-home authority")
	}
	for _, command := range commands {
		fingerprint, err := buildinfo.ComputeSourceFingerprintForPaths(root, buildinfo.FingerprintTargetsForExecutable(command)...)
		if err != nil {
			t.Fatal(err)
		}
		want := "commit time " + fingerprint + " " + home + " "
		if command == "vrooli-watchdog" {
			want += buildinfo.ManagedWatchdogVersion(fingerprint)
		}
		got, err := exec.CommandContext(t.Context(), filepath.Join(stage, command)).CombinedOutput()
		if err != nil {
			t.Fatalf("execute %s: %v", command, err)
		}
		if string(got) != want {
			t.Errorf("%s has incorrect build stamps: %.100s, want %.100s", command, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		writeSource(t, root, "cmd/vrooli-api/main.go", "package library\n")
		err := buildRootModuleCommands(root, t.TempDir(), env, flags, "commit", "time", &output, &output)
		if err == nil || !strings.Contains(err.Error(), "missing command output for vrooli-api") {
			t.Fatalf("batch with an omitted executable returned %v, output %s", err, output.String())
		}
	}
}

func TestBuildCohortCapturesInstallerTrustInputs(t *testing.T) {
	root := t.TempDir()
	writeSource(t, root, "install/trust.go", "package installtrust\nimport _ \"embed\"\n//go:embed vrooli-release.pub\nvar key string\n")
	writeSource(t, root, "install/vrooli-release.pub", "test public key")
	err := buildFromSnapshot(t.Context(), root, buildCohortSourcePaths, func(snapshot string) error {
		for _, name := range []string{"trust.go", "vrooli-release.pub"} {
			if _, err := os.Stat(filepath.Join(snapshot, "install", name)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
