//go:build !windows

package retention

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	storage "github.com/vrooli/api-core/storage"
	"storage-manager/internal/recoverylock"
	"storage-manager/internal/workgate"
)

func TestPressureLockAllowsAccountingButExcludesDeletion(t *testing.T) {
	root := contractFixture(t)
	path := filepath.Join(root, "resources", "demo", "cache")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"old", "new"} {
		if err := os.WriteFile(filepath.Join(path, n), []byte("1234"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entry := storage.StorageEntry{Name: "cache", Path: storage.PortablePath{Value: "cache"}, Kind: "dir", Budget: &storage.BudgetDeclaration{MaxBytes: "4B"}}
	owner := storage.OwnerManifest{Kind: storage.OwnerResource, ID: "demo", ManifestPath: filepath.Join(root, "resources", "demo", "resource.json"), StorageEntries: []storage.StorageEntry{entry}}
	inv := storage.OwnerInventory{RepoRoot: root, Owners: []storage.OwnerManifest{owner}}
	gate := &workgate.Gate{}
	e := Enforcer{RepoRoot: root, Platform: storage.PlatformLinux, RecoveryLockPath: filepath.Join(root, "recovery.lock"), MeasureGate: gate}
	release, err := recoverylock.Acquire(e.RecoveryLockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*5)
	defer cancel()
	results, err := e.Enforce(ctx, inv)
	if err != nil || results["demo"].UsedBytes != 8 {
		t.Fatalf("read-only accounting blocked: %+v %v", results, err)
	}
	inv.Owners[0].StorageEntries[0].Regenerable = true
	results, err = e.Enforce(ctx, inv)
	if err != nil || results["demo"].Error == "" {
		t.Fatalf("expected owner refusal: %+v %v", results, err)
	}
	if entries, err := os.ReadDir(path); err != nil || len(entries) != 2 {
		t.Fatal("files changed while recovery held lock")
	}
	if err := gate.Quiesce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.observe(ctx, owner, entry, e.Platform); err == nil {
		t.Fatal("closed gate reported complete measurement")
	}
}
