package stagedmessages

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"git-control-tower/internal/reviewjobs"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	"golang.org/x/sync/errgroup"
)

const maxAuthorizedSuggestionStartsPerPass = 20

// Agent Manager remains the authority for runner startup capacity. GCT only
// overlaps two independent admission paths so one slow context/provider call
// cannot serialize every disjoint queued selection.
const maxConcurrentSuggestionAdvances = 2

// StartAuthorizedSuggestionAdmissions resumes Queue + Quick requests from
// the durable queue. The authorization receipt is written with the immutable
// selection before this method can run; no browser request is needed to start
// or recover the provider job.
func (s *Service) StartAuthorizedSuggestionAdmissions(ctx context.Context, directory func(context.Context, string) (string, error)) (int, error) {
	if directory == nil {
		return 0, fmt.Errorf("repository directory resolver is required")
	}
	s.admissionMu.Lock()
	defer s.admissionMu.Unlock()
	pending, err := s.store.ListAuthorizedSuggestionStarts(ctx, maxAuthorizedSuggestionStartsPerPass, s.admissionCursor)
	if err != nil {
		return 0, err
	}
	s.admissionCursor = reviewjobs.AuthorizedSuggestionStart{}
	if len(pending) == maxAuthorizedSuggestionStartsPerPass {
		s.admissionCursor = pending[len(pending)-1]
	}
	started := 0
	var failures []error
	var resultsMu sync.Mutex
	var workers errgroup.Group
	workers.SetLimit(maxConcurrentSuggestionAdvances)
	for _, entry := range pending {
		if ctx.Err() != nil {
			break
		}
		workers.Go(func() error {
			if ctx.Err() != nil {
				return nil
			}
			dir, resolveErr := directory(ctx, entry.RepositoryID)
			if resolveErr != nil {
				resultsMu.Lock()
				failures = append(failures, fmt.Errorf("resolve authorized queue selection %s: %w", entry.SelectionID, resolveErr))
				resultsMu.Unlock()
				return nil
			}
			requestKey := authorizedQuickRequestKey(entry.RepositoryID, entry.SelectionID, entry.SnapshotDigest)
			_, startErr := s.StartQueuedSelection(ctx, entry.RepositoryID, dir, &v1.StartQueuedSelectionRequest{
				RepositoryId: entry.RepositoryID, SelectionId: entry.SelectionID, SnapshotDigest: entry.SnapshotDigest,
				RequestKey: requestKey, Mode: v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK,
			})
			if startErr != nil {
				resultsMu.Lock()
				failures = append(failures, fmt.Errorf("start authorized queue selection %s: %w", entry.SelectionID, startErr))
				resultsMu.Unlock()
				return nil
			}
			resultsMu.Lock()
			started++
			resultsMu.Unlock()
			return nil
		})
	}
	_ = workers.Wait()
	if ctx.Err() != nil {
		failures = append(failures, ctx.Err())
	}
	return started, errors.Join(failures...)
}

func authorizedQuickRequestKey(repo, selectionID, snapshotDigest string) string {
	identity := sha256.Sum256([]byte("gct-queue-quick/v1\x00" + repo + "\x00" + selectionID + "\x00" + snapshotDigest))
	return "queue-quick:" + hex.EncodeToString(identity[:])
}

func findWorktreeQueueEntry(entries []reviewjobs.WorktreeQueueEntry, matches func(reviewjobs.WorktreeQueueEntry) bool) *reviewjobs.WorktreeQueueEntry {
	for i := range entries {
		if matches(entries[i]) {
			return &entries[i]
		}
	}
	return nil
}

func sameQueuedSelectionForRetry(before, after reviewjobs.WorktreeQueueEntry) bool {
	return before.ID == after.ID && before.RepositoryID == after.RepositoryID &&
		before.SelectionID == after.SelectionID && before.SelectionSource == after.SelectionSource &&
		before.SelectionPayload == after.SelectionPayload && before.SnapshotDigest == after.SnapshotDigest &&
		sameWorktreePathSet(before.Paths, after.Paths)
}

