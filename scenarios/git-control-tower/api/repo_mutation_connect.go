package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"git-control-tower/internal/policygate"
	"git-control-tower/ssh"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	releasev1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
)

const (
	// mutationPrepareTimeout bounds the authorization, lock and intent preamble that
	// runs before any git process is started. It is a local-only budget.
	mutationPrepareTimeout = 30 * time.Second

	// localMutationTimeout bounds mutations that only touch the working tree or the
	// object store (stage, discard, ignore, save file).
	localMutationTimeout = 30 * time.Second

	// remoteMutationTimeout bounds mutations that transfer data over the network
	// (push, pull, fetch). A push can carry hundreds of megabytes, so the local
	// budget would kill git mid-transfer; this stays under the server WriteTimeout.
	remoteMutationTimeout = 30 * time.Minute
)

// runFileMutation runs a working-tree mutation under the local write budget.
func (s *Server) runFileMutation(ctx context.Context, repositoryID, intentID, operation, writerName string, run func(context.Context, string) (any, error)) (any, error) {
	return s.runMutation(ctx, repositoryID, intentID, operation, writerName, localMutationTimeout, run)
}

// runRemoteMutation runs a mutation that talks to a remote over the network. These
// operations are bounded by remoteMutationTimeout rather than the local write budget,
// because their duration is set by transfer size and link speed, not by local work.
func (s *Server) runRemoteMutation(ctx context.Context, repositoryID, intentID, operation, writerName string, run func(context.Context, string) (any, error)) (any, error) {
	return s.runMutation(ctx, repositoryID, intentID, operation, writerName, remoteMutationTimeout, run)
}

func (s *Server) runMutation(ctx context.Context, repositoryID, intentID, operation, writerName string, runTimeout time.Duration, run func(context.Context, string) (any, error)) (any, error) {
	principal, ok := policygate.PrincipalFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticate through the configured provider before changing repository files"))
	}
	if principal.Kind != cliutil.CallerKindHuman {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("agent callers cannot change repository files"))
	}
	if strings.TrimSpace(intentID) == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("review the exact file change and confirm it before writing"))
	}

	prepareCtx, cancelPrepare := context.WithTimeout(ctx, mutationPrepareTimeout)
	defer cancelPrepare()
	repo, err := s.mutationRepo(prepareCtx, repositoryID)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	cleanStaleLock(repo.Path)
	unlock, err := s.repoLock.Acquire(prepareCtx, repo.Path)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("repository is busy, please retry"))
	}
	defer func() {
		unlock()
		s.repos.InvalidateStatus(repo.Path)
	}()

	preview, err := s.prepareMutation(prepareCtx, repositoryIDFor(repo), operation)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	consumedIntent, err := s.intentService.Consume(prepareCtx, principal, intentID, preview.RepositoryID, operation, preview.ExpectedRevision, preview.SubjectDigest)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}

	writeCtx, cancelWrite := context.WithTimeout(policygate.WithIntent(ctx, consumedIntent.AsHumanIntent()), runTimeout)
	defer cancelWrite()

	auditOperation := fileMutationAuditOperation(writerName)
	result, err := run(writeCtx, repo.Path)
	if err != nil {
		s.auditLogAsync(AuditEntry{
			Operation: auditOperation, RepoDir: repo.Path,
			Success: false, Error: err.Error(), Timestamp: time.Now().UTC(),
		})
		return nil, connectFileMutationError(writerName, err)
	}
	succeeded, failureMessage := fileMutationOutcome(result)
	s.auditLogAsync(AuditEntry{
		Operation: auditOperation, RepoDir: repo.Path,
		Success: succeeded, Error: failureMessage, Timestamp: time.Now().UTC(),
	})
	return result, nil
}

func fileMutationAuditOperation(writerName string) AuditOperation {
	switch writerName {
	case "discard files":
		return AuditOpDiscard
	case "ignore path":
		return AuditOpIgnore
	case "push to remote", "upstream action":
		return AuditOpPush
	case "pull from remote":
		return AuditOpPull
	case "move gitignore entry":
		return AuditOperation("repo_gitignore_move")
	case "untrack binary":
		return AuditOperation("repo_tracked_binaries_untrack")
	case "save grouping rules":
		return AuditOperation("repo_grouping_rules")
	default:
		return AuditOperation(strings.ReplaceAll(writerName, " ", "_"))
	}
}

