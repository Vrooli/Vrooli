package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/projectmeta"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/stagedmessages"
	"github.com/vrooli/cli-core/cliutil"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

func (s *Server) getCommitAttemptConnect(ctx context.Context, req *repov1.GetCommitAttemptRequest) (*repov1.GetCommitAttemptResponse, error) {
	if s.commitAttempts == nil || strings.TrimSpace(req.GetIntentId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("commit intent ID is required"))
	}
	repo, err := s.resolveRepoForConnect(ctx, req.GetRepositoryId(), "")
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	attempt, err := s.commitAttempts.Get(ctx, req.GetIntentId())
	if errors.Is(err, sql.ErrNoRows) || (err == nil && attempt.Repository != repo.Path) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("commit attempt not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("commit attempt status is unavailable"))
	}
	return &repov1.GetCommitAttemptResponse{
		IntentId: attempt.IntentID, State: attempt.State, BaseHead: attempt.BaseHead,
		CandidateTree: attempt.CandidateTree, CommitHash: attempt.CommitHash,
		UpdatedAt: attempt.UpdatedAt.UTC().Format(time.RFC3339Nano), ErrorCode: attempt.ErrorCode,
		FailureStage: attempt.FailureStage, SafeSummary: attempt.SafeSummary,
		MutationDurationMs: attempt.MutationMS,
	}, nil
}