func (s *Service) FinalizeQueuedSelection(ctx context.Context, repo, dir string, req *v1.FinalizeQueuedSelectionRequest) (*v1.QueuedWorktreeSelection, error) {
	if req == nil || req.SelectionId == "" || req.ExpectedSnapshotDigest == "" {
		return nil, fmt.Errorf("selection id and expected snapshot digest are required")
	}
	q, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return nil, err
	}
	entry := findWorktreeQueueEntry(q.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
		return entry.SelectionID == req.SelectionId
	})
	if entry == nil {
		return nil, ErrNotFound
	}
	if entry.SnapshotDigest != req.ExpectedSnapshotDigest {
		return nil, ErrConflict
	}
	input, err := decodeDraftInput([]byte(entry.SelectionPayload))
	if err != nil {
		return nil, err
	}
	var applicable bool
	if entry.State == reviewjobs.WorktreeQueueAwaitingUnstage && entry.SelectionSource == int32(v1.WorktreeSelectionSource_WORKTREE_SELECTION_SOURCE_HEAD_TO_INDEX) {
		applicable, err = worktreeSelectionUnstagedApplicableWithReader(ctx, dir, input.Snapshot, s.gitCommandReader())
	} else {
		applicable, err = worktreeSelectionApplicableWithReader(ctx, dir, input.Snapshot, true, s.gitCommandReader())
	}
	if err != nil {
		return nil, err
	}
	if !applicable {
		return nil, fmt.Errorf("%w: %w: selected content does not match saved snapshot", ErrConflict, ErrSavedSelectionMismatch)
	}
	q, err = s.store.FinalizeCapturedSelection(ctx, repo, entry.ID, entry.SnapshotDigest, entry.SelectionPayload)
	if err != nil {
		return nil, err
	}
	for _, e := range q.Entries {
		if e.ID == entry.ID {
			return queuedSelection(e), nil
		}
	}
	return nil, ErrNotFound
}

