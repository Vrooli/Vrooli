package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type candidateScannerStub struct {
	result CandidateSecurityResult
	err    error
	files  map[string][]byte
	onScan func()
}

func (s *candidateScannerStub) Scan(_ context.Context, files map[string][]byte) (CandidateSecurityResult, error) {
	s.files = files
	if s.onScan != nil {
		s.onScan()
	}
	return s.result, s.err
}

func TestScanStagedCandidateDetectsIndexBytesAgainstCleanWorktree(t *testing.T) {
	const secret = "staged-only-secret-value"
	git := NewFakeGitRunner().AddStagedFile("config/candidate.env")
	git.Staged["config/candidate.env"] = "TOKEN=" + secret + "\n"
	git.Unstaged["config/candidate.env"] = "TOKEN=safe-working-tree-value\n"
	scanner := &candidateScannerStub{result: CandidateSecurityResult{
		Complete: true,
		Findings: []CandidateSecurityFinding{{
			RuleID: "gitleaks.generic-api-key", Severity: "error", FilePath: "config/candidate.env:1",
			Description: "matched value is redacted",
		}},
	}}
	result := scanStagedCandidate(context.Background(), git, "/repo", scanner)
	if result.Status != "failed" || !strings.Contains(result.Stdout, "config/candidate.env:1") {
		t.Fatalf("scan result = %+v", result)
	}
	if strings.Contains(result.Stdout, secret) || string(scanner.files["config/candidate.env"]) != "TOKEN="+secret+"\n" {
		t.Fatalf("candidate bytes or redaction incorrect: result=%+v files=%q", result, scanner.files["config/candidate.env"])
	}
}

func TestScanStagedCandidateIgnoresSecretOnlyInWorkingTree(t *testing.T) {
	const secret = "working-tree-only-secret"
	git := NewFakeGitRunner().AddStagedFile("config/candidate.env")
	git.Staged["config/candidate.env"] = "TOKEN=clean-index-value\n"
	git.Unstaged["config/candidate.env"] = "TOKEN=" + secret + "\n"
	scanner := &candidateScannerStub{result: CandidateSecurityResult{Complete: true}}
	result := scanStagedCandidate(context.Background(), git, "/repo", scanner)
	if result.Status != "passed" {
		t.Fatalf("clean staged candidate result = %+v", result)
	}
	if string(scanner.files["config/candidate.env"]) != "TOKEN=clean-index-value\n" {
		t.Fatalf("scanner received working-tree content: %q", scanner.files["config/candidate.env"])
	}
	if strings.Contains(result.Stdout+result.Stderr, secret) {
		t.Fatal("working-tree-only secret leaked into result")
	}
}

func TestScanStagedCandidateRejectsIndexChangeDuringSecurityScan(t *testing.T) {
	git := NewFakeGitRunner().AddStagedFile("config/candidate.env")
	scanner := &candidateScannerStub{result: CandidateSecurityResult{Complete: true}}
	scanner.onScan = func() { git.Staged["config/candidate.env"] = "changed while scanning" }
	result := scanStagedCandidate(context.Background(), git, "/repo", scanner)
	if result.Status != "incomplete" || !strings.Contains(result.Summary, "changed while security scanning") {
		t.Fatalf("mutated candidate result = %+v", result)
	}
}

func TestScanStagedCandidateUnavailableIsIncomplete(t *testing.T) {
	git := NewFakeGitRunner().AddStagedFile("file.txt")
	git.Staged["file.txt"] = "candidate"
	for name, scanner := range map[string]CandidateSecurityScanner{
		"missing":    nil,
		"rpc error":  &candidateScannerStub{err: errors.New("scanner diagnostic may contain candidate bytes")},
		"incomplete": &candidateScannerStub{result: CandidateSecurityResult{FailureCode: "scanner_unavailable"}},
	} {
		t.Run(name, func(t *testing.T) {
			result := scanStagedCandidate(context.Background(), git, "/repo", scanner)
			if result.Status != "incomplete" || result.ExitCode == 0 {
				t.Fatalf("unavailable scanner result = %+v", result)
			}
			if strings.Contains(result.Stdout+result.Stderr+result.Summary, "candidate bytes") {
				t.Fatalf("scanner diagnostic leaked: %+v", result)
			}
		})
	}
	git.StagedCandidateError = errors.New("index read failed")
	result := scanStagedCandidate(context.Background(), git, "/repo", &candidateScannerStub{result: CandidateSecurityResult{Complete: true}})
	if result.Status != "incomplete" {
		t.Fatalf("index read error result = %+v", result)
	}
}

