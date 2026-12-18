package handlers

import (
	"strings"
	"testing"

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

func TestRepositoryTestSummaryDoesNotExposeOutput(t *testing.T) {
	const sentinel = "LM22_FIXTURE_PRIVATE_SOURCE_SENTINEL"
	summary := repositoryTestSummary(`{"Action":"pass","Package":"fixture","Test":"TestKnownGood"}`+"\n"+sentinel, sentinel, 0)
	if strings.Contains(summary, sentinel) || !strings.Contains(summary, "tests=1") {
		t.Fatalf("unsafe or incomplete summary: %q", summary)
	}
}
