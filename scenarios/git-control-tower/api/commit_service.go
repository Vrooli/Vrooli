package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
)

// ErrCommitOutcomeUnknown marks a Git commit invocation whose durable outcome
// cannot be proven from its return value. Callers must reconcile repository
// history before retrying or releasing a reserved queue selection.
var (
	ErrCommitOutcomeUnknown = errors.New("commit outcome is unknown")
	ErrCommitTreeMismatch   = errors.New("committed tree differs from frozen candidate")
	ErrCommitCandidateStale = errors.New("repository changed while candidate checks ran")
)

// CommitDeps contains dependencies for commit operations.
type CommitDeps struct {
	Git               GitRunner
	RepoDir           string
	Precommit         *PrecommitService
	CandidateSecurity CandidateSecurityScanner
	Checks            CommitCheckRecorder
	Attempts          CommitAttemptRecorder
	QueueSubject      *CommitQueueSubject
	BeforeMutation    func(context.Context, string) (func(), error)
	AfterMutation     func(context.Context, string) error
}

func commitValidationFailure(errors []string) *CommitResponse {
	return &CommitResponse{
		Success:          false,
		ValidationErrors: errors,
		Timestamp:        time.Now().UTC(),
	}
}

func validateAmendSafety(ctx context.Context, deps CommitDeps, repoDir string) *CommitResponse {
	status, err := GetRepoStatus(ctx, RepoStatusDeps{
		Git:     deps.Git,
		RepoDir: repoDir,
	})
	if err != nil {
		return nil // caller should return the error via a different path
	}
	if strings.TrimSpace(status.Branch.Upstream) == "" {
		return commitValidationFailure([]string{"upstream not configured; set upstream before amending"})
	}
	if status.Branch.Ahead <= 0 {
		return commitValidationFailure([]string{"last commit already on upstream; amend is blocked"})
	}
	return nil
}

func resolveCommitMessage(ctx context.Context, deps CommitDeps, repoDir string, message string, noEdit bool) (string, error) {
	if !noEdit {
		return message, nil
	}
	lastMessage, err := deps.Git.LastCommitMessage(ctx, repoDir)
	if err != nil {
		return "", fmt.Errorf("resolve existing message for amend: %w", err)
	}
	lastMessage = strings.TrimSpace(lastMessage)
	if lastMessage == "" {
		return "", errors.New("existing commit message is unavailable for amend")
	}
	return lastMessage, nil
}

// validateCommitRequest validates the commit message and amend safety.
func validateCommitRequest(ctx context.Context, deps CommitDeps, repoDir string, req CommitRequest, message string) *CommitResponse {
	if message == "" && !req.Amend {
		return commitValidationFailure([]string{"commit message is required"})
	}
	if req.Amend {
		if resp := validateAmendSafety(ctx, deps, repoDir); resp != nil {
			return resp
		}
	}
	if req.ValidateConventional && message != "" {
		if errs := ValidateConventionalCommit(message); len(errs) > 0 {
			return commitValidationFailure(errs)
		}
	}
	return nil
}

// CreateCommit creates a new git commit with the given message.
// [REQ:GCT-OT-P0-005] Commit composition API
func CreateCommit(ctx context.Context, deps CommitDeps, req CommitRequest) (*CommitResponse, error) {
	if err := requireHumanMutation(ctx, "create commit"); err != nil {
		return nil, err
	}
	return createAuthorizedCommit(ctx, deps, req)
}

