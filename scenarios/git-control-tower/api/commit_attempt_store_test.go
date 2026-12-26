package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"git-control-tower/internal/reviewjobs"
	"git-control-tower/internal/stagedmessages"
	_ "modernc.org/sqlite"
)

func TestConfirmedQueueReservationResumesAfterStoreReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "queue.db")
	open := func() *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		if err := ensureRepoSchema(db); err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	jobs, err := reviewjobs.New(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"head", "tail"} {
		if _, _, err := jobs.EnqueueWorktreeQueue(ctx, reviewjobs.WorktreeQueueEntry{
			ID: id, RepositoryID: "repo", JobID: "job-" + id, SnapshotDigest: "digest-" + id,
			Paths: []string{id + ".go"}, RequestKey: "request-" + id, State: reviewjobs.WorktreeQueueQueued,
		}); err != nil {
			t.Fatal(err)
		}
	}
	q, err := jobs.ListWorktreeQueue(ctx, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := jobs.UpdateWorktreeQueueEntry(ctx, "repo", "head", "head", q.Revision, reviewjobs.WorktreeQueueCommitPending, ""); err != nil {
		t.Fatal(err)
	}
	attempts, err := NewSQLiteCommitAttemptStore(db)
	if err != nil {
		t.Fatal(err)
	}
	subject := CommitQueueSubject{RepositoryID: "repo", EntryID: "head", SnapshotDigest: "digest-head"}
	for _, id := range []string{"confirmed", "uncertain"} {
		if err := attempts.Begin(ctx, CommitAttempt{
			IntentID: id, Repository: "/fixture", CandidateTree: "tree", MessageDigest: "message", Queue: &subject,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := attempts.PendingQueueCompletions(ctx, "", 50); err != nil || len(pending) != 0 {
		t.Fatalf("running attempts became eligible: %+v, %v", pending, err)
	}
	if err := attempts.Settle(ctx, "uncertain", commitAttemptUnknown, ""); err != nil {
		t.Fatal(err)
	}
	if err := attempts.Settle(ctx, "confirmed", commitAttemptCommitted, "hash"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := open()
	attempts, err = NewSQLiteCommitAttemptStore(reopened)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err = reviewjobs.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := attempts.PendingQueueCompletions(ctx, "", 50)
	if err != nil || len(pending) != 1 || pending[0].IntentID != "confirmed" || pending[0].CommitQueueSubject != subject {
		t.Fatalf("reopened completion receipt = %+v, %v", pending, err)
	}
	server := &Server{commitAttempts: attempts, stagedMessages: stagedmessages.New(jobs, nil, nil, nil)}
	server.resumeCommitQueueCompletions(ctx, "")
	server.resumeCommitQueueCompletions(ctx, "")
	q, err = jobs.ListWorktreeQueue(ctx, "repo")
	if err != nil || len(q.Entries) != 1 || q.Entries[0].ID != "tail" || q.StageDispatchEntryID != "tail" {
		t.Fatalf("reopened queue = %+v, %v", q, err)
	}
	if pending, err := attempts.PendingQueueCompletions(ctx, "", 50); err != nil || len(pending) != 0 {
		t.Fatalf("processed receipt was not acknowledged: %+v, %v", pending, err)
	}
}

func testCommitAttemptStore(t *testing.T) *SQLiteCommitAttemptStore {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := ensureRepoSchema(db); err != nil {
		t.Fatal(err)
	}
	store, err := NewSQLiteCommitAttemptStore(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCommitAttemptPersistsIntentAndSettlesExactlyOnce(t *testing.T) {
	ctx := context.Background()
	store := testCommitAttemptStore(t)
	attempt := CommitAttempt{IntentID: "intent-1", Repository: "/repo", BaseHead: "head-1", CandidateTree: "tree-1", MessageDigest: "sha256:digest"}
	if err := store.Begin(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, attempt.IntentID)
	if err != nil || got.State != commitAttemptRunning || got.CandidateTree != attempt.CandidateTree || got.MessageDigest != attempt.MessageDigest {
		t.Fatalf("running attempt = %#v, %v", got, err)
	}
	if err := store.Begin(ctx, attempt); !errors.Is(err, ErrCommitAttemptConflict) {
		t.Fatalf("replay should not launch a second mutation: %v", err)
	}
	if err := store.Settle(ctx, attempt.IntentID, commitAttemptCommitted, "commit-1"); err != nil {
		t.Fatal(err)
	}
	if err := store.Settle(ctx, attempt.IntentID, commitAttemptCommitted, "commit-1"); err != nil {
		t.Fatalf("identical settlement should be idempotent: %v", err)
	}
	got, err = store.Get(ctx, attempt.IntentID)
	if err != nil || got.State != commitAttemptCommitted || got.CommitHash != "commit-1" {
		t.Fatalf("settled attempt = %#v, %v", got, err)
	}
	if err := store.Settle(ctx, attempt.IntentID, commitAttemptUnknown, ""); !errors.Is(err, ErrCommitAttemptConflict) {
		t.Fatalf("terminal outcome changed after settlement: %v", err)
	}
}

func TestCommitAttemptTerminalLifecycleIsReplaySafeAndImmutable(t *testing.T) {
	ctx := t.Context()
	for _, terminal := range []struct {
		state string
		hash  string
	}{
		{state: commitAttemptCommitted, hash: "commit-hash"},
		{state: commitAttemptFailed},
		{state: commitAttemptUnknown},
	} {
		t.Run(terminal.state, func(t *testing.T) {
			store := testCommitAttemptStore(t)
			attempt := CommitAttempt{IntentID: "terminal-" + terminal.state, Repository: "/fixture", CandidateTree: "tree", MessageDigest: "sha256:digest"}
			if err := store.Begin(ctx, attempt); err != nil {
				t.Fatal(err)
			}
			if err := store.Settle(ctx, attempt.IntentID, terminal.state, terminal.hash); err != nil {
				t.Fatalf("first terminal settlement: %v", err)
			}
			if err := store.Settle(ctx, attempt.IntentID, terminal.state, terminal.hash); err != nil {
				t.Fatalf("exact terminal replay should be idempotent: %v", err)
			}
			if err := store.Settle(ctx, attempt.IntentID, commitAttemptUnknown, "different-hash"); !errors.Is(err, ErrCommitAttemptConflict) {
				t.Fatalf("conflicting terminal transition = %v, want ErrCommitAttemptConflict", err)
			}
			got, err := store.Get(ctx, attempt.IntentID)
			if err != nil || got.State != terminal.state || got.CommitHash != terminal.hash {
				t.Fatalf("terminal receipt changed after replay: %#v, %v", got, err)
			}
		})
	}
}

func TestCommitAttemptUnknownOutcomeIsDurableWithoutMessageText(t *testing.T) {
	ctx := context.Background()
	store := testCommitAttemptStore(t)
	attempt := CommitAttempt{IntentID: "intent-unknown", Repository: "/repo", CandidateTree: "tree-2", MessageDigest: "sha256:only-digest"}
	if err := store.Begin(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	if err := store.Settle(ctx, attempt.IntentID, commitAttemptUnknown, ""); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, attempt.IntentID)
	if err != nil || got.State != commitAttemptUnknown || got.CommitHash != "" || got.MessageDigest != attempt.MessageDigest {
		t.Fatalf("unknown attempt = %#v, %v", got, err)
	}
}

func TestCommitAttemptStoreMigratesLegacyTelemetryColumns(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE git_commit_attempts (
		intent_id TEXT PRIMARY KEY, repository TEXT NOT NULL, base_head TEXT NOT NULL DEFAULT '',
		candidate_tree TEXT NOT NULL, message_digest TEXT NOT NULL, amend INTEGER NOT NULL DEFAULT 0,
		state TEXT NOT NULL, commit_hash TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewSQLiteCommitAttemptStore(db)
	if err != nil {
		t.Fatal(err)
	}
	attempt := CommitAttempt{IntentID: "legacy-telemetry", Repository: "/repo", CandidateTree: "tree", MessageDigest: "sha256:digest"}
	if err := store.Begin(context.Background(), attempt); err != nil {
		t.Fatal(err)
	}
	outcome := CommitAttemptOutcome{ErrorCode: "commit_outcome_unknown", FailureStage: "git_mutation", SafeSummary: "Inspect history before retrying.", MutationMS: 17}
	if err := store.Settle(context.Background(), attempt.IntentID, commitAttemptUnknown, "", outcome); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), attempt.IntentID)
	if err != nil || got.ErrorCode != outcome.ErrorCode || got.FailureStage != outcome.FailureStage || got.SafeSummary != outcome.SafeSummary || got.MutationMS != outcome.MutationMS {
		t.Fatalf("migrated attempt telemetry = %#v, %v", got, err)
	}
}

func TestCreateCommitPersistsAttemptBeforeAndAfterGitMutation(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-commit-success", Message: "fix: commit safely",
	})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("commit result = %#v, %v", result, err)
	}
	attempt, err := store.Get(ctx, "intent-commit-success")
	if err != nil || attempt.State != commitAttemptCommitted || attempt.CommitHash != result.Hash || attempt.CandidateTree == "" {
		t.Fatalf("persisted commit attempt = %#v, %v", attempt, err)
	}
}

func TestCreateCommitSettlesConfirmedAttemptWhenCallerDisconnects(t *testing.T) {
	ctx, cancel := context.WithCancel(authorizedHumanContext())
	defer cancel()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	result, err := CreateCommit(ctx, CommitDeps{
		Git: git, RepoDir: "/fake/repo", Attempts: store,
		AfterMutation: func(context.Context, string) error {
			cancel()
			return nil
		},
	}, CommitRequest{IntentID: "intent-disconnected", Message: "fix: retain confirmed outcome"})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("confirmed commit result = %#v, %v", result, err)
	}
	attempt, err := store.Get(t.Context(), "intent-disconnected")
	if err != nil || attempt.State != commitAttemptCommitted || attempt.CommitHash != result.Hash || git.CommitCount != 1 {
		t.Fatalf("settlement after disconnect = %#v, %v; commit calls = %d", attempt, err, git.CommitCount)
	}
}

func TestCreateCommitRequiresCommittedTreeToMatchFrozenCandidate(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	git.CommitTreeOverride = "unexpected-tree"
	_, err := CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-tree-mismatch", Message: "fix: preserve reviewed tree",
	})
	if !errors.Is(err, ErrCommitOutcomeUnknown) {
		t.Fatalf("tree mismatch error = %v, want outcome unknown", err)
	}
	if git.CommitCount != 1 {
		t.Fatalf("fake Git commits = %d, want one simulated commit", git.CommitCount)
	}
	attempt, readErr := store.Get(ctx, "intent-tree-mismatch")
	if readErr != nil || attempt.State != commitAttemptUnknown || attempt.CommitHash != "" {
		t.Fatalf("mismatched commit attempt = %#v, %v", attempt, readErr)
	}
}

