//go:build !windows

package retention

import (
	"context"
	storage "github.com/vrooli/api-core/storage"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionPatternAlarmsWithoutPruning(t *testing.T) {
	root := contractFixture(t)
	base := filepath.Join(root, "resources", "demo")
	for _, id := range []string{"a", "b"} {
		path := filepath.Join(base, "sessions", "user-42", "s", id, "scratchpad")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "work"), []byte("1234"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(base, "sessions", "user-42"), filepath.Join(base, "sessions", "user-43")); err != nil {
		t.Fatal(err)
	}
	entry := storage.StorageEntry{Name: "scratch", Kind: "dir", Path: storage.PortablePath{Value: "sessions/user-[0-9]*/s/*/scratchpad"}, Budget: &storage.BudgetDeclaration{MaxBytes: "5B"}}
	parent := storage.StorageEntry{Name: "sessions", Kind: "dir", Path: storage.PortablePath{Value: "sessions"}}
	owner := storage.OwnerManifest{Kind: storage.OwnerResource, ID: "demo", ManifestPath: filepath.Join(base, "resource.json"), StorageEntries: []storage.StorageEntry{entry, parent}}
	inv := storage.OwnerInventory{RepoRoot: root, Owners: []storage.OwnerManifest{owner}}
	events := 0
	e := Enforcer{RepoRoot: root, Platform: storage.PlatformLinux, OverBudgetCycles: map[string]int{}, BudgetEvent: func(context.Context, string, map[string]any) error { events++; return nil }}
	for i := 0; i < 2; i++ {
		results, err := e.Enforce(context.Background(), inv)
		if err != nil {
			t.Fatal(err)
		}
		result := entryResult(t, results, "demo", "scratch")
		if result.UsedBytes != 8 || result.OverBytes != 3 || !result.Refused || len(result.Locations) != 2 || events != i {
			t.Fatalf("cycle %d: %+v events=%d", i, result, events)
		}
	}
	m, err := MeasureEntry(root, owner, parent, e.Platform)
	if err != nil || m.Bytes != 0 {
		t.Fatalf("double-counted child: %+v %v", m, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.observe(ctx, owner, entry, e.Platform); err == nil {
		t.Fatal("cancelled scan reported complete")
	}
	if _, err := measureEntryBounded(context.Background(), root, owner, entry, e.Platform, 3); err == nil {
		t.Fatal("budget reset across matches")
	}
}