// createAuthorizedCommit runs validation, the configured pre-commit check and
// git commit. Callers must already hold a consumed human intent for their own
// operation; CreateCommit and proposal apply each check theirs.
func createAuthorizedCommit(ctx context.Context, deps CommitDeps, req CommitRequest) (*CommitResponse, error) {
	repoDir, err := validateGitRepoDeps(deps.Git, deps.RepoDir)
	if err != nil {
		return nil, err
	}

	message := strings.TrimSpace(req.Message)
	noEdit := req.Amend && message == ""
	message, err = resolveCommitMessage(ctx, deps, repoDir, message, noEdit)
	if err != nil {
		return nil, err
	}
	if resp := validateCommitRequest(ctx, deps, repoDir, req, message); resp != nil {
		return resp, nil
	}
	if !req.Amend {
		staged, err := deps.Git.ListStagedFiles(ctx, repoDir)
		if err != nil {
			return nil, fmt.Errorf("inspect staged files before commit: %w", err)
		}
		if len(staged) == 0 {
			return commitValidationFailure([]string{"nothing to commit: stage at least one file first"}), nil
		}
	}
	candidateSecurityTree := ""
	if deps.CandidateSecurity != nil {
		// scanStagedCandidate returns a tree receipt only after verifying the
		// index did not change while the security provider inspected its bytes.
		check := scanStagedCandidate(ctx, deps.Git, repoDir, deps.CandidateSecurity)
		if check.Status != "passed" {
			return &CommitResponse{Success: false, Error: "candidate security check did not pass", Precommit: &check, Timestamp: time.Now().UTC()}, nil
		}
		candidateSecurityTree = check.receiptTree
	}
	var passedPrecommit *PrecommitRunResult
	if deps.Precommit != nil && !req.SkipPrecommitOnce {
		result, err := deps.Precommit.AwaitCandidateCheck(ctx, repoDir, deps.Git)
		if err != nil {
			return nil, err
		}
		if result.Status != "" && result.Status != "passed" {
			return &CommitResponse{
				Success:   false,
				Error:     "precommit failed",
				Precommit: &result,
				Timestamp: time.Now().UTC(),
			}, nil
		}
		if result.Status == "passed" {
			passedPrecommit = &result
		}
	}

	precommitTree := ""
	if passedPrecommit != nil {
		precommitTree = passedPrecommit.receiptTree
	}
	candidateTree, err := deps.Git.WriteTree(ctx, repoDir)
	if err != nil {
		return nil, fmt.Errorf("capture commit tree before mutation: %w", err)
	}
	if candidateSecurityTree != "" && candidateTree != candidateSecurityTree {
		return commitValidationFailure([]string{"staged index changed after candidate security review; rerun review"}), nil
	}
	if precommitTree != "" && candidateTree != precommitTree {
		return commitValidationFailure([]string{"staged index changed after precommit; rerun precommit"}), nil
	}
	if deps.BeforeMutation != nil {
		release, err := deps.BeforeMutation(ctx, candidateTree)
		if err != nil {
			return nil, err
		}
		if release != nil {
			defer release()
		}
	}
	if deps.Attempts != nil {
		baseHead, err := deps.Git.RevParse(ctx, repoDir, "--verify", "HEAD")
		if err != nil {
			// An empty base supports the first commit of an unborn branch. The
			// attempt remains durable, but automatic recovery will need stronger
			// history evidence before it can resolve that case.
			baseHead = nil
		}
		messageDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(message)))
		attempt := CommitAttempt{
			IntentID: req.IntentID, Repository: repoDir, BaseHead: strings.TrimSpace(string(baseHead)),
			CandidateTree: candidateTree, MessageDigest: messageDigest, Amend: req.Amend, Queue: deps.QueueSubject,
		}
		if err := deps.Attempts.Begin(ctx, attempt); err != nil {
			if errors.Is(err, ErrCommitAttemptConflict) {
				return nil, fmt.Errorf("commit attempt already exists; refusing a duplicate mutation: %w", ErrCommitAttemptConflict)
			}
			return nil, fmt.Errorf("%w: %v", ErrCommitAttemptPersistence, err)
		}
	}
	attemptStarted := time.Now()
	committed, err := deps.Git.Commit(ctx, repoDir, message, CommitOptions{
		AuthorName:             strings.TrimSpace(req.AuthorName),
		AuthorEmail:            strings.TrimSpace(req.AuthorEmail),
		Amend:                  req.Amend,
		NoEdit:                 noEdit,
		NoVerify:               req.SkipPrecommitOnce,
		PrecommitCandidateTree: precommitTree,
	})
	if err != nil {
		if deps.Attempts != nil {
			settleCommitAttempt(deps.Attempts, req.IntentID, commitAttemptUnknown, "", CommitAttemptOutcome{
				ErrorCode: "commit_outcome_unknown", FailureStage: "git_mutation_or_result_readback",
				SafeSummary: "Git commit outcome could not be confirmed; inspect history before retrying.",
				MutationMS:  time.Since(attemptStarted).Milliseconds(),
			})
		}
		return nil, fmt.Errorf("%w: %v", ErrCommitOutcomeUnknown, err)
	}
	if committed.Tree != candidateTree {
		if deps.Attempts != nil {
			settleCommitAttempt(deps.Attempts, req.IntentID, commitAttemptUnknown, "", CommitAttemptOutcome{
				ErrorCode: "commit_tree_mismatch", FailureStage: "candidate_tree_verification",
				SafeSummary: "Git committed a tree that differs from the reviewed candidate.",
				MutationMS:  time.Since(attemptStarted).Milliseconds(),
			})
		}
		return nil, fmt.Errorf("%w: %w", ErrCommitOutcomeUnknown, ErrCommitTreeMismatch)
	}
	if deps.AfterMutation != nil {
		if err := deps.AfterMutation(ctx, candidateTree); err != nil {
			if deps.Attempts != nil {
				settleCommitAttempt(deps.Attempts, req.IntentID, commitAttemptUnknown, committed.Hash, CommitAttemptOutcome{
					ErrorCode: "commit_index_reconciliation_failed", FailureStage: "shared_index_reconciliation",
					SafeSummary: "Commit completed, but the shared index could not be reconciled safely.",
					MutationMS:  time.Since(attemptStarted).Milliseconds(),
				})
			}
			return nil, fmt.Errorf("%w: shared index reconciliation failed: %v", ErrCommitOutcomeUnknown, err)
		}
	}
	if deps.Attempts != nil {
		settleCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := deps.Attempts.Settle(settleCtx, req.IntentID, commitAttemptCommitted, committed.Hash, CommitAttemptOutcome{
			MutationMS: time.Since(attemptStarted).Milliseconds(),
		})
		stop()
		if err != nil {
			settleCommitAttempt(deps.Attempts, req.IntentID, commitAttemptUnknown, "", CommitAttemptOutcome{
				ErrorCode: "commit_attempt_settlement_failed", FailureStage: "durable_settlement",
				SafeSummary: "Git commit completed, but durable attempt settlement could not be confirmed.",
				MutationMS:  time.Since(attemptStarted).Milliseconds(),
			})
			return nil, fmt.Errorf("%w: commit completed but its durable attempt could not be settled: %v", ErrCommitOutcomeUnknown, err)
		}
	}
	if deps.Checks != nil && passedPrecommit != nil {
		if err := deps.Checks.Save(context.Background(), repoDir, committed.Hash, commitCheckFromPrecommit(*passedPrecommit)); err != nil {
			log.Printf("save commit check run failed: %v", err)
		}
	}

	return &CommitResponse{
		Success:   true,
		Hash:      committed.Hash,
		Message:   message,
		Amended:   req.Amend,
		Timestamp: time.Now().UTC(),
	}, nil
}