func TestCreateCommitAttemptBindsResolvedAmendNoEditMessage(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	git.Branch.Upstream = "origin/main"
	git.Branch.Ahead = 1
	git.LastCommitMsg = "feat: amend prior change"
	result, err := CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-amend-no-edit", Amend: true,
	})
	if err != nil || result == nil || !result.Success || result.Message != git.LastCommitMsg {
		t.Fatalf("amend no-edit result = %#v, %v", result, err)
	}
	attempt, err := store.Get(ctx, "intent-amend-no-edit")
	wantDigest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(git.LastCommitMsg)))
	if err != nil || attempt.MessageDigest != wantDigest {
		t.Fatalf("attempt message digest = %q, %v; want digest of resolved message", attempt.MessageDigest, err)
	}
}

func TestCreateCommitKeepsAttemptUnknownWhenCommittedTreeCannotBeRead(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	git.CommitTreeError = errors.New("simulated post-commit identity read failure")
	_, err := CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-tree-unavailable", Message: "fix: retain uncertainty",
	})
	if !errors.Is(err, ErrCommitOutcomeUnknown) {
		t.Fatalf("tree read error = %v, want outcome unknown", err)
	}
	attempt, readErr := store.Get(ctx, "intent-tree-unavailable")
	if readErr != nil || attempt.State != commitAttemptUnknown {
		t.Fatalf("unreadable tree attempt = %#v, %v", attempt, readErr)
	}
}

