package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// [REQ:GCT-OT-P0-005] Commit composition API

func TestCreateCommitRequiresConsumedIntentBeforeWriter(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	_, err := CreateCommit(authorizedHumanContextWithoutIntent(), CommitDeps{Git: fakeGit, RepoDir: "/fake/repo"}, CommitRequest{Message: "test"})
	if err == nil {
		t.Fatal("expected commit without a consumed intent to fail")
	}
	if fakeGit.AssertCalled("Commit") {
		t.Fatal("commit writer ran without a consumed intent")
	}
}

func TestCreateCommit_RequiresGitRunner(t *testing.T) {
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     nil,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "test"})
	if err == nil || err.Error() != "git runner is required" {
		t.Fatalf("expected 'git runner is required' error, got %v", err)
	}
}

func TestCreateCommit_RequiresRepoDir(t *testing.T) {
	fakeGit := NewFakeGitRunner()
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "",
	}, CommitRequest{Message: "test"})
	if err == nil || err.Error() != "repo dir is required" {
		t.Fatalf("expected 'repo dir is required' error, got %v", err)
	}
}

func TestCreateCommit_RequiresMessage(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected success=false for empty message")
	}
	if len(result.ValidationErrors) == 0 {
		t.Fatalf("expected validation error for empty message")
	}
}

func TestCreateCommit_AmendRequiresUpstream(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	fakeGit.Branch.Upstream = ""
	fakeGit.Branch.Ahead = 1
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "fix: adjust config", Amend: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected success=false when upstream missing")
	}
	if len(result.ValidationErrors) == 0 {
		t.Fatalf("expected validation error when upstream missing")
	}
}

func TestCreateCommit_AmendBlockedWhenPushed(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	fakeGit.Branch.Upstream = "origin/main"
	fakeGit.Branch.Ahead = 0
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "fix: adjust config", Amend: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected success=false when last commit is pushed")
	}
	if len(result.ValidationErrors) == 0 {
		t.Fatalf("expected validation error when last commit is pushed")
	}
}

func TestCreateCommit_AmendNoEditKeepsMessage(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	fakeGit.Branch.Upstream = "origin/main"
	fakeGit.Branch.Ahead = 1
	fakeGit.LastCommitMsg = "feat: previous message"
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "", Amend: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success=true, got error=%q", result.Error)
	}
	if result.Message != "feat: previous message" {
		t.Fatalf("expected previous message, got %q", result.Message)
	}
	if !result.Amended {
		t.Fatalf("expected Amended=true")
	}
}

func TestCreateCommit_AmendNoEditRefusesWhenMessageCannotBeResolved(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	fakeGit.Branch.Upstream = "origin/main"
	fakeGit.Branch.Ahead = 1
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{Git: fakeGit, RepoDir: "/fake/repo"}, CommitRequest{Amend: true})
	if err == nil {
		t.Fatal("expected a missing existing amend message to refuse before Git mutation")
	}
	if fakeGit.CallCount("Commit") != 0 {
		t.Fatalf("Git commit calls = %d, want none", fakeGit.CallCount("Commit"))
	}
}

func TestCreateCommit_WithFakeGit(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "feat: add new feature"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success=true, got error=%q", result.Error)
	}
	if result.Hash == "" {
		t.Fatalf("expected commit hash to be set")
	}
	if fakeGit.LastCommitMsg != "feat: add new feature" {
		t.Fatalf("expected message='feat: add new feature', got %q", fakeGit.LastCommitMsg)
	}
	if !fakeGit.AssertCalled("Commit") {
		t.Fatalf("expected Commit to be called")
	}
}

func TestCreateCommitRevalidatesBeforeMutation(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	called := false
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
		BeforeMutation: func(context.Context, string) (func(), error) {
			called = true
			return nil, ErrCommitCandidateStale
		},
	}, CommitRequest{IntentID: "intent-stale", Message: "fix: preserve candidate"})
	if !errors.Is(err, ErrCommitCandidateStale) {
		t.Fatalf("stale candidate error = %v", err)
	}
	if !called {
		t.Fatal("mutation revalidation was not called")
	}
	if fakeGit.CallCount("Commit") != 0 {
		t.Fatal("commit mutation ran after candidate revalidation failed")
	}
}

func TestCreateCommitReleasesMutationFenceAfterCommit(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	released := false
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
		BeforeMutation: func(context.Context, string) (func(), error) {
			return func() { released = true }, nil
		},
	}, CommitRequest{IntentID: "intent-release", Message: "fix: preserve candidate"})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("commit result = %#v, %v", result, err)
	}
	if !released {
		t.Fatal("mutation fence was not released after commit")
	}
}

func TestCreateCommitRunsSharedIndexReconciliationAfterCommit(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	reconciled := false
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
		AfterMutation: func(context.Context, string) error {
			reconciled = true
			return nil
		},
	}, CommitRequest{IntentID: "intent-reconcile", Message: "fix: preserve candidate"})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("commit result = %#v, %v", result, err)
	}
	if !reconciled {
		t.Fatal("shared-index reconciliation did not run after commit")
	}
}

