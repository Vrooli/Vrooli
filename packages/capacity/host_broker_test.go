package capacity

import (
	"context"
	"path/filepath"
	"testing"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
)

func TestHostBrokerOpensLazilyAtItsLedgerAndReopensAfterClose(t *testing.T) {
	ctx := context.Background()
	host := &HostBroker{DBPath: filepath.Join(t.TempDir(), "capacity.db")}
	if host.broker != nil {
		t.Fatal("a host broker opened its ledger before first use")
	}
	first, err := host.Broker(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := host.Broker(ctx); again != first {
		t.Fatal("a second use opened a second connection")
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	if err := host.Close(); err != nil {
		t.Fatalf("closing twice: %v", err)
	}
	if reopened, err := host.Broker(ctx); err != nil || reopened == first {
		t.Fatalf("use after Close must open a fresh connection: %v", err)
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestHostBrokerAdmitsThroughOneSharedConnection(t *testing.T) {
	ctx := context.Background()
	broker, store := admitBroker(t, admitHost())
	host := HostBrokerOf(broker)
	for _, owner := range []string{"host:one", "host:two"} {
		lease, verdict, err := host.Admit(ctx, Work{OwnerID: owner, Demand: Demand{RAMBytes: 1 << 30}})
		if err != nil || lease == nil || verdict.Kind != "grant" {
			t.Fatalf("admit %s = lease %v, verdict %+v, err %v", owner, lease != nil, verdict, err)
		}
		t.Cleanup(func() { _ = lease.Release(ctx) })
		if got := len(ownerClaims(t, store, owner)); got != 1 {
			t.Fatalf("%s claims = %d", owner, got)
		}
	}
}

func TestBrokerReadsAndReleasesClaimsByOwner(t *testing.T) {
	ctx := context.Background()
	broker, _ := admitBroker(t, admitHost(admitGPU(1, "GPU-a")))
	mine, _, err := broker.Admit(ctx, Work{OwnerID: "reader:mine", Demand: Demand{RAMBytes: 1 << 30, VRAMBytes: 1 << 30, GPUUUID: "GPU-a"}})
	if err != nil || mine == nil {
		t.Fatalf("admit: %v", err)
	}
	other, _, err := broker.Admit(ctx, Work{OwnerID: "reader:other", Demand: Demand{RAMBytes: 1 << 30}})
	if err != nil || other == nil {
		t.Fatalf("admit: %v", err)
	}
	defer func() { _ = other.Release(ctx) }()

	claims, err := broker.ActiveClaims(ctx, "reader:mine")
	if err != nil || len(claims) != 2 {
		t.Fatalf("ActiveClaims = %+v, %v; want only the owner's two claims", claims, err)
	}
	for _, claim := range claims {
		if claim.OwnerID != "reader:mine" || claim.OwnerKind != internalcapacity.OwnerKindOp || claim.ClaimID == "" || claim.AmountBytes <= 0 || claim.Status == "" {
			t.Fatalf("claim view = %+v", claim)
		}
		if claim.ResourceKind == internalcapacity.ResourceKindVRAM && (claim.GPUIndex == nil || *claim.GPUIndex != 1) {
			t.Fatalf("VRAM claim lost its device: %+v", claim)
		}
	}
	if all, _ := broker.ActiveClaims(ctx, ""); len(all) != 3 {
		t.Fatalf("an empty owner lists every claim, got %d", len(all))
	}
	for _, claim := range claims {
		if err := broker.ReleaseClaim(ctx, claim.ClaimID); err != nil {
			t.Fatalf("ReleaseClaim: %v", err)
		}
	}
	if left, _ := broker.ActiveClaims(ctx, "reader:mine"); len(left) != 0 {
		t.Fatalf("released claims still active: %+v", left)
	}
	if left, _ := broker.ActiveClaims(ctx, "reader:other"); len(left) != 1 {
		t.Fatalf("releasing one owner disturbed another: %+v", left)
	}
}

func TestScopeLeaseIsTheAdmittedGPULeaseUntilReleased(t *testing.T) {
	ctx := context.Background()
	broker, _ := admitBroker(t, admitHost(admitGPU(0, "GPU-only")))
	lease, _, err := broker.Admit(ctx, Work{OwnerID: "scope:gpu", Demand: Demand{VRAMBytes: 1 << 30}})
	if err != nil || lease == nil {
		t.Fatalf("admit: %v", err)
	}
	scope := Maintain(ctx, lease)
	if gpu, ok := scope.Lease().(GPULease); !ok || gpu.Identity().UUID != "GPU-only" {
		t.Fatalf("scope lease = %T, want the admitted GPU lease", scope.Lease())
	}
	if err := scope.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if scope.Lease() != nil {
		t.Fatal("a released scope still exposes its lease")
	}
}
