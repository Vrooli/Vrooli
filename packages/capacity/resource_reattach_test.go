package capacity

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

func TestBrokerReattachResourcesExactOwnerHeartbeatAndRelease(t *testing.T) {
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	broker := NewBrokerWithSource(store, nil)
	const owner = "compute-manager:local-qemu"
	const ram, cpu = int64(2 << 30), int64(1500)
	createReattachTestClaim(t, ctx, store, owner, internalcapacity.ResourceKindRAM, ram)
	createReattachTestClaim(t, ctx, store, owner, internalcapacity.ResourceKindCPU, cpu)

	lease, found, err := broker.ReattachResources(ctx, owner, ram, cpu)
	if err != nil || !found || lease == nil {
		t.Fatalf("ReattachResources = (lease=%v, found=%v, err=%v)", lease != nil, found, err)
	}
	if err := lease.Heartbeat(ctx); err != nil {
		t.Fatalf("reattached heartbeat: %v", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatalf("reattached release: %v", err)
	}
	active, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{OwnerID: owner, Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil || len(active) != 0 {
		t.Fatalf("active claims after release = %+v, err=%v", active, err)
	}
}

func TestBrokerReattachResourcesFailsClosedForNonExactSets(t *testing.T) {
	tests := []struct {
		name   string
		owner  string
		claims []struct {
			kind   string
			amount int64
		}
		wantFound bool
		wantErr   bool
	}{
		{name: "amount mismatch", owner: "owner", claims: []struct {
			kind   string
			amount int64
		}{{internalcapacity.ResourceKindRAM, 90}, {internalcapacity.ResourceKindCPU, 10}}, wantFound: true, wantErr: true},
		{name: "partial set", owner: "owner", claims: []struct {
			kind   string
			amount int64
		}{{internalcapacity.ResourceKindRAM, 100}}, wantFound: true, wantErr: true},
		{name: "foreign owner", owner: "owner", claims: []struct {
			kind   string
			amount int64
		}{{internalcapacity.ResourceKindRAM, 100}, {internalcapacity.ResourceKindCPU, 10}}, wantFound: false},
		{name: "missing", owner: "owner", wantFound: false},
		{name: "duplicate RAM", owner: "owner", claims: []struct {
			kind   string
			amount int64
		}{{internalcapacity.ResourceKindRAM, 100}, {internalcapacity.ResourceKindRAM, 100}, {internalcapacity.ResourceKindCPU, 10}}, wantFound: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			broker := NewBrokerWithSource(store, nil)
			owner := tt.owner
			if tt.name == "foreign owner" {
				owner = "somebody-else"
			}
			for _, claim := range tt.claims {
				createReattachTestClaim(t, ctx, store, owner, claim.kind, claim.amount)
			}
			lease, found, err := broker.ReattachResources(ctx, tt.owner, 100, 10)
			if found != tt.wantFound || (err != nil) != tt.wantErr {
				t.Fatalf("ReattachResources = (found=%v, err=%v), want found=%v err=%v", found, err, tt.wantFound, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrResourceClaimsNotReusable) {
				t.Fatalf("error %v does not wrap ErrResourceClaimsNotReusable", err)
			}
			if lease != nil {
				t.Fatal("non-exact set returned a lease")
			}
		})
	}
}

func createReattachTestClaim(t *testing.T, ctx context.Context, store *internalcapacity.SQLiteStore, owner, kind string, amount int64) {
	t.Helper()
	_, err := store.CreateClaim(ctx, internalcapacity.CapacityClaim{
		OwnerKind:      internalcapacity.OwnerKindOp,
		OwnerID:        owner,
		ResourceKind:   kind,
		AmountBytes:    amount,
		PreferredBytes: amount,
		FloorBytes:     amount,
		Priority:       internalcapacity.PriorityBatch,
		Status:         internalcapacity.StatusGranted,
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
}
