package sourcebuild

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveProtectedBuilderRealLocalScenario is an opt-in proof that the final
// production sourcebuild -> Workspace Sandbox -> protected bwrap route produces
// a real, validated desktop-component stage from a small buildable local Vrooli
// repository.
//
// It uses VROOLI_SOURCEBUILD_LIVE_SERVICE_URL when set for an already-running
// compatible service. Otherwise, with VROOLI_SOURCEBUILD_LIVE_ISOLATED=1, it
// builds and starts a fresh Workspace Sandbox production API with isolated
// state on an ephemeral loopback port and cleans it up. A provisioned trusted
// builder root must be available through DEPLOYMENT_MANAGER_SOURCE_BUILDER_ROOT
// or the managed Vrooli runtime home.
func TestLiveProtectedBuilderRealLocalScenario(t *testing.T) {
	url := strings.TrimSpace(os.Getenv("VROOLI_SOURCEBUILD_LIVE_SERVICE_URL"))
	if url == "" && strings.TrimSpace(os.Getenv("VROOLI_SOURCEBUILD_LIVE_ISOLATED")) == "1" {
		url = startIsolatedWorkspaceSandbox(t)
	}
	if url == "" {
		t.Skip("set VROOLI_SOURCEBUILD_LIVE_SERVICE_URL or VROOLI_SOURCEBUILD_LIVE_ISOLATED=1 to run the live protected builder probe")
	}
	root := t.TempDir()
	repo := makeBuildableLiveRepo(t, root)
	svc := NewService(Config{
		StateDir:     t.TempDir(),
		LocalRoots:   []string{root},
		Isolation:    &WorkspaceSandboxIsolation{BaseURL: url},
		Authorize:    func(context.Context, Request) error { return nil },
		BuildTimeout: 2 * time.Minute,
	})
	req := Request{Scenario: "tiny", Version: "1.0.0", Repository: repo, Target: TargetPackage}
	inspect, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	for _, requirement := range inspect.Requirements {
		if (requirement.ID == RequirementBuilderToolchain || requirement.ID == RequirementWorkspaceSandbox) && !requirement.Satisfied {
			t.Fatalf("%s not satisfied: %+v", requirement.ID, requirement)
		}
		if requirement.ID == RequirementBuilderToolchain {
			t.Logf("builder toolchain: %s", requirement.Detail)
		}
	}
	req.ExecutionReviewSHA256 = inspect.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	if err != nil {
		t.Fatalf("Build: %v (prereqs=%v)", err, PrerequisitesOf(err))
	}
	if receipt.Status != StatusStagedNeedsReleaseSigning || receipt.Artifact.Signed {
		t.Fatalf("receipt = %+v", receipt)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil {
		t.Fatalf("OpenStage: %v", err)
	}
	archiveDigest, err := hashRegularFile(stage.ArchivePath)
	if err != nil || archiveDigest != receipt.Artifact.SHA256 || len(receipt.ExecutionReviewSHA256) != 64 || receipt.Repository.Commit == "" {
		t.Fatalf("artifact identity mismatch: digest=%s receipt=%+v err=%v", archiveDigest, receipt, err)
	}
	t.Logf("live protected build succeeded: artifact=%s commit=%s review=%s entry=%s", receipt.Artifact.SHA256, receipt.Repository.Commit, receipt.ExecutionReviewSHA256, stage.EntryPath)
}

// makeBuildableLiveRepo writes a tiny real Vrooli repository fixture. It needs
// the repository contract markers because the provisioned CLI's startup
// recovery validates the active repository before packaging.
func makeBuildableLiveRepo(t *testing.T, root string) string {
	t.Helper()
	repo := filepath.Join(root, "fixture-repo")
	manifest := `{"version":"1.0.0","service":{"name":"tiny","version":"1.0.0","license":"MIT"},"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"]}}}}`
	writeTestFile(t, filepath.Join(repo, "scenarios", "tiny", ".vrooli", "service.json"), manifest)
	for _, dir := range []string{"templates", "resources", "packages", "cmd", "internal"} {
		writeTestFile(t, filepath.Join(repo, dir, ".keep"), "keep\n")
	}
	contractPath := filepath.Join("..", "..", "..", "..", ".vrooli", "repo-contract.json")
	contract, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read repository contract fixture %s: %v", contractPath, err)
	}
	writeTestFile(t, filepath.Join(repo, ".vrooli", "repo-contract.json"), string(contract))
	writeTestFile(t, filepath.Join(repo, "go.mod"), "module github.com/vrooli/vrooli\n\ngo 1.21\n")
	writeTestFile(t, filepath.Join(repo, "scenarios", "tiny", "api", "go.mod"), "module tiny-api\n\ngo 1.21\n")
	writeTestFile(t, filepath.Join(repo, "scenarios", "tiny", "api", "main.go"), "package main\nimport \"fmt\"\nfunc main(){fmt.Println(\"tiny\")}\n")
	gitCmd(t, repo, "init", "-q")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "tiny fixture")
	return repo
}