// createCommitConnect is the single typed commit application boundary. The
// generated RepoService handler is only a transport adapter; all repository
// resolution, intent consumption, locking, audit, and Git execution remain in
// this scenario-owned domain boundary.
func (s *Server) createCommitConnect(ctx context.Context, req *repov1.CreateCommitRequest) (*repov1.CreateCommitResponse, error) {
	principal, ok := policygate.PrincipalFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticate through the configured provider before committing"))
	}
	if principal.Kind != cliutil.CallerKindHuman {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("agent callers cannot commit repositories"))
	}
	if strings.TrimSpace(req.GetIntentId()) == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("review the exact staged change and confirm it before committing"))
	}

	repo, err := s.mutationRepo(ctx, req.GetRepositoryId())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	// The write budget covers the configured pre-commit check; a fixed 30
	// seconds cut off any slower check.
	writeCtx, cancel := context.WithTimeout(ctx, s.commitWriteTimeout(ctx, repo.Path, req.GetSkipPrecommitOnce(), commitGitTimeout))
	defer cancel()
	cleanStaleLock(repo.Path)
	unlock, err := s.repoLock.Acquire(writeCtx, repo.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("repository is busy, please retry"))
	}
	lockHeld := true
	defer func() {
		if lockHeld {
			unlock()
		}
		s.repos.InvalidateStatus(repo.Path)
	}()

	preview, err := s.prepareMutation(writeCtx, repositoryIDFor(repo), mutationOperationCommit)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	stagedFiles, err := s.git.ListStagedFiles(writeCtx, repo.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var admission stagedmessages.QueueCommitAdmission
	if s.stagedMessages != nil {
		admission, err = s.stagedMessages.AdmitQueueCommit(writeCtx, repositoryIDFor(repo), repo.Path, stagedFiles)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	consumedIntent, err := s.intentService.Consume(writeCtx, principal, req.GetIntentId(), preview.RepositoryID, mutationOperationCommit, preview.ExpectedRevision, preview.SubjectDigest)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	writeCtx = policygate.WithIntent(writeCtx, consumedIntent.AsHumanIntent())

	commitGit := s.git
	var beforeMutation func(context.Context, string) (func(), error)
	var afterMutation func(context.Context, string) error
	if indexRunner, ok := s.git.(CandidateIndexRunner); ok {
		baseHeadBytes, headErr := s.git.RevParse(writeCtx, repo.Path, "--verify", "HEAD")
		baseHead := ""
		if headErr == nil {
			baseHead = strings.TrimSpace(string(baseHeadBytes))
		}
		candidatePaths := admission.Paths
		if len(candidatePaths) == 0 {
			candidatePaths = stagedFiles
		}
		if len(candidatePaths) > 0 {
			candidateIndex, snapshotErr := indexRunner.CaptureCandidateIndexPaths(writeCtx, repo.Path, candidatePaths, baseHead)
			if snapshotErr != nil {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not isolate the reviewed Git index"))
			}
			reconciler, supportsReconciliation := s.git.(CandidateIndexReconciler)
			if !supportsReconciliation {
				_ = candidateIndex.Close()
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("safe commit index reconciliation is unavailable"))
			}
			defer func() {
				if closeErr := candidateIndex.Close(); closeErr != nil {
					log.Printf("remove private commit candidate index failed: %v", closeErr)
				}
			}()
			commitGit = indexRunner.WithCandidateIndex(candidateIndex.Path)
			afterMutation = func(ctx context.Context, _ string) error {
				return reconciler.ReconcileCandidateIndexPaths(ctx, repo.Path, candidateIndex)
			}
		}
		if headErr == nil && len(candidatePaths) > 0 {
			unlock()
			lockHeld = false
			beforeMutation = func(ctx context.Context, _ string) (func(), error) {
				finalUnlock, lockErr := s.repoLock.Acquire(ctx, repo.Path)
				if lockErr != nil {
					return nil, fmt.Errorf("repository changed while candidate checks ran: %w", ErrCommitCandidateStale)
				}
				currentHeadBytes, readErr := s.git.RevParse(ctx, repo.Path, "--verify", "HEAD")
				if readErr != nil || strings.TrimSpace(string(currentHeadBytes)) != baseHead {
					finalUnlock()
					return nil, fmt.Errorf("repository head changed while candidate checks ran: %w", ErrCommitCandidateStale)
				}
				currentStaged, readErr := s.git.ListStagedFiles(ctx, repo.Path)
				if readErr == nil && s.stagedMessages != nil {
					readErr = s.stagedMessages.RevalidateQueueCommit(ctx, repositoryIDFor(repo), repo.Path, currentStaged, admission)
				}
				if readErr != nil {
					finalUnlock()
					return nil, fmt.Errorf("queued selection changed while candidate checks ran: %w", ErrCommitCandidateStale)
				}
				return finalUnlock, nil
			}
		}
	}

	request := CommitRequest{
		IntentID:             req.GetIntentId(),
		Message:              req.GetMessage(),
		ValidateConventional: req.GetValidateConventional(),
		Amend:                req.GetAmend(),
		AuthorName:           req.GetAuthorName(),
		AuthorEmail:          req.GetAuthorEmail(),
		SkipPrecommitOnce:    req.GetSkipPrecommitOnce(),
	}
	candidateSecurity, fixtureSecurity, fixtureSecurityUnavailable := selectCommitCandidateSecurity(
		writeCtx, s.candidateSecurity, s.db, s.fileRoots, s.git, repo.Path,
	)
	if projectmeta.IsDevelopment() {
		leaseID := ""
		if s.db != nil {
			leaseID = s.db.ActiveLeaseID()
		}
		log.Printf("RH3 fixture candidate-security decision test_mode=%t lease_active=%t enabled=%t reason=%q", database.IsTestMode(writeCtx), leaseID != "", fixtureSecurity, fixtureSecurityUnavailable)
	}
	var queueSubject *CommitQueueSubject
	if admission.EntryID != "" {
		queueSubject = &CommitQueueSubject{RepositoryID: repositoryIDFor(repo), EntryID: admission.EntryID, SnapshotDigest: admission.SnapshotDigest}
	}
	result, err := CreateCommit(writeCtx, CommitDeps{
		Git:               commitGit,
		RepoDir:           repo.Path,
		Precommit:         s.precommit,
		CandidateSecurity: candidateSecurity,
		Checks:            s.commitChecks,
		Attempts:          s.commitAttempts,
		QueueSubject:      queueSubject,
		BeforeMutation:    beforeMutation,
		AfterMutation:     afterMutation,
	}, request)
	if err == nil && result != nil && result.Success && s.commitAttempts != nil && queueSubject != nil {
		// The commit is already confirmed and its attempt is durable. Retire
		// its queue reservation even if the browser has stopped waiting.
		settleCtx, stop := context.WithTimeout(context.WithoutCancel(writeCtx), 5*time.Second)
		queueErr := s.completeCommitQueue(settleCtx, CommitQueueCompletion{IntentID: request.IntentID, CommitQueueSubject: *queueSubject})
		stop()
		if queueErr != nil {
			log.Printf("could not settle queue after confirmed commit: %v", queueErr)
		}
	}
	if result != nil && !fixtureSecurity && fixtureSecurityUnavailable != "" && database.IsTestMode(writeCtx) && result.Precommit != nil {
		result.Precommit.Summary += " (fixture provider not enabled: " + fixtureSecurityUnavailable + ")"
	}
	if fixtureSecurity && result != nil && result.Success {
		if result.Precommit == nil {
			result.Precommit = &PrecommitRunResult{Status: "passed"}
		}
		fixtureLabel := "Fixture-only benign provider passed; this is not staged-secret coverage or later-index revalidation"
		if result.Precommit.Summary != "" {
			result.Precommit.Summary += "; " + fixtureLabel
		} else {
			result.Precommit.Summary = fixtureLabel
		}
	}
	s.logCommitAudit(repo.Path, request, result, err)
	s.notifyCommitToSandbox(repo.Path, stagedFiles, result)
	if err != nil {
		if errors.Is(err, ErrCommitCandidateStale) {
			return nil, connect.NewError(connect.CodeAborted, errors.New("repository or queued files changed during candidate checks; review and retry"))
		}
		if errors.Is(err, ErrCommitOutcomeUnknown) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("commit outcome could not be confirmed; inspect repository history before retrying"))
		}
		if errors.Is(err, ErrCommitAttemptPersistence) {
			return nil, connect.NewError(connect.CodeInternal, errors.New("commit attempt could not be durably recorded; this request did not start a new Git mutation"))
		}
		if errors.Is(err, ErrCommitAttemptConflict) {
			return nil, connect.NewError(connect.CodeAborted, errors.New("a commit attempt already exists for this authorization; inspect its status before retrying"))
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return commitResponseProto(result), nil
}

