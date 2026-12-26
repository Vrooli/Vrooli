package execution

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"test-genie/internal/testsqlite"
)

func TestDeletedRunHistoryBeginCompleteAreIdempotentAndFailClosed(t *testing.T) {
	db := testsqlite.Open(t)
	repo := NewSuiteExecutionRepository(db)
	ctx := context.Background()
	scope := t.TempDir()
	completedAt := time.Date(2026, 12, 14, 10, 11, 12, 13, time.UTC)

	if err := repo.BeginDeletedRun(ctx, scope, "run-a", "explicit", DeletedRunStatusFailed); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := repo.BeginDeletedRun(ctx, scope, "run-a", "explicit", DeletedRunStatusFailed); err != nil {
		t.Fatalf("repeat begin: %v", err)
	}
	if err := repo.BeginDeletedRun(ctx, scope, "run-a", "retention_policy", DeletedRunStatusFailed); err == nil {
		t.Fatal("begin with conflicting durable metadata succeeded")
	}
	if _, err := repo.ListDeletedRunsPage(ctx, scope, nil, "", "", 10); !errors.Is(err, ErrDeletedRunHistoryIncomplete) {
		t.Fatalf("list before complete error = %v, want incomplete history", err)
	}

	if err := repo.CompleteDeletedRun(ctx, scope, "run-a", completedAt); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := repo.CompleteDeletedRun(ctx, scope, "run-a", completedAt.Add(time.Hour)); err != nil {
		t.Fatalf("repeat complete: %v", err)
	}
	page, err := repo.ListDeletedRunsPage(ctx, scope, nil, "", "", 10)
	if err != nil {
		t.Fatalf("list completed history: %v", err)
	}
	if len(page.Runs) != 1 || page.Runs[0].RunID != "run-a" || page.Runs[0].Reason != "explicit" || page.Runs[0].Status != DeletedRunStatusFailed || !page.Runs[0].DeletedAt.Equal(completedAt) {
		t.Fatalf("completed pointer = %+v, want original lifecycle metadata", page.Runs)
	}
	if page.Runs[0].ArtifactScope == "" {
		t.Fatal("page omitted normalized artifact scope")
	}
	if err := repo.CompleteDeletedRun(ctx, scope, "missing", completedAt); err == nil {
		t.Fatal("complete of unknown run succeeded")
	}
}

func TestDeletedRunHistoryPagesByRunIDAndPinsStatusSnapshot(t *testing.T) {
	db := testsqlite.Open(t)
	repo := NewSuiteExecutionRepository(db)
	ctx := context.Background()
	scope := t.TempDir()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	for _, seed := range []struct{ id, status string }{
		{"a-passed", DeletedRunStatusPassed},
		{"b-failed", DeletedRunStatusFailed},
		{"c-aborted", DeletedRunStatusAborted},
		{"d-failed", DeletedRunStatusFailed},
	} {
		if err := repo.BeginDeletedRun(ctx, scope, seed.id, "explicit", seed.status); err != nil {
			t.Fatalf("begin %s: %v", seed.id, err)
		}
		if err := repo.CompleteDeletedRun(ctx, scope, seed.id, now); err != nil {
			t.Fatalf("complete %s: %v", seed.id, err)
		}
	}

	first, err := repo.ListDeletedRunsPage(ctx, scope, []string{DeletedRunStatusFailed, DeletedRunStatusFailed}, "", "", 1)
	if err != nil {
		t.Fatalf("first filtered page: %v", err)
	}
	if len(first.Runs) != 1 || first.Runs[0].RunID != "b-failed" || first.NextCursor != "b-failed" || first.SnapshotFingerprint == "" {
		t.Fatalf("first filtered page = %+v", first)
	}
	second, err := repo.ListDeletedRunsPage(ctx, scope, []string{DeletedRunStatusFailed}, first.NextCursor, first.SnapshotFingerprint, 1)
	if err != nil {
		t.Fatalf("second filtered page: %v", err)
	}
	if len(second.Runs) != 1 || second.Runs[0].RunID != "d-failed" || second.NextCursor != "" || second.SnapshotFingerprint != first.SnapshotFingerprint {
		t.Fatalf("second filtered page = %+v", second)
	}
	if _, err := repo.ListDeletedRunsPage(ctx, scope, []string{DeletedRunStatusPassed}, first.NextCursor, first.SnapshotFingerprint, 1); !errors.Is(err, ErrDeletedRunHistoryChanged) {
		t.Fatalf("status-filter drift error = %v, want changed snapshot", err)
	}
	if _, err := repo.ListDeletedRunsPage(ctx, scope, []string{DeletedRunStatusFailed}, "missing", first.SnapshotFingerprint, 1); !errors.Is(err, ErrDeletedRunCursorNotFound) {
		t.Fatalf("unknown cursor error = %v, want cursor-not-found", err)
	}

	if err := repo.BeginDeletedRun(ctx, scope, "z-failed", "explicit", DeletedRunStatusFailed); err != nil {
		t.Fatalf("begin mutation: %v", err)
	}
	if err := repo.CompleteDeletedRun(ctx, scope, "z-failed", now.Add(time.Minute)); err != nil {
		t.Fatalf("complete mutation: %v", err)
	}
	if _, err := repo.ListDeletedRunsPage(ctx, scope, []string{DeletedRunStatusFailed}, first.NextCursor, first.SnapshotFingerprint, 1); !errors.Is(err, ErrDeletedRunHistoryChanged) {
		t.Fatalf("changed-history error = %v, want changed snapshot", err)
	}
}

