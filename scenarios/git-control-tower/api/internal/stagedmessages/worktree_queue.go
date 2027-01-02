package stagedmessages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"git-control-tower/internal/reviewjobs"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func protoQueueEntry(e reviewjobs.WorktreeQueueEntry) *v1.WorktreeSuggestionQueueEntry {
	state := v1.WorktreeSuggestionQueueState(e.State)
	if e.State == reviewjobs.WorktreeQueueAwaitingUnstage {
		state = v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_AWAITING_UNSTAGE
	}
	var suggestionObserved int64
	if observed, err := time.Parse(time.RFC3339Nano, e.SuggestionObservedAt); err == nil {
		suggestionObserved = observed.UnixNano()
	}
	return &v1.WorktreeSuggestionQueueEntry{Id: e.ID, RepositoryId: e.RepositoryID, JobId: e.JobID, SnapshotDigest: e.SnapshotDigest, Paths: append([]string(nil), e.Paths...), Mode: v1.StagedMessageMode(e.Mode), RequestKey: e.RequestKey, Sequence: e.Sequence, State: state, FailureReason: e.FailureReason, CreatedAt: e.CreatedAt.UTC().Format(timeFormat), UpdatedAt: e.UpdatedAt.UTC().Format(timeFormat), SelectionSource: v1.WorktreeSelectionSource(e.SelectionSource), SelectionId: e.SelectionID, BackgroundStageAuthorized: e.StageAuthorizedBy != "", SuggestionStatus: e.SuggestionStatus, SuggestionObservedUnixNanos: suggestionObserved}
}

func protoQueue(q reviewjobs.WorktreeQueue) *v1.WorktreeSuggestionQueue {
	out := &v1.WorktreeSuggestionQueue{RepositoryId: q.RepositoryID, Revision: q.Revision, StageDispatchEntryId: q.StageDispatchEntryID}
	for _, e := range q.Entries {
		out.Entries = append(out.Entries, protoQueueEntry(e))
	}
	return out
}

func (s *Service) ListWorktreeQueue(ctx context.Context, repo string) (*v1.WorktreeSuggestionQueue, error) {
	q, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return nil, err
	}
	return protoQueue(q), nil
}

// RecordStagedQueueSelections settles captures covered by a successful stage
// operation. The caller holds the repository mutation lock. The index must
// still match each capture before it can move to staged.
func (s *Service) RecordStagedQueueSelections(ctx context.Context, repo, dir string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	staged := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		staged[path] = struct{}{}
	}
	var conflicts int
	for {
		queue, err := s.store.ListWorktreeQueue(ctx, repo)
		if err != nil {
			return err
		}
		entry := findWorktreeQueueEntry(queue.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
			return entry.State == reviewjobs.WorktreeQueueQueued && len(entry.Paths) != 0 && allPathsIncluded(entry.Paths, staged)
		})
		if entry == nil {
			return nil
		}
		state, reason, err := s.validateQueueTransition(ctx, repo, dir, entry.ID, reviewjobs.WorktreeQueueStaged, "")
		if err != nil {
			return err
		}
		_, _, err = s.store.UpdateWorktreeQueueEntry(ctx, repo, entry.ID, queue.Entries[0].ID, queue.Revision, state, reason)
		if err == nil {
			conflicts = 0
			continue
		}
		if conflicts == 3 || !errors.Is(err, reviewjobs.ErrQueueConflict) {
			return err
		}
		conflicts++
	}
}