func (s *Service) StartQueuedSelection(ctx context.Context, repo, dir string, req *v1.StartQueuedSelectionRequest) (*v1.StagedMessageJob, error) {
	if req == nil || req.SelectionId == "" || req.SnapshotDigest == "" {
		return nil, fmt.Errorf("selection id and snapshot digest are required")
	}
	q, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return nil, err
	}
	entry := findWorktreeQueueEntry(q.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
		return entry.SelectionID == req.SelectionId
	})
	if entry == nil {
		return nil, ErrNotFound
	}
	if entry.State != reviewjobs.WorktreeQueueQueued && entry.State != reviewjobs.WorktreeQueueStaged && entry.State != reviewjobs.WorktreeQueueFailed {
		return nil, fmt.Errorf("queued selection is in state %q and cannot start a suggestion: %w", entry.State, ErrConflict)
	}
	if entry.SnapshotDigest != req.SnapshotDigest {
		return nil, fmt.Errorf("queued selection snapshot changed before suggestion start: %w", ErrConflict)
	}
	input, err := decodeDraftInput([]byte(entry.SelectionPayload))
	if err != nil {
		return nil, err
	}
	applicable, err := worktreeSelectionApplicableWithReader(ctx, dir, input.Snapshot, true, s.gitCommandReader())
	if err != nil {
		return nil, err
	}
	if !applicable {
		return nil, fmt.Errorf("queued selection no longer matches the saved file versions in the worktree and index: %w", ErrConflict)
	}
	if strings.TrimSpace(req.RequestKey) == "" || len(req.RequestKey) > 200 || len(req.OperatorNote) > MaxOperatorNoteBytes {
		return nil, fmt.Errorf("bounded request key and operator note are required")
	}
	mode := normalizeMode(req.Mode)
	if mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_QUICK && mode != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP {
		return nil, fmt.Errorf("unsupported staged message mode")
	}
	idempotency := "worktree-staged-message:" + repo + ":" + req.RequestKey
	if existing, e := s.store.GetByIdempotency(ctx, idempotency); e == nil {
		prior, decodeErr := decodeDraftInput([]byte(existing.InputJSON))
		if decodeErr != nil || prior.QueuedSelectionID != req.SelectionId || prior.Snapshot == nil || prior.Snapshot.Digest != req.SnapshotDigest || normalizeInputMode(prior) != mode || prior.OperatorNote != req.OperatorNote {
			return nil, fmt.Errorf("%w: request key reused for different queued selection", ErrConflict)
		}
		return s.advanceRead(ctx, repo, dir, existing, "get", 0)
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if entry.JobID != "" {
		previous, getErr := s.store.Get(ctx, entry.JobID)
		// The captured selection is the durable retry source. A job can be
		// missing after retention/repair even though its queue entry survives;
		// in that case allow a new job to replace the orphaned reference.
		// Other storage errors still stop admission because ownership is unclear.
		if err := validateQueuedJobReplacement(previous, getErr); err != nil {
			return nil, err
		}
		if previous.ErrorCode == "provider_admission_maintenance" {
			readiness := s.ProviderReadiness(ctx)
			if !readiness.Known || readiness.State != "open" {
				return nil, fmt.Errorf("%w: %s", ErrProviderNotReady, readiness.Message)
			}
		}
	}
	input.Mode = mode
	input.OperatorNote = req.OperatorNote
	input.QueuedSelectionID = req.SelectionId
	input.ReplaceQueueEntryID = entry.ID
	input.ExpectedQueueRevision = q.Revision
	input.WorktreeCapture = true
	jobID, err := s.generateID("message-")
	if err != nil {
		return nil, err
	}
	if mode == v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP {
		input.FormatVersion = 4
		input.JobID = jobID
	} else {
		input.FormatVersion = 2
	}
	if err = s.store.ClaimWorktreeSelectionStart(ctx, repo, entry.ID, req.SelectionId, req.SnapshotDigest, req.RequestKey); err != nil {
		if errors.Is(err, reviewjobs.ErrQueueConflict) {
			return nil, fmt.Errorf("another suggestion start or queue transition owns this selection; refresh the queue and retry: %w", ErrConflict)
		}
		return nil, err
	}
	defer func() {
		_ = s.store.ReleaseWorktreeSelectionStart(context.WithoutCancel(ctx), entry.ID, req.RequestKey)
	}()
	input.Contexts, input.Omissions = s.searchDraftContexts(ctx, input.Snapshot)
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxDraftInputBytes {
		return nil, fmt.Errorf("immutable worktree manifest exceeds %d bytes", MaxDraftInputBytes)
	}
	jobSpec := reviewjobs.Job{ID: jobID, IdempotencyKey: idempotency, InputDigest: digest(raw), InputJSON: string(raw), Operation: operation, RepositoryID: repo, PolicyVersion: "staged-message-worktree-v1", State: reviewjobs.Queued, RetryOfJobID: entry.JobID}
	replacement := reviewjobs.WorktreeQueueEntry{ID: entry.ID, RepositoryID: repo, JobID: jobID, SnapshotDigest: req.SnapshotDigest, Paths: entry.Paths, Mode: int32(mode), RequestKey: req.RequestKey}
	expectedRevision := q.Revision
	for attempt := 0; ; attempt++ {
		job, _, _, createErr := s.store.CreateWorktreeJobAndReplaceQueueEntry(ctx, jobSpec, entry.ID, expectedRevision, replacement)
		if createErr == nil {
			return s.advanceRead(ctx, repo, dir, job, "get", 0)
		}
		if !errors.Is(createErr, reviewjobs.ErrQueueConflict) || attempt >= 3 {
			return nil, createErr
		}
		// A different selection may have been enqueued or staged after the
		// initial queue read. Rebase only when this immutable selection and its
		// existing job owner are unchanged; a changed target still conflicts.
		latest, listErr := s.store.ListWorktreeQueue(ctx, repo)
		if listErr != nil {
			return nil, listErr
		}
		current := findWorktreeQueueEntry(latest.Entries, func(candidate reviewjobs.WorktreeQueueEntry) bool { return candidate.ID == entry.ID })
		if current == nil || current.JobID != entry.JobID || !sameQueuedSelectionForRetry(*entry, *current) ||
			(current.State != reviewjobs.WorktreeQueueQueued && current.State != reviewjobs.WorktreeQueueStaged && current.State != reviewjobs.WorktreeQueueFailed) {
			// Concurrent same-key starts can both pass the first idempotency
			// lookup. If one already attached its job, return that exact durable
			// result rather than turning the losing request into a false failure.
			existing, lookupErr := s.store.GetByIdempotency(ctx, idempotency)
			if lookupErr != nil {
				if !errors.Is(lookupErr, sql.ErrNoRows) {
					return nil, lookupErr
				}
				return nil, fmt.Errorf("queued selection changed during suggestion start: %w", ErrConflict)
			}
			prior, decodeErr := decodeDraftInput([]byte(existing.InputJSON))
			if decodeErr != nil || existing.Operation != operation || existing.RepositoryID != repo ||
				!prior.WorktreeCapture || prior.QueuedSelectionID != req.SelectionId || prior.Snapshot == nil ||
				prior.Snapshot.Digest != req.SnapshotDigest || normalizeInputMode(prior) != mode || prior.OperatorNote != req.OperatorNote ||
				current == nil || current.JobID != existing.ID {
				return nil, fmt.Errorf("queued selection changed during suggestion start: %w", ErrConflict)
			}
			return s.advanceRead(ctx, repo, dir, existing, "get", 0)
		}
		applicable, checkErr := worktreeSelectionApplicableWithReader(ctx, dir, input.Snapshot, true, s.gitCommandReader())
		if checkErr != nil {
			return nil, checkErr
		}
		if !applicable {
			return nil, fmt.Errorf("queued selection changed during suggestion start: %w", ErrConflict)
		}
		expectedRevision = latest.Revision
	}
}

func validateQueuedJobReplacement(previous reviewjobs.Job, lookupErr error) error {
	if errors.Is(lookupErr, sql.ErrNoRows) {
		return nil // The immutable queued selection remains recoverable.
	}
	if lookupErr != nil {
		return lookupErr
	}
	if previous.State != reviewjobs.Failed && previous.State != reviewjobs.Cancelled && previous.State != reviewjobs.Interrupted && previous.State != reviewjobs.AwaitingProvider {
		return fmt.Errorf("queued selection already has a non-retryable suggestion job: %w", ErrConflict)
	}
	return nil
}
