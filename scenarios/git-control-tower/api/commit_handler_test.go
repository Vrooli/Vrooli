package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCommitAuditFailureKeepsRawGitDiagnosticsOutOfAudit(t *testing.T) {
	secretLikeOutput := "fatal: helper output included credential=private-value"
	err := fmt.Errorf("%w: %v", ErrCommitOutcomeUnknown, errors.New(secretLikeOutput))
	code, message := commitAuditFailure(err)
	if code != "commit_outcome_unknown" {
		t.Fatalf("error code = %q", code)
	}
	if strings.Contains(message, secretLikeOutput) || strings.Contains(message, "private-value") {
		t.Fatalf("audit summary retained raw diagnostics: %q", message)
	}
}

func TestCommitAuditFailureClassifiesCommittedTreeMismatch(t *testing.T) {
	err := fmt.Errorf("%w: %w", ErrCommitOutcomeUnknown, ErrCommitTreeMismatch)
	code, message := commitAuditFailure(err)
	if code != "commit_tree_mismatch" || !strings.Contains(message, "differs from the reviewed candidate") {
		t.Fatalf("tree mismatch classification = %q, %q", code, message)
	}
}

func TestCommitAuditFailureClassifiesAttemptPersistenceBeforeMutation(t *testing.T) {
	err := fmt.Errorf("%w: sqlite detail", ErrCommitAttemptPersistence)
	code, message := commitAuditFailure(err)
	if code != "commit_attempt_persistence_failed" || !strings.Contains(message, "this request did not start a new Git mutation") {
		t.Fatalf("persistence failure classification = %q, %q", code, message)
	}
}

func TestCommitAuditFailureClassifiesDuplicateAttempt(t *testing.T) {
	code, message := commitAuditFailure(ErrCommitAttemptConflict)
	if code != "duplicate_commit_attempt_refused" || !strings.Contains(message, "inspect its status") {
		t.Fatalf("duplicate attempt classification = %q, %q", code, message)
	}
}

func TestCommitAuditResultClassifiesPrecommitWithoutPersistingOutput(t *testing.T) {
	result := &CommitResponse{
		Success: false,
		Error:   "precommit failed",
		Precommit: &PrecommitRunResult{
			Status: "failed", Stderr: "credential=private-value",
		},
	}
	code, message := commitAuditResult(result)
	if code != "precommit_failed" {
		t.Fatalf("error code = %q", code)
	}
	if strings.Contains(message, "private-value") || strings.Contains(message, "credential=") {
		t.Fatalf("audit summary retained hook output: %q", message)
	}
}