func settleCommitAttempt(store CommitAttemptRecorder, intentID, state, hash string, outcome ...CommitAttemptOutcome) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = store.Settle(ctx, intentID, state, hash, outcome...)
}

// conventionalCommitRegex matches the conventional commit format:
// type(scope): description  OR  type: description
// Examples:
//
//	feat(auth): add login endpoint
//	fix: resolve null pointer
//	docs(readme): update installation steps
var conventionalCommitRegex = regexp.MustCompile(`^([a-z]+)(\([a-z0-9-]+\))?!?: .+$`)

// ValidateConventionalCommit checks if a message follows conventional commit format.
// Returns a list of validation errors, or empty slice if valid.
//
// DECISION BOUNDARY: This defines what constitutes a valid conventional commit.
// Based on https://www.conventionalcommits.org/en/v1.0.0/
func ValidateConventionalCommit(message string) []string {
	var errors []string
	// Conventional syntax describes the title. Description and trailers are
	// independent paragraphs and may contain arbitrary punctuation/newlines.
	title, _, _ := strings.Cut(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	title = strings.TrimSpace(title)

	// Check basic format
	if !conventionalCommitRegex.MatchString(title) {
		errors = append(errors, "message must match format: type(scope): description or type: description")
		return errors
	}

	// Extract the type (everything before the first ( or :)
	typePart := title
	if idx := strings.Index(title, "("); idx != -1 {
		typePart = title[:idx]
	} else if idx := strings.Index(title, ":"); idx != -1 {
		typePart = title[:idx]
	}
	// Remove trailing ! for breaking changes
	typePart = strings.TrimSuffix(typePart, "!")

	// DECISION BOUNDARY: Check if type is valid
	validType := false
	for _, t := range ConventionalCommitTypes {
		if typePart == t {
			validType = true
			break
		}
	}
	if !validType {
		errors = append(errors, fmt.Sprintf("invalid type %q; valid types are: %s",
			typePart, strings.Join(ConventionalCommitTypes, ", ")))
	}

	return errors
}
