package handlers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/repositorytest"
	"workspace-sandbox/internal/types"
)

func TestRepositorySuiteClassifiesObjectiveTestOutcomes(t *testing.T) {
	cases := []struct {
		name   string
		code   int
		output string
		want   repositorytest.Outcome
	}{
		{name: "fixture pass", code: 0, output: `{"Action":"pass","Package":"fixture","Test":"TestKnownGood"}`, want: repositorytest.Passed},
		{name: "fixture assertion failure", code: 1, output: `{"Action":"fail","Package":"fixture","Test":"TestKnownGood"}`, want: repositorytest.Failed},
		{name: "compile failure is objective failure", code: 1, output: `{"Action":"fail","Package":"fixture"}`, want: repositorytest.Failed},
		{name: "no tests is unknown infrastructure", code: 0, output: "", want: repositorytest.InfrastructureFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyRepositoryTest(tc.code, tc.output); got != tc.want {
				t.Fatalf("classify=%s want %s", got, tc.want)
			}
		})
	}
}

func TestInterruptedCleanupSelectsOnlyRecordedOperation(t *testing.T) {
	sandboxes := []*types.Sandbox{
		{Owner: "lm22-repository-test/interrupted-op"},
		{Owner: "lm22-repository-test/live-foreign-op"},
		{Owner: "other-owner/interrupted-op"},
	}
	selected := interruptedSandboxes(sandboxes, []string{"interrupted-op"})
	if len(selected) != 1 || selected[0].Owner != "lm22-repository-test/interrupted-op" {
		t.Fatalf("selected cleanup targets=%v", selected)
	}
}

// TestObjectiveSuiteExecRequestKeepsHardProcessBudgetAndBoundsGoConcurrency
// pins the owner contract: the protected suite launch keeps its hard
// RLIMIT_NPROC budget and bounds Go's internal build/test parallelism at the
// executor so fork/exec workers stay within that budget under contention.
// The pin remains launch policy, not a silent change to the suite descriptor.
func TestObjectiveSuiteExecRequestKeepsHardProcessBudgetAndBoundsGoConcurrency(t *testing.T) {
	req := repositorytest.Request{TimeoutSeconds: 75}
	suite := repositorytest.PinnedSuite()
	for _, entry := range suite.Env {
		if strings.HasPrefix(entry, "GOMAXPROCS=") {
			t.Fatalf("pinned suite descriptor unexpectedly changed: %v", suite.Env)
		}
	}
	execution := objectiveSuiteExecRequest(suite, req)
	if execution.MaxProcesses != 128 {
		t.Fatalf("objective suite process limit = %d, want hard budget 128", execution.MaxProcesses)
	}
	if execution.Env["GOMAXPROCS"] != "2" {
		t.Fatalf("objective suite GOMAXPROCS = %q, want 2", execution.Env["GOMAXPROCS"])
	}
	if execution.ExecutionMode != "protected" || execution.IsolationLevel != "full" ||
		execution.AllowNetwork == nil || *execution.AllowNetwork || !execution.DisableHostHome ||
		execution.WorkingDir != driver.NamespaceWorkspacePath || execution.TimeoutSec != 75 {
		t.Fatalf("objective suite launch weakened protection: %+v", execution)
	}
	if execution.Command != suite.Command || len(execution.Args) != len(suite.Args) ||
		execution.Env["GOPROXY"] != "off" || execution.Env["GOWORK"] != "off" ||
		execution.Env["GOFLAGS"] != "-mod=readonly" {
		t.Fatalf("objective suite launch changed pinned suite: %+v", execution)
	}
}

func TestPrepareObjectiveScratchNeverFollowsOrReusesSourcePaths(t *testing.T) {
	root := t.TempDir()
	if err := prepareObjectiveScratch(root, objectiveSuiteScratchPaths); err != nil {
		t.Fatalf("prepare clean scratch: %v", err)
	}
	for _, path := range objectiveSuiteScratchPaths {
		info, err := os.Lstat(filepath.Join(root, path))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("scratch %s not created safely: %+v, %v", path, info, err)
		}
		if err := os.Remove(filepath.Join(root, path)); err != nil {
			t.Fatal(err)
		}
	}
	external := t.TempDir()
	sentinel := filepath.Join(external, "owner-data.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, objectiveSuiteScratchPaths[0])
	if err := os.Symlink(external, link); err != nil {
		t.Fatal(err)
	}
	if err := prepareObjectiveScratch(root, objectiveSuiteScratchPaths); err == nil {
		t.Fatal("prepareObjectiveScratch accepted pre-existing symlink path")
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Fatalf("symlink target data changed: %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(root, objectiveSuiteScratchPaths[1])); !os.IsNotExist(err) {
		t.Fatalf("failed preparation partially created scratch path: %v", err)
	}
}

func TestRepositoryTestSummaryDoesNotExposeOutput(t *testing.T) {
	const sentinel = "LM22_FIXTURE_PRIVATE_SOURCE_SENTINEL"
	summary := repositoryTestSummary(`{"Action":"pass","Package":"fixture","Test":"TestKnownGood"}`+"\n"+sentinel, sentinel, 0)
	if strings.Contains(summary, sentinel) || !strings.Contains(summary, "tests=1") {
		t.Fatalf("unsafe or incomplete summary: %q", summary)
	}
}
