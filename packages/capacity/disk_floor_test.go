package capacity

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

// An owner reads the floor the ledger applies instead of keeping its own copy,
// and an operator change to the lever is what it reads next.
func TestBrokerDiskFloorReadsTheHostLever(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, nil)
	floor, err := broker.DiskFloor(ctx)
	if err != nil || floor != DiskJobFloorBytes {
		t.Fatalf("default floor = %d, %v; want %d", floor, err, DiskJobFloorBytes)
	}
	raised := int64(200) << 30
	if _, err := store.SetPolicyKey(ctx, "disk_floor", fmt.Sprint(raised)); err != nil {
		t.Fatal(err)
	}
	if floor, err := broker.DiskFloor(ctx); err != nil || floor != raised {
		t.Fatalf("floor after the operator raised it = %d, %v; want %d", floor, err, raised)
	}
	var missing *Broker
	if _, err := missing.DiskFloor(ctx); err == nil {
		t.Fatal("a nil broker must report that it cannot read the floor")
	}
}