func TestDeletedRunHistoryIsScopedAndValidatesPageArguments(t *testing.T) {
	db := testsqlite.Open(t)
	repo := NewSuiteExecutionRepository(db)
	ctx := context.Background()
	firstScope, secondScope := t.TempDir(), t.TempDir()
	now := time.Now().UTC()

	if err := repo.BeginDeletedRun(ctx, firstScope, "same-id", "explicit", DeletedRunStatusUnknown); err != nil {
		t.Fatal(err)
	}
	if err := repo.CompleteDeletedRun(ctx, firstScope, "same-id", now); err != nil {
		t.Fatal(err)
	}
	if err := repo.BeginDeletedRun(ctx, secondScope, "same-id", "retention_policy", DeletedRunStatusPassed); err != nil {
		t.Fatalf("same run ID in another scope: %v", err)
	}
	if err := repo.CompleteDeletedRun(ctx, secondScope, "same-id", now); err != nil {
		t.Fatal(err)
	}
	first, err := repo.ListDeletedRunsPage(ctx, firstScope, nil, "", "", 10)
	if err != nil || len(first.Runs) != 1 || first.Runs[0].Status != DeletedRunStatusUnknown {
		t.Fatalf("first scoped history = %+v, err=%v", first, err)
	}
	second, err := repo.ListDeletedRunsPage(ctx, secondScope, nil, "", "", 10)
	if err != nil || len(second.Runs) != 1 || second.Runs[0].Status != DeletedRunStatusPassed {
		t.Fatalf("second scoped history = %+v, err=%v", second, err)
	}
	if first.SnapshotFingerprint == second.SnapshotFingerprint {
		t.Fatal("snapshot fingerprints for distinct artifact scopes unexpectedly match")
	}
	if _, err := repo.ListDeletedRunsPage(ctx, firstScope, nil, "", "", MaxDeletedRunHistoryPage+1); err == nil {
		t.Fatal("oversized page accepted")
	}
	if _, err := repo.ListDeletedRunsPage(ctx, firstScope, nil, "same-id", "", 1); err == nil {
		t.Fatal("cursor without snapshot accepted")
	}
	if err := repo.BeginDeletedRun(ctx, firstScope, "bad-status", "explicit", "garbage"); err == nil {
		t.Fatal("unsupported status accepted")
	}
}

func TestListIncompleteDeletedRunsReturnsOnlyPendingRowsInRunIDOrder(t *testing.T) {
	db := testsqlite.Open(t)
	repo := NewSuiteExecutionRepository(db)
	ctx := context.Background()
	scope := t.TempDir()
	now := time.Now().UTC()

	for _, runID := range []string{"pending-c", "completed-b", "pending-a"} {
		if err := repo.BeginDeletedRun(ctx, scope, runID, "explicit", DeletedRunStatusFailed); err != nil {
			t.Fatalf("begin %s: %v", runID, err)
		}
	}
	if err := repo.CompleteDeletedRun(ctx, scope, "completed-b", now); err != nil {
		t.Fatalf("complete completed-b: %v", err)
	}

	got, err := repo.ListIncompleteDeletedRuns(ctx, scope)
	if err != nil {
		t.Fatalf("list incomplete: %v", err)
	}
	if len(got) != 2 || got[0].RunID != "pending-a" || got[1].RunID != "pending-c" {
		t.Fatalf("incomplete rows = %+v, want sorted pending-a, pending-c", got)
	}
	for _, row := range got {
		if row.ArtifactScope == "" || row.Status != DeletedRunStatusFailed || row.Reason != "explicit" || !row.DeletedAt.IsZero() {
			t.Fatalf("incomplete row has unexpected metadata: %+v", row)
		}
	}
}

func TestListIncompleteDeletedRunsRejectsOverBoundRecoverySet(t *testing.T) {
	db := testsqlite.Open(t)
	repo := NewSuiteExecutionRepository(db)
	ctx := context.Background()
	scope := t.TempDir()
	for i := 0; i <= MaxIncompleteDeletedRuns; i++ {
		runID := fmt.Sprintf("run-%04d", i)
		if err := repo.BeginDeletedRun(ctx, scope, runID, "explicit", DeletedRunStatusFailed); err != nil {
			t.Fatalf("begin %s: %v", runID, err)
		}
	}
	got, err := repo.ListIncompleteDeletedRuns(ctx, scope)
	if !errors.Is(err, ErrTooManyIncompleteDeletedRuns) {
		t.Fatalf("list incomplete error = %v, want bounded-overflow error", err)
	}
	if got != nil {
		t.Fatalf("overflow returned a partial recovery batch: %d rows", len(got))
	}
}
