package restores

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/scheduletest"
	_ "modernc.org/sqlite"
)

func TestRemoveScratchTreeRejectsPathOutsideDBMContract(t *testing.T) {
	root := t.TempDir()
	keep := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(keep, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeScratchTree(root, t.Context().Err); err == nil {
		t.Fatal("removeScratchTree accepted an arbitrary directory")
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "preserve" {
		t.Fatalf("outside path changed: data=%q err=%v", data, err)
	}
}

func TestRemoveScratchTreeUnlinksButDoesNotFollowSymlinks(t *testing.T) {
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outside, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	scratch := filepath.Join(parent, "dbm-verify-test-target-123")
	if err := os.Mkdir(scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(scratch, "outside-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if err := removeScratchTree(scratch, t.Context().Err); err != nil {
		t.Fatalf("removeScratchTree: %v", err)
	}
	if _, err := os.Lstat(scratch); !os.IsNotExist(err) {
		t.Fatalf("scratch tree remains: %v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "preserve" {
		t.Fatalf("symlink target changed: data=%q err=%v", data, err)
	}
}

func TestReconcileVerifyScratchRequiresOwnerProofAndExclusiveLease(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "restores.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, Schema()); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Time{})
	repo := NewSQLiteRepository(db, clock)
	svc := &service{deps: Deps{Destinations: anywhere{},
		Repo: repo, Clock: clock, VerifyScratchRoot: t.TempDir(), RemoveAll: removeScratchTree,
	}}
	reconcile := func() {
		t.Helper()
		if err := svc.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		svc.cleanup.Wait()
	}

	type candidate struct {
		id      string
		scratch verifyScratch
	}
	create := func(stored, ready, hold bool) candidate {
		t.Helper()
		id := uuid.NewString()
		if stored {
			if _, err := repo.CreateRestore(ctx, Restore{ID: id, Mode: ModeVerify, Status: RestoreVerifying}); err != nil {
				t.Fatal(err)
			}
		}
		scratch, err := svc.newVerifyScratch(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scratch.payload, "verified.sqlite"), []byte("test payload"), 0o600); err != nil {
			t.Fatal(err)
		}
		if ready {
			if err := scratch.markCleanupReady(id); err != nil {
				t.Fatal(err)
			}
		}
		if !hold {
			scratch.release()
		}
		return candidate{id: id, scratch: scratch}
	}
	assertScratch := func(item candidate, present bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(item.scratch.payload, "verified.sqlite"))
		if (present && err != nil) || (!present && !errors.Is(err, os.ErrNotExist)) {
			t.Fatalf("scratch %s expected present=%t, got %v", item.id, present, err)
		}
	}
	assertStatus := func(item candidate, want RestoreStatus) {
		t.Helper()
		rec, err := repo.GetRestore(ctx, item.id)
		if err != nil || rec.Status != want || !rec.LastVerifiedAt.IsZero() {
			t.Fatalf("restore %s reconciled to %q, %v, want %q with no verified time", item.id, rec.Status, err, want)
		}
	}
	stale := create(true, true, false)
	active := create(true, true, true)
	t.Cleanup(active.scratch.release)
	incomplete := create(true, false, false)
	orphaned := create(true, false, false)
	writer := exec.Command("sleep", "60")
	if err := writer.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = writer.Wait(); close(ended) }()
	t.Cleanup(func() { _ = writer.Process.Kill() })
	svc.verifyWriters = func(_ context.Context, id string) ([]int, error) {
		switch id {
		case incomplete.id:
			return nil, errors.New("processes can't be observed here")
		case orphaned.id:
			select {
			case <-ended:
			default:
				return []int{writer.Process.Pid}, nil
			}
		}
		return nil, nil
	}
	unowned := create(false, true, false)
	retry := create(true, true, false)
	svc.deps.RemoveAll = func(path string, free func() error) error {
		if path == retry.scratch.payload {
			return errors.New("planted cleanup failure")
		}
		return removeScratchTree(path, free)
	}

	reconcile()
	assertScratch(stale, false)
	assertStatus(stale, RestoreFailed)
	assertScratch(active, true)
	assertStatus(active, RestoreVerifying)
	assertScratch(incomplete, true)
	assertStatus(incomplete, RestoreFailed)
	assertScratch(orphaned, false)
	assertStatus(orphaned, RestoreFailed)
	select {
	case <-ended:
	default:
		t.Fatal("the process of an earlier server still restores")
	}
	assertScratch(unowned, true)
	assertScratch(retry, true)
	assertStatus(retry, RestoreFailed)

	svc.deps.RemoveAll = removeScratchTree
	reconcile()
	assertScratch(retry, false)
	assertScratch(active, true)
}

type anywhere struct{ DestinationLookup }

func (anywhere) DestinationForRestore(_ context.Context, id string) (DestinationForRestore, error) {
	return DestinationForRestore{ID: id}, nil
}
