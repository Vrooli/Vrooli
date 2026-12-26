package modelstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/modelretention"
)

func TestIdleArtifactEvictsAfterTTLAndRefetchesOnDemand(t *testing.T) {
	root := t.TempDir()
	stateHome := t.TempDir()
	paths, err := modelretention.StorePathsAt(stateHome, "audio-tools")
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "model.bin")
	data := []byte("a real bounded model artifact fixture")
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := New(root, paths, 25*time.Millisecond, LocalFetcher{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	src := Source{Path: source}
	path, release, err := store.Ensure(ctx, "test-model", src)
	if err != nil {
		t.Fatal(err)
	}
	// A live reader makes eviction retryable and never deletes.
	time.Sleep(40 * time.Millisecond)
	busy, err := store.Prune(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(busy) != 1 || busy[0].Evicted || !busy[0].Retryable {
		t.Fatalf("busy prune = %+v", busy)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("busy prune removed artifact: %v", err)
	}
	release()
	time.Sleep(40 * time.Millisecond)
	pruned, err := store.Prune(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 1 || !pruned[0].Evicted {
		t.Fatalf("prune = %+v", pruned)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("artifact still exists after eviction: %v", err)
	}
	refetched, release2, err := store.Ensure(ctx, "test-model", src)
	if err != nil {
		t.Fatal(err)
	}
	release2()
	got, err := os.ReadFile(refetched)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("refetched bytes = %q, want %q", got, data)
	}
	if _, err := os.Stat(paths.ReceiptsFile); err != nil {
		t.Fatalf("eviction receipts missing: %v", err)
	}
}