func (s *Server) completeCommitQueue(ctx context.Context, completion CommitQueueCompletion) error {
	if err := s.stagedMessages.CompleteQueueCommit(ctx, completion.RepositoryID, completion.EntryID, completion.SnapshotDigest); err != nil {
		return err
	}
	return s.commitAttempts.AcknowledgeQueueCompletion(ctx, completion.IntentID)
}

func commitResponseProto(result *CommitResponse) *repov1.CreateCommitResponse {
	if result == nil {
		return &repov1.CreateCommitResponse{}
	}
	response := &repov1.CreateCommitResponse{
		Success:          result.Success,
		Hash:             result.Hash,
		Message:          result.Message,
		Amended:          result.Amended,
		ValidationErrors: append([]string(nil), result.ValidationErrors...),
		Error:            result.Error,
		Timestamp:        result.Timestamp.UTC().Format(time.RFC3339Nano),
	}
	if result.Precommit != nil {
		response.Precommit = &repov1.PrecommitRunResult{
			Status:          result.Precommit.Status,
			Command:         result.Precommit.Command,
			ExitCode:        int32(result.Precommit.ExitCode),
			Summary:         result.Precommit.Summary,
			Stdout:          result.Precommit.Stdout,
			Stderr:          result.Precommit.Stderr,
			DurationMs:      result.Precommit.DurationMs,
			OverrideAllowed: result.Precommit.OverrideAllowed,
			Timestamp:       result.Precommit.Timestamp.UTC().Format(time.RFC3339Nano),
		}
	}
	return response
}