func TestCreateCommitSkipPrecommitCannotBypassCandidateSecurity(t *testing.T) {
	git := NewFakeGitRunner().AddStagedFile("file.txt")
	git.Staged["file.txt"] = "candidate"
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git: git, RepoDir: "/repo",
		CandidateSecurity: &candidateScannerStub{result: CandidateSecurityResult{FailureCode: "scanner_unavailable"}},
	}, CommitRequest{Message: "fix: secure candidate", SkipPrecommitOnce: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Success || result.Precommit == nil || result.Precommit.Status != "incomplete" {
		t.Fatalf("candidate security was bypassed: %+v", result)
	}
	if git.AssertCalled("Commit") {
		t.Fatal("commit writer ran despite incomplete candidate security coverage")
	}
}

func TestCommitGatesRequireCandidateSecurityAndWorkspaceHealthIndependently(t *testing.T) {
	t.Run("complete benign security does not cover failed workspace health", func(t *testing.T) {
		runner := fakeCommandRunner{stdout: "workspace health failed", exitCode: 2}
		precommit := newTestPrecommitServiceWithRunner(t, runner)
		repo := t.TempDir()
		if _, err := precommit.Save(authorizedHumanContext(), repo, PrecommitConfig{
			Enabled: true, Command: "workspace-health", RunBeforeCommit: true,
		}); err != nil {
			t.Fatal(err)
		}
		git := NewFakeGitRunner().AddStagedFile("file.txt")
		git.Staged["file.txt"] = "candidate"
		result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
			Git: git, RepoDir: repo, Precommit: precommit,
			CandidateSecurity: &candidateScannerStub{result: CandidateSecurityResult{Complete: true}},
		}, CommitRequest{Message: "fix: validate both gates"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Success || result.Precommit == nil || result.Precommit.Status != "failed" {
			t.Fatalf("workspace health failure was hidden by benign candidate security: %+v", result)
		}
		if git.AssertCalled("Commit") {
			t.Fatal("commit writer ran after workspace health failed")
		}
	})

	t.Run("workspace health success does not cover incomplete candidate security", func(t *testing.T) {
		runner := &countingCandidateRunner{}
		precommit := newTestPrecommitServiceWithRunner(t, runner)
		repo := t.TempDir()
		if _, err := precommit.Save(authorizedHumanContext(), repo, PrecommitConfig{
			Enabled: true, Command: "workspace-health", RunBeforeCommit: true,
		}); err != nil {
			t.Fatal(err)
		}
		git := NewFakeGitRunner().AddStagedFile("file.txt")
		git.Staged["file.txt"] = "candidate"
		result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
			Git: git, RepoDir: repo, Precommit: precommit,
			CandidateSecurity: &candidateScannerStub{result: CandidateSecurityResult{FailureCode: "scanner_unavailable"}},
		}, CommitRequest{Message: "fix: validate both gates"})
		if err != nil {
			t.Fatal(err)
		}
		if result.Success || result.Precommit == nil || result.Precommit.Status != "incomplete" {
			t.Fatalf("workspace health success substituted for candidate security coverage: %+v", result)
		}
		if runner.runs.Load() != 0 {
			t.Fatal("workspace health ran after candidate-security coverage was already incomplete")
		}
		if git.AssertCalled("Commit") {
			t.Fatal("commit writer ran without candidate-security coverage")
		}
	})
}