// CommitCandidate returns the immutable selection owned by the active
// queue head when all its paths are staged. Commit previews use these paths so
// later queued selections can be staged without changing the reviewed head.
func (s *Service) CommitCandidate(ctx context.Context, repo string, stagedPaths []string) (QueueCommitAdmission, error) {
	queue, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return QueueCommitAdmission{}, err
	}
	if len(queue.Entries) == 0 {
		return QueueCommitAdmission{}, nil
	}
	head := queue.Entries[0]
	if head.State != reviewjobs.WorktreeQueueStaged && head.State != reviewjobs.WorktreeQueueCommitPending {
		return QueueCommitAdmission{}, nil
	}
	staged := make(map[string]struct{}, len(stagedPaths))
	for _, path := range stagedPaths {
		staged[path] = struct{}{}
	}
	if len(head.Paths) == 0 || !allPathsIncluded(head.Paths, staged) {
		return QueueCommitAdmission{}, nil
	}
	return QueueCommitAdmission{EntryID: head.ID, SnapshotDigest: head.SnapshotDigest, Paths: slices.Clone(head.Paths)}, nil
}

// QueueCommitAdmission binds the reserved head to the private candidate index.
// Its zero value represents a commit outside the queue.
type QueueCommitAdmission struct {
	EntryID        string
	SnapshotDigest string
	Paths          []string
}

// AdmitQueueCommit checks the reserved head and the stage-0 index together.
func (s *Service) AdmitQueueCommit(ctx context.Context, repo, dir string, stagedPaths []string) (QueueCommitAdmission, error) {
	queue, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return QueueCommitAdmission{}, err
	}
	if len(queue.Entries) == 0 {
		return QueueCommitAdmission{}, nil
	}
	staged := make(map[string]struct{}, len(stagedPaths))
	for _, path := range stagedPaths {
		staged[path] = struct{}{}
	}
	if queue.Entries[0].State == reviewjobs.WorktreeQueueCommitPending {
		entry := queue.Entries[0]
		snapshotEntry, snapshot, snapshotErr := s.worktreeQueueSnapshot(ctx, repo, entry.ID)
		if snapshotErr != nil {
			return QueueCommitAdmission{}, snapshotErr
		}
		if len(entry.Paths) == 0 || !allPathsIncluded(entry.Paths, staged) {
			return QueueCommitAdmission{}, fmt.Errorf("reserved queue head is no longer fully staged: %w", ErrConflict)
		}
		matches, verifyErr := worktreeSelectionStagedApplicableWithReader(ctx, dir, snapshot, s.gitCommandReader())
		if verifyErr != nil {
			return QueueCommitAdmission{}, verifyErr
		}
		if !matches || snapshotEntry.ID != entry.ID || snapshotEntry.SnapshotDigest != entry.SnapshotDigest {
			return QueueCommitAdmission{}, fmt.Errorf("reserved queue head no longer matches the Git index: %w", ErrConflict)
		}
		if !samePathSet(entry.Paths, staged) {
			if err := s.validateCommitPendingTail(ctx, repo, dir, queue.Entries[1:], entry.Paths, staged); err != nil {
				return QueueCommitAdmission{}, err
			}
		}
		return QueueCommitAdmission{EntryID: entry.ID, SnapshotDigest: entry.SnapshotDigest, Paths: slices.Clone(entry.Paths)}, nil
	}
	for index, entry := range queue.Entries {
		stagedCount := 0
		for _, path := range entry.Paths {
			if _, ok := staged[path]; ok {
				stagedCount++
			}
		}
		if stagedCount == 0 {
			continue
		}
		if index != 0 || stagedCount != len(entry.Paths) {
			return QueueCommitAdmission{}, fmt.Errorf("staged files overlap an unresolved queued selection: %w", ErrConflict)
		}
		return QueueCommitAdmission{}, fmt.Errorf("queue head must be reserved before its staged files can be committed: %w", ErrConflict)
	}
	return QueueCommitAdmission{}, nil
}

// RevalidateQueueCommit checks the original head after checks ran outside the
// repository lock. Tail changes are permitted by the ordinary admission rules.
func (s *Service) RevalidateQueueCommit(ctx context.Context, repo, dir string, stagedPaths []string, expected QueueCommitAdmission) error {
	current, err := s.AdmitQueueCommit(ctx, repo, dir, stagedPaths)
	if err != nil {
		return err
	}
	if current.EntryID != expected.EntryID || current.SnapshotDigest != expected.SnapshotDigest || !slices.Equal(current.Paths, expected.Paths) {
		return fmt.Errorf("reserved commit subject changed while checks ran: %w", ErrConflict)
	}
	return nil
}

