package main

import (
	"context"
	"strings"
	"testing"

	"git-control-tower/internal/pushsafety"
)

func TestSafetyEnvironmentIgnoresInheritedRepositoryAndIndex(t *testing.T) {
	env := safetyGitEnvironment([]string{
		"PATH=/usr/bin",
		"HOME=/tmp/operator-home",
		"GIT_DIR=/tmp/unrelated.git",
		"GIT_WORK_TREE=/tmp/unrelated-worktree",
		"GIT_INDEX_FILE=/tmp/do-not-touch",
		"GIT_CONFIG_COUNT=1",
		"GIT_SSH_COMMAND=ssh -F /tmp/ssh-config",
		"GIT_ASKPASS=/tmp/askpass",
		"GIT_USERNAME=operator",
		"GIT_PASSWORD=secret",
	})
	values := make(map[string][]string, len(env))
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = append(values[key], value)
		}
	}
	for _, key := range []string{"PATH", "HOME", "GIT_SSH_COMMAND", "GIT_ASKPASS", "GIT_USERNAME", "GIT_PASSWORD"} {
		if len(values[key]) == 0 {
			t.Fatalf("required environment key %s was removed", key)
		}
	}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG_COUNT"} {
		if len(values[key]) != 0 {
			t.Fatalf("inherited repository override %s was retained", key)
		}
	}
	for key, want := range map[string]string{
		"GIT_NO_REPLACE_OBJECTS": "1",
		"GIT_LITERAL_PATHSPECS":  "1",
		"GIT_TERMINAL_PROMPT":    "0",
	} {
		if got := values[key]; len(got) == 0 || got[len(got)-1] != want {
			t.Fatalf("%s = %v, want trailing value %q", key, got, want)
		}
	}
}

func TestPushTransfersOnlyInspectedCommitToExplicitDestination(t *testing.T) {
	ctx := context.Background()
	inspected := strings.Repeat("1", 40)
	concurrentHead := strings.Repeat("2", 40)
	runner := NewFakeGitRunner()
	runner.Branch.OID = concurrentHead
	if err := runner.Push(ctx, "/fake/source", "origin", "different-destination", inspected, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := runner.RemoteBranches["origin/different-destination"].OID; got != inspected {
		t.Fatalf("remote received %q, want the inspected commit %q", got, inspected)
	}
	if runner.Branch.OID != concurrentHead {
		t.Fatal("push moved the source branch backwards")
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Method != "Push" || len(runner.Calls[0].Args) < 4 || runner.Calls[0].Args[3] != inspected {
		t.Fatalf("push did not receive the inspected source object: %+v", runner.Calls)
	}
}

func TestRecoveryHTTPUsesFakeRepositoryAndIsolatedArtifacts(t *testing.T) {
	report := pushsafety.Report{
		Complete: true, State: "blocked", CanPrepare: true,
		Head: strings.Repeat("1", 40), Base: strings.Repeat("2", 40),
		Remote: "origin", Branch: "main", Fingerprint: strings.Repeat("a", 64),
		Limit: pushsafety.GitHubLimitBytes,
		Files: []pushsafety.File{{Blocked: true, Bytes: pushsafety.GitHubLimitBytes + 1, OID: strings.Repeat("3", 40), Paths: []string{"large.bin"}}},
	}
	exerciseRecoveryHTTP(t, t.TempDir(), report)
}