// fileMutationOutcome reports whether a mutation response represents success, and
// the failure message it carries when it does not. The message is what makes a failed
// mutation diagnosable after the fact, so it must reach the audit log.
func fileMutationOutcome(result any) (bool, string) {
	if fileMutationSucceeded(result) {
		return true, ""
	}
	return false, fileMutationFailureMessage(result)
}

// fileMutationFailureMessage extracts the error text a failed response carries.
func fileMutationFailureMessage(result any) string {
	switch value := result.(type) {
	case *DeletePathResponse:
		if value != nil {
			return value.Error
		}
	case *DiscardResponse:
		if value != nil {
			return strings.Join(value.Errors, "; ")
		}
	case *IgnoreResponse:
		if value != nil {
			return strings.Join(value.Errors, "; ")
		}
	case *PushResponse:
		if value != nil {
			return firstNonEmpty(value.Error, value.VerificationError)
		}
	case *PullResponse:
		if value != nil {
			return value.Error
		}
	case *UpstreamActionResponse:
		if value != nil {
			return value.Error
		}
	case *GitignoreMoveResponse:
		if value != nil {
			return value.Error
		}
	case *UntrackBinaryResponse:
		if value != nil {
			return value.Error
		}
	case *CredentialSaveResponse:
		if value != nil {
			return value.Error
		}
	case *CredentialDeleteResponse:
		if value != nil {
			return value.Error
		}
	case *RemoteURLUpdateResponse:
		if value != nil {
			return value.Error
		}
	}
	return ""
}

func fileMutationSucceeded(result any) bool {
	switch value := result.(type) {
	case *DeletePathResponse:
		return value != nil && value.Success
	case *SaveFileContentResponse:
		return value != nil && value.Success
	case *DiscardResponse:
		return value != nil && value.Success
	case *IgnoreResponse:
		return value != nil && value.Success
	case *PushResponse:
		return value != nil && value.Success
	case *PullResponse:
		return value != nil && value.Success
	case *UpstreamActionResponse:
		return value != nil && value.Success
	case *PrecommitConfig:
		return value != nil
	case *GitignoreMoveResponse:
		return value != nil && value.Success
	case *UntrackBinaryResponse:
		return value != nil && value.Success
	case *GroupingRulesConfig:
		return value != nil
	case *CredentialSaveResponse:
		return value != nil && value.Success
	case *CredentialDeleteResponse:
		return value != nil && value.Success
	case *RemoteURLUpdateResponse:
		return value != nil && value.Success
	case *ssh.GenerateKeyResponse:
		return value != nil && value.Success
	case *ssh.DeleteKeyResponse:
		return value != nil && value.Success
	case *releasev1.SaveReleaseFileResponse:
		return value != nil && value.Path != ""
	default:
		return false
	}
}

func (s *Server) auditLogAsync(entry AuditEntry) {
	if s.audit == nil {
		return
	}
	go func() {
		logCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.audit.Log(logCtx, entry)
	}()
}

func connectFileError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "required") || strings.Contains(message, "invalid") || strings.Contains(message, "query") || strings.Contains(message, "regex") {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if strings.Contains(message, "not found") || strings.Contains(message, "directory") {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

func connectFileMutationError(writerName string, err error) error {
	if err == nil {
		return nil
	}
	var typed *connect.Error
	if errors.As(err, &typed) {
		return err
	}
	var tooLarge *FileTooLargeError
	if errors.As(err, &tooLarge) {
		return connect.NewError(connect.CodeResourceExhausted, err)
	}
	var unsupported *UnsupportedBinaryError
	if errors.As(err, &unsupported) {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	var conflict *FileContentConflictError
	if errors.As(err, &conflict) {
		connectErr := connect.NewError(connect.CodeAborted, err)
		connectErr.Meta().Set("X-GCT-Current-Hash", conflict.CurrentHash)
		return connectErr
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "required") || strings.Contains(message, "invalid") {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if strings.Contains(message, "not found") || strings.Contains(message, "directory") {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeInternal, errors.New(writerName+": "+err.Error()))
}