// CompleteQueueCommit records the exact admission after the commit owner has
// verified the committed tree, reconciled the index, and settled the attempt.
func (s *Service) CompleteQueueCommit(ctx context.Context, repo, entryID, snapshotDigest string) error {
	if entryID == "" || snapshotDigest == "" {
		return fmt.Errorf("a reserved commit subject is required: %w", ErrConflict)
	}
	// An independent tail can be admitted between the read and revision CAS.
	// Re-read the head before each retry so no retry can retire another entry.
	for range 4 {
		queue, err := s.store.ListWorktreeQueue(ctx, repo)
		if err != nil {
			return err
		}
		if len(queue.Entries) == 0 || queue.Entries[0].ID != entryID {
			return nil
		}
		head := queue.Entries[0]
		if head.SnapshotDigest != snapshotDigest || head.State != reviewjobs.WorktreeQueueCommitPending {
			return fmt.Errorf("reserved commit subject changed before queue settlement: %w", ErrConflict)
		}
		_, _, err = s.store.RetireWorktreeQueueHead(ctx, repo, head.ID, queue.Revision, reviewjobs.WorktreeQueueDispositionCommitted)
		if !errors.Is(err, reviewjobs.ErrQueueConflict) {
			return err
		}
	}
	return fmt.Errorf("queue could not settle the confirmed commit: %w", ErrConflict)
}

// validateCommitPendingTail allows later queued selections to be staged while
// a frozen queue head is in precommit. Every extra index path must belong to a
// complete, immutable later selection; arbitrary staged files remain blocked.
func stagedCommitPendingTail(tail []reviewjobs.WorktreeQueueEntry, headPaths []string, staged map[string]struct{}) ([]reviewjobs.WorktreeQueueEntry, error) {
	head := make(map[string]struct{}, len(headPaths))
	for _, path := range headPaths {
		head[path] = struct{}{}
	}
	owned := make(map[string]string)
	var selected []reviewjobs.WorktreeQueueEntry
	for _, entry := range tail {
		stagedCount := 0
		for _, path := range entry.Paths {
			if _, ok := staged[path]; ok {
				stagedCount++
			}
		}
		if stagedCount == 0 {
			continue
		}
		if entry.State != reviewjobs.WorktreeQueueQueued && entry.State != reviewjobs.WorktreeQueueStaged {
			return nil, fmt.Errorf("later queued selection is not eligible to remain staged: %w", ErrConflict)
		}
		if stagedCount != len(entry.Paths) {
			return nil, fmt.Errorf("later queued selection is only partially staged: %w", ErrConflict)
		}
		for _, path := range entry.Paths {
			if _, overlaps := head[path]; overlaps {
				return nil, fmt.Errorf("queued selections overlap a reserved commit path: %w", ErrConflict)
			}
			if previous, duplicate := owned[path]; duplicate && previous != entry.ID {
				return nil, fmt.Errorf("staged path belongs to multiple queued selections: %w", ErrConflict)
			}
			owned[path] = entry.ID
		}
		selected = append(selected, entry)
	}
	for path := range staged {
		if _, isHead := head[path]; isHead {
			continue
		}
		if _, isOwned := owned[path]; !isOwned {
			return nil, fmt.Errorf("staged paths include content outside queued selections: %w", ErrConflict)
		}
	}
	return selected, nil
}

func (s *Service) validateCommitPendingTail(ctx context.Context, repo, dir string, tail []reviewjobs.WorktreeQueueEntry, headPaths []string, staged map[string]struct{}) error {
	selected, err := stagedCommitPendingTail(tail, headPaths, staged)
	if err != nil {
		return err
	}
	for _, entry := range selected {
		stored, snapshot, err := s.worktreeQueueSnapshot(ctx, repo, entry.ID)
		if err != nil {
			return err
		}
		matches, err := worktreeSelectionStagedApplicableWithReader(ctx, dir, snapshot, s.gitCommandReader())
		if err != nil {
			return err
		}
		if !matches || stored.ID != entry.ID {
			return fmt.Errorf("later queued selection no longer matches the Git index: %w", ErrConflict)
		}
	}
	return nil
}