func TestCreateCommitClassifiesSharedIndexReconciliationFailureAsUnknown(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:           fakeGit,
		RepoDir:       "/fake/repo",
		AfterMutation: func(context.Context, string) error { return errors.New("index changed") },
	}, CommitRequest{IntentID: "intent-reconcile-failure", Message: "fix: preserve candidate"})
	if !errors.Is(err, ErrCommitOutcomeUnknown) {
		t.Fatalf("reconciliation failure = %v, want outcome unknown", err)
	}
	if fakeGit.CallCount("Commit") != 1 {
		t.Fatal("expected reconciliation to run only after the commit mutation")
	}
}

func TestCreateCommit_NothingToCommit(t *testing.T) {
	fakeGit := NewFakeGitRunner() // No staged files
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "fix: something"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected success=false when nothing to commit")
	}
	if len(result.ValidationErrors) == 0 || result.ValidationErrors[0] != "nothing to commit: stage at least one file first" {
		t.Fatalf("expected a known no-staged-files refusal, got %#v", result)
	}
}

func TestCreateCommit_GitError(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	fakeGit.CommitError = fmt.Errorf("permission denied")
	_, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{Message: "test commit"})
	if !errors.Is(err, ErrCommitOutcomeUnknown) {
		t.Fatalf("commit error should remain outcome-unknown, got %v", err)
	}
}

// --- Conventional Commit Validation Tests ---

func TestValidateConventionalCommit_ValidFormats(t *testing.T) {
	validMessages := []string{
		"feat: add new feature",
		"fix: resolve null pointer",
		"docs: update readme",
		"feat(auth): add login endpoint",
		"fix(api): handle edge case",
		"refactor(core): simplify logic",
		"test(unit): add coverage",
		"chore: update dependencies",
		"feat!: breaking change",
		"feat(api)!: breaking change with scope",
		"ci: update workflow",
		"build: update toolchain",
		"perf: optimize query",
		"style: format code",
		"revert: undo previous commit",
	}
	for _, msg := range validMessages {
		errs := ValidateConventionalCommit(msg)
		if len(errs) > 0 {
			t.Errorf("expected %q to be valid, got errors: %v", msg, errs)
		}
	}
}

func TestValidateConventionalCommit_MultilineDescriptionAndTrailers(t *testing.T) {
	for _, message := range []string{
		"fix: preserve selected changes\n\nKeep unrelated staged files (including binaries).\n\nUnknown-Reference: keep-me",
		"feat(api)!: return exact sources\r\n\r\nDescription with arbitrary (parentheses): allowed.\r\n\r\nBREAKING CHANGE: new response",
	} {
		if errs := ValidateConventionalCommit(message); len(errs) != 0 {
			t.Errorf("multiline conventional message rejected: %v", errs)
		}
	}
	for _, message := range []string{"ordinary title\n\nfix: body is not the title", "unknown: title\n\nA valid-looking (body).", "fix: \n\nDescription"} {
		if errs := ValidateConventionalCommit(message); len(errs) == 0 {
			t.Errorf("invalid title accepted: %q", message)
		}
	}
}

func TestValidateConventionalCommit_InvalidFormats(t *testing.T) {
	invalidMessages := []string{
		"",                       // Empty
		"add feature",            // No type prefix
		"feat",                   // No description
		"feat:",                  // No description after colon
		"feat: ",                 // Only whitespace after colon
		"Feat: capitalized",      // Uppercase type
		"unknown: invalid type",  // Invalid type
		"feat(CAPS): scope caps", // Uppercase scope
	}
	for _, msg := range invalidMessages {
		errs := ValidateConventionalCommit(msg)
		if len(errs) == 0 {
			t.Errorf("expected %q to be invalid, got no errors", msg)
		}
	}
}

func TestCreateCommit_ConventionalValidation_Pass(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{
		Message:              "feat(api): add commit endpoint",
		ValidateConventional: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success=true, got validation_errors=%v error=%q",
			result.ValidationErrors, result.Error)
	}
}

func TestCreateCommit_ConventionalValidation_Fail(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{
		Message:              "add new feature", // Invalid format
		ValidateConventional: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success {
		t.Fatalf("expected success=false for invalid conventional commit")
	}
	if len(result.ValidationErrors) == 0 {
		t.Fatalf("expected validation errors")
	}
	// Should not have called git commit
	if fakeGit.AssertCalled("Commit") {
		t.Fatalf("expected Commit NOT to be called for invalid message")
	}
}

func TestCreateCommit_ConventionalValidation_Disabled(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{
		Message:              "any message format works",
		ValidateConventional: false, // Validation disabled
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success=true when validation disabled, got error=%q", result.Error)
	}
}

func TestCreateCommit_WithRealRepo(t *testing.T) {
	fakeGit := NewFakeGitRunner().AddStagedFile("test.txt")
	result, err := CreateCommit(authorizedHumanContext(), CommitDeps{
		Git:     fakeGit,
		RepoDir: "/fake/repo",
	}, CommitRequest{
		Message:              "feat: add test file",
		ValidateConventional: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected success=true, got error=%q validation_errors=%v",
			result.Error, result.ValidationErrors)
	}
	if result.Hash == "" {
		t.Fatalf("expected commit hash to be set")
	}
	if !fakeGit.AssertCalled("Commit") {
		t.Fatalf("expected fake commit operation")
	}
}