func TestCreateCommitPersistsUnknownAttemptAfterGitError(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	git.CommitError = errors.New("simulated lost commit acknowledgement")
	_, err := CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-commit-unknown", Message: "fix: reconcile later",
	})
	if !errors.Is(err, ErrCommitOutcomeUnknown) {
		t.Fatalf("commit error = %v", err)
	}
	attempt, readErr := store.Get(ctx, "intent-commit-unknown")
	if readErr != nil || attempt.State != commitAttemptUnknown || attempt.ErrorCode != "commit_outcome_unknown" || attempt.FailureStage != "git_mutation_or_result_readback" || attempt.SafeSummary == "" {
		t.Fatalf("persisted uncertain attempt = %#v, %v", attempt, readErr)
	}
}

func TestCreateCommitRefusesAlreadyRecordedAttemptBeforeGitMutation(t *testing.T) {
	ctx := authorizedHumanContext()
	store := testCommitAttemptStore(t)
	git := NewFakeGitRunner().AddStagedFile("file.go")
	message := "fix: do not duplicate"
	tree, err := git.WriteTree(ctx, "/fake/repo")
	if err != nil {
		t.Fatal(err)
	}
	storeHash := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(message)))
	if err := store.Begin(ctx, CommitAttempt{
		IntentID: "intent-already-recorded", Repository: "/fake/repo", CandidateTree: tree, MessageDigest: storeHash,
	}); err != nil {
		t.Fatal(err)
	}
	_, err = CreateCommit(ctx, CommitDeps{Git: git, RepoDir: "/fake/repo", Attempts: store}, CommitRequest{
		IntentID: "intent-already-recorded", Message: message,
	})
	if !errors.Is(err, ErrCommitAttemptConflict) {
		t.Fatalf("duplicate attempt error = %v", err)
	}
	if git.CallCount("Commit") != 0 {
		t.Fatalf("duplicate attempt started %d Git commits", git.CallCount("Commit"))
	}
}