func allPathsIncluded(paths []string, included map[string]struct{}) bool {
	for _, path := range paths {
		if _, ok := included[path]; !ok {
			return false
		}
	}
	return true
}

func samePathSet(paths []string, included map[string]struct{}) bool {
	if len(paths) != len(included) || !allPathsIncluded(paths, included) {
		return false
	}
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if _, duplicate := seen[path]; duplicate {
			return false
		}
		seen[path] = struct{}{}
	}
	return true
}

func (s *Service) EnqueueWorktreeQueue(ctx context.Context, repo string, req *v1.EnqueueWorktreeSuggestionRequest) (*v1.WorktreeSuggestionQueueEntry, error) {
	if req == nil || req.RepositoryId != repo || strings.TrimSpace(req.RequestKey) == "" {
		return nil, fmt.Errorf("repository and request key are required")
	}
	entry, err := s.queueEntryForJob(ctx, repo, req.JobId, req.SnapshotDigest, req.Paths, req.Mode, req.RequestKey)
	if err != nil {
		return nil, err
	}
	entry, _, err = s.store.EnqueueWorktreeQueue(ctx, entry)
	if err != nil {
		return nil, err
	}
	return protoQueueEntry(entry), nil
}

func (s *Service) queueEntryForJob(ctx context.Context, repo, jobID, digest string, paths []string, mode v1.StagedMessageMode, requestKey string) (reviewjobs.WorktreeQueueEntry, error) {
	job, err := s.store.Get(ctx, jobID)
	if err != nil {
		return reviewjobs.WorktreeQueueEntry{}, err
	}
	if job.Operation != operation || job.RepositoryID != repo {
		return reviewjobs.WorktreeQueueEntry{}, ErrNotFound
	}
	input, err := decodeDraftInput([]byte(job.InputJSON))
	if err != nil {
		return reviewjobs.WorktreeQueueEntry{}, err
	}
	if !input.matchesWorktreeDigest(digest) || normalizeInputMode(input) != normalizeMode(mode) || job.IdempotencyKey != "worktree-staged-message:"+repo+":"+requestKey {
		return reviewjobs.WorktreeQueueEntry{}, ErrConflict
	}
	manifest := worktreeSnapshotPaths(input.Snapshot)
	sort.Strings(manifest)
	if !sameWorktreePathSet(manifest, paths) {
		return reviewjobs.WorktreeQueueEntry{}, ErrConflict
	}
	entryID, err := s.generateID("worktree-queue-")
	if err != nil {
		return reviewjobs.WorktreeQueueEntry{}, err
	}
	return reviewjobs.WorktreeQueueEntry{ID: entryID, RepositoryID: repo, JobID: job.ID, SnapshotDigest: digest, Paths: manifest, Mode: int32(normalizeMode(mode)), RequestKey: requestKey}, nil
}

