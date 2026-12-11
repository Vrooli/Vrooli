package main

import (
	"context"
	"errors"
	"strings"
	"time"
)

// logCommitAudit builds an AuditEntry from commit results and logs it asynchronously.
func (s *Server) logCommitAudit(repoDir string, req CommitRequest, result *CommitResponse, err error) {
	commitMessage := req.Message
	if result != nil && strings.TrimSpace(result.Message) != "" {
		commitMessage = result.Message
	}
	auditEntry := AuditEntry{
		Operation:     AuditOpCommit,
		RepoDir:       repoDir,
		CommitMessage: commitMessage,
		Success:       result != nil && result.Success,
	}
	if err != nil {
		code, message := commitAuditFailure(err)
		auditEntry.Error = message
		auditEntry.Metadata = map[string]interface{}{"error_code": code}
	} else if result != nil {
		code, message := commitAuditResult(result)
		auditEntry.Error = message
		if code != "" {
			auditEntry.Metadata = map[string]interface{}{"error_code": code}
		}
		if result.Success {
			auditEntry.CommitHash = result.Hash
		}
	}
	go func() {
		logCtx, logCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer logCancel()
		_ = s.audit.Log(logCtx, auditEntry)
	}()
}

func commitAuditResult(result *CommitResponse) (code, message string) {
	if result == nil || result.Success {
		return "", ""
	}
	if len(result.ValidationErrors) > 0 {
		return "commit_validation_failed", strings.Join(result.ValidationErrors, "; ")
	}
	if result.Precommit != nil {
		switch result.Precommit.Status {
		case "failed":
			return "precommit_failed", "Configured precommit check failed."
		case "timeout":
			return "precommit_timeout", "Configured precommit check timed out."
		case "incomplete":
			return "precommit_incomplete", "Configured precommit check did not produce a complete result."
		case "cancelled":
			return "precommit_cancelled", "Configured precommit check was cancelled."
		default:
			return "candidate_security_failed", "The staged candidate security check did not pass."
		}
	}
	return "commit_refused", "Commit was refused before a confirmed Git outcome."
}

func commitAuditFailure(err error) (code, message string) {
	switch {
	case errors.Is(err, ErrCommitTreeMismatch):
		return "commit_tree_mismatch", "Git committed a tree that differs from the reviewed candidate; inspect history before retrying."
	case errors.Is(err, ErrCommitOutcomeUnknown):
		return "commit_outcome_unknown", "Commit outcome is unknown; inspect repository history before retrying."
	case errors.Is(err, ErrCommitAttemptConflict):
		return "duplicate_commit_attempt_refused", "An attempt with this authorization already exists; inspect its status before retrying."
	case errors.Is(err, ErrCommitAttemptPersistence):
		return "commit_attempt_persistence_failed", "Could not durably record this attempt; this request did not start a new Git mutation."
	default:
		return "commit_preparation_failed", "Commit preparation failed before a confirmed Git outcome."
	}
}

// notifyCommitToSandbox fires a background notification to workspace-sandbox about committed files.
func (s *Server) notifyCommitToSandbox(repoDir string, stagedFiles []string, result *CommitResponse) {
	if result == nil || !result.Success || len(stagedFiles) == 0 {
		return
	}
	go func() {
		notifyCtx, notifyCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer notifyCancel()
		_ = s.sandbox.MarkCommitted(notifyCtx, repoDir, stagedFiles, result.Hash, result.Message)
	}()
}