func (s *Service) UpdateWorktreeQueue(ctx context.Context, repo, dir string, req *v1.UpdateWorktreeSuggestionQueueEntryRequest) (*v1.WorktreeSuggestionQueueMutationResponse, error) {
	if req == nil || req.RepositoryId != repo {
		return nil, fmt.Errorf("repository id is required")
	}
	var q reviewjobs.WorktreeQueue
	var e *reviewjobs.WorktreeQueueEntry
	var err error
	if req.State == v1.WorktreeSuggestionQueueState_WORKTREE_SUGGESTION_QUEUE_STATE_UNSPECIFIED {
		replacement, replaceErr := s.queueEntryForJob(ctx, repo, req.ReplacementJobId, req.ReplacementSnapshotDigest, req.ReplacementPaths, req.ReplacementMode, req.ReplacementRequestKey)
		if replaceErr != nil {
			return nil, replaceErr
		}
		q, e, err = s.store.ReplaceWorktreeQueueEntry(ctx, repo, req.EntryId, req.ExpectedRevision, replacement)
	} else {
		target := reviewjobs.WorktreeQueueState(req.State)
		failureReason := req.FailureReason
		target, failureReason, err = s.validateQueueTransition(ctx, repo, dir, req.EntryId, target, failureReason)
		if err != nil {
			return nil, err
		}
		q, e, err = s.store.UpdateWorktreeQueueEntry(ctx, repo, req.EntryId, req.ExpectedHeadEntryId, req.ExpectedRevision, target, failureReason)
	}
	if err != nil {
		return nil, err
	}
	return &v1.WorktreeSuggestionQueueMutationResponse{Queue: protoQueue(q), ChangedEntry: protoQueueEntry(*e)}, nil
}

// worktreeQueueSnapshot resolves the immutable snapshot owned by a queue row.
// Rows can be backed by either a saved captured selection or a suggestion job;
// state transitions must validate both forms against the same manifest.
func (s *Service) worktreeQueueSnapshot(ctx context.Context, repo, id string) (reviewjobs.WorktreeQueueEntry, *v1.StagedMessageSnapshot, error) {
	queue, err := s.store.ListWorktreeQueue(ctx, repo)
	if err != nil {
		return reviewjobs.WorktreeQueueEntry{}, nil, err
	}
	entry := findWorktreeQueueEntry(queue.Entries, func(entry reviewjobs.WorktreeQueueEntry) bool {
		return entry.ID == id
	})
	if entry != nil {
		input, err := s.queueEntryInput(ctx, repo, entry)
		if err != nil {
			return reviewjobs.WorktreeQueueEntry{}, nil, err
		}
		if !input.matchesWorktreeDigest(entry.SnapshotDigest) {
			return reviewjobs.WorktreeQueueEntry{}, nil, fmt.Errorf("queue entry has no matching immutable snapshot: %w", ErrConflict)
		}
		if !sameWorktreePaths(input.Snapshot, entry.Paths) {
			return reviewjobs.WorktreeQueueEntry{}, nil, fmt.Errorf("queue entry paths do not match its immutable snapshot: %w", ErrConflict)
		}
		return *entry, input.Snapshot, nil
	}
	return reviewjobs.WorktreeQueueEntry{}, nil, ErrNotFound
}

func (s *Service) RetireWorktreeQueueHead(ctx context.Context, repo, dir string, req *v1.RetireWorktreeSuggestionQueueHeadRequest) (*v1.WorktreeSuggestionQueueMutationResponse, error) {
	if req == nil || req.RepositoryId != repo {
		return nil, fmt.Errorf("repository id is required")
	}
	if reviewjobs.WorktreeQueueDisposition(req.Disposition) == reviewjobs.WorktreeQueueDispositionCommitted {
		entry, snapshot, err := s.worktreeQueueSnapshot(ctx, repo, req.ExpectedHeadEntryId)
		if err != nil {
			return nil, err
		}
		if entry.State != reviewjobs.WorktreeQueueCommitPending {
			return nil, fmt.Errorf("only a reserved queue head can be committed: %w", ErrConflict)
		}
		committed, err := worktreeSelectionCommittedAtHeadWithReader(ctx, dir, snapshot, s.gitCommandReader())
		if err != nil {
			return nil, err
		}
		if !committed {
			q, e, err := s.store.UpdateWorktreeQueueEntry(ctx, repo, req.ExpectedHeadEntryId, req.ExpectedHeadEntryId, req.ExpectedRevision,
				reviewjobs.WorktreeQueueStale,
				"The commit completed without the exact saved file versions. Review this selection before staging or removing it.",
			)
			if err != nil {
				return nil, err
			}
			return &v1.WorktreeSuggestionQueueMutationResponse{Queue: protoQueue(q), ChangedEntry: protoQueueEntry(*e)}, nil
		}
	}
	q, e, err := s.store.RetireWorktreeQueueHead(ctx, repo, req.ExpectedHeadEntryId, req.ExpectedRevision, reviewjobs.WorktreeQueueDisposition(req.Disposition))
	if err != nil {
		return nil, err
	}
	return &v1.WorktreeSuggestionQueueMutationResponse{Queue: protoQueue(q), ChangedEntry: protoQueueEntry(*e)}, nil
}

func (s *Service) RemoveWorktreeQueueEntry(ctx context.Context, repo string, req *v1.RemoveWorktreeSuggestionQueueEntryRequest) (*v1.WorktreeSuggestionQueueMutationResponse, error) {
	if req == nil || req.RepositoryId != repo {
		return nil, fmt.Errorf("repository id is required")
	}
	q, e, err := s.store.RemoveWorktreeQueueEntry(ctx, repo, req.EntryId, req.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	return &v1.WorktreeSuggestionQueueMutationResponse{Queue: protoQueue(q), ChangedEntry: protoQueueEntry(*e)}, nil
}

const timeFormat = "2006-01-02T15:04:05.999999999Z07:00"

func (input DraftInput) matchesWorktreeDigest(digest string) bool {
	return input.WorktreeCapture && input.Snapshot != nil && input.Snapshot.Digest == digest
}

func (s *Service) queueEntryInput(ctx context.Context, repo string, entry *reviewjobs.WorktreeQueueEntry) (DraftInput, error) {
	var input DraftInput
	var err error
	if entry.SelectionPayload != "" {
		input, err = decodeDraftInput([]byte(entry.SelectionPayload))
	} else if entry.JobID != "" {
		var job reviewjobs.Job
		job, err = s.store.Get(ctx, entry.JobID)
		if err == nil && (job.Operation != operation || job.RepositoryID != repo) {
			err = ErrNotFound
		}
		if err == nil {
			input, err = decodeDraftInput([]byte(job.InputJSON))
		}
	} else {
		err = ErrNotFound
	}

	return input, err
}

func (s *Service) validateQueueTransition(ctx context.Context, repo, dir, entryID string, target reviewjobs.WorktreeQueueState, failureReason string) (reviewjobs.WorktreeQueueState, string, error) {
	var err error
	if slices.Contains([]reviewjobs.WorktreeQueueState{reviewjobs.WorktreeQueueStaged, reviewjobs.WorktreeQueueCommitPending, reviewjobs.WorktreeQueueQueued}, target) {
		entry, snapshot, snapshotErr := s.worktreeQueueSnapshot(ctx, repo, entryID)
		if snapshotErr != nil {
			return target, failureReason, snapshotErr
		}
		var matches bool
		switch target {
		case reviewjobs.WorktreeQueueStaged, reviewjobs.WorktreeQueueCommitPending:
			matches, err = worktreeSelectionStagedApplicableWithReader(ctx, dir, snapshot, s.gitCommandReader())
		case reviewjobs.WorktreeQueueQueued:
			if entry.State == reviewjobs.WorktreeQueueStaged {
				stillStaged, err := worktreeSelectionStagedApplicableWithReader(ctx, dir, snapshot, s.gitCommandReader())
				if err != nil {
					return target, failureReason, err
				}
				if stillStaged {
					return entry.State, entry.FailureReason, nil
				}
			}
			matches, err = worktreeSelectionUnstagedApplicableWithReader(ctx, dir, snapshot, s.gitCommandReader())
		}
		if err != nil {
			return target, failureReason, err
		}
		if !matches {
			if target == reviewjobs.WorktreeQueueCommitPending {
				return target, failureReason, fmt.Errorf("queue state does not match the current Git index for %q: %w", entry.ID, ErrConflict)
			}
			target = reviewjobs.WorktreeQueueStale
			failureReason = "The saved file versions no longer match the Git index. Review the files and stage the current versions or remove this selection."
		}
	}

	return target, failureReason, nil
}
