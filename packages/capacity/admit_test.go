package capacity

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// admitHost is a host with the given GPUs, 64 GiB of RAM (48 free) and 16 cores.
func admitHost(gpus ...hostinventory.GPU) hostinventory.Snapshot {
	return hostinventory.Snapshot{
		GPUs:   gpus,
		CPU:    hostinventory.CPU{Cores: 16},
		Memory: hostinventory.Memory{TotalBytes: 64 << 30, AvailableBytes: 48 << 30},
	}
}

func admitGPU(index int, uuid string) hostinventory.GPU {
	return hostinventory.GPU{Index: index, UUID: uuid, Name: "test-" + uuid, VRAMBytes: 8 << 30, VRAMUsedBytes: 1 << 30,
		VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}
}

func admitBroker(t *testing.T, snapshot hostinventory.Snapshot) (*Broker, *internalcapacity.SQLiteStore) {
	t.Helper()
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return NewBrokerWithSource(store, &gpuSnapshotSource{snapshot: snapshot}), store
}

func ownerClaims(t *testing.T, store *internalcapacity.SQLiteStore, owner string) []internalcapacity.CapacityClaim {
	t.Helper()
	claims, err := store.ListClaims(context.Background(), internalcapacity.ClaimFilter{OwnerID: owner, Statuses: internalcapacity.ActiveClaimStatuses()})
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

// Batch work that needs VRAM is batch work: its claims sit in the batch tier
// and can be reclaimed by higher tiers. Admission used to force every GPU
// claim to interactive and protected, whatever the caller asked for.
func TestAdmitBatchVRAMRecordsBatchUnprotectedClaim(t *testing.T) {
	ctx := context.Background()
	broker, store := admitBroker(t, admitHost(admitGPU(2, "GPU-exact")))
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "forge:batch-render", Tier: "batch", Demand: Demand{VRAMBytes: 1 << 30, GPUUUID: "GPU-exact"}})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("admit = lease %v, verdict %+v, err %v", lease != nil, verdict, err)
	}
	t.Cleanup(func() { _ = lease.Release(ctx) })
	claims := ownerClaims(t, store, "forge:batch-render")
	if len(claims) != 1 {
		t.Fatalf("claims = %+v, want one VRAM claim", claims)
	}
	claim := claims[0]
	if claim.ResourceKind != internalcapacity.ResourceKindVRAM || claim.GPUIndex == nil || *claim.GPUIndex != 2 {
		t.Fatalf("claim = %+v, want VRAM on GPU index 2", claim)
	}
	if claim.Priority != internalcapacity.PriorityBatch || claim.Protected {
		t.Fatalf("claim priority=%d protected=%v, want an unprotected batch claim", claim.Priority, claim.Protected)
	}
}

func TestAdmitTierSelectsClaimPriorityAndDefaultsToBatch(t *testing.T) {
	ctx := context.Background()
	for tier, want := range map[string]int{
		"":            internalcapacity.PriorityBatch,
		"batch":       internalcapacity.PriorityBatch,
		"service":     internalcapacity.PriorityService,
		"interactive": internalcapacity.PriorityInteractive,
	} {
		t.Run("tier "+tier, func(t *testing.T) {
			broker, store := admitBroker(t, admitHost())
			lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "tier:owner", Tier: tier, Demand: Demand{RAMBytes: 1 << 30}})
			if err != nil || lease == nil || verdict.Kind != "grant" {
				t.Fatalf("admit = lease %v, verdict %+v, err %v", lease != nil, verdict, err)
			}
			t.Cleanup(func() { _ = lease.Release(ctx) })
			claims := ownerClaims(t, store, "tier:owner")
			if len(claims) != 1 || claims[0].Priority != want {
				t.Fatalf("claims = %+v, want one claim at priority %d", claims, want)
			}
		})
	}
	broker, _ := admitBroker(t, admitHost())
	if lease, _, err := broker.Admit(ctx, Work{OwnerID: "tier:owner", Tier: "urgent", Demand: Demand{RAMBytes: 1}}); err == nil || lease != nil {
		t.Fatalf("an unknown tier was admitted: lease %v, err %v", lease != nil, err)
	}
}

// A demand is granted whole or not at all: when one pool does not fit, the
// pools that did fit leave no claim behind.
func TestAdmitRefusedPoolLeavesNoClaimInAnyPool(t *testing.T) {
	ctx := context.Background()
	for name, demand := range map[string]Demand{
		"VRAM does not fit": {RAMBytes: 1 << 30, CPUMilli: 1000, VRAMBytes: 20 << 30, GPUUUID: "GPU-only"},
		"RAM does not fit":  {RAMBytes: 200 << 30, CPUMilli: 1000, VRAMBytes: 1 << 30, GPUUUID: "GPU-only"},
		"CPU does not fit":  {RAMBytes: 1 << 30, CPUMilli: 64_000, VRAMBytes: 1 << 30, GPUUUID: "GPU-only"},
	} {
		t.Run(name, func(t *testing.T) {
			broker, store := admitBroker(t, admitHost(admitGPU(0, "GPU-only")))
			lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "forge:all-or-none", Demand: demand, NoReclaim: true})
			if err != nil {
				t.Fatalf("a refusal is a verdict, not an error: %v", err)
			}
			if lease != nil || verdict.Kind == "grant" {
				t.Fatalf("a demand that cannot fit was granted: lease %v, verdict %+v", lease != nil, verdict)
			}
			if left := ownerClaims(t, store, "forge:all-or-none"); len(left) != 0 {
				t.Fatalf("refused work left claims behind: %+v", left)
			}
		})
	}
}

func TestAdmitGrantsEveryPoolOfOneDemandAsOneLease(t *testing.T) {
	ctx := context.Background()
	broker, store := admitBroker(t, admitHost(admitGPU(0, "GPU-only")))
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "forge:whole", Demand: Demand{RAMBytes: 2 << 30, CPUMilli: 1500, VRAMBytes: 1 << 30}})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("admit = lease %v, verdict %+v, err %v", lease != nil, verdict, err)
	}
	if got := len(ownerClaims(t, store, "forge:whole")); got != 3 {
		t.Fatalf("claims = %d, want RAM, CPU and VRAM", got)
	}
	gpu, ok := lease.(GPULease)
	if !ok || gpu.Identity().UUID != "GPU-only" {
		t.Fatalf("a lease that demanded VRAM must report its device: %T %+v", lease, gpu)
	}
	if err := lease.Heartbeat(ctx); err != nil {
		t.Fatalf("heartbeat renews every claim: %v", err)
	}
	if err := lease.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if left := ownerClaims(t, store, "forge:whole"); len(left) != 0 {
		t.Fatalf("release left claims: %+v", left)
	}
}

func TestAdmitWithoutVRAMIsNotAGPULease(t *testing.T) {
	ctx := context.Background()
	broker, _ := admitBroker(t, admitHost(admitGPU(0, "GPU-only")))
	lease, _, err := broker.Admit(ctx, Work{OwnerID: "forge:cpu-only", Demand: Demand{CPUMilli: 1000}})
	if err != nil || lease == nil {
		t.Fatalf("admit: %v", err)
	}
	defer func() { _ = lease.Release(ctx) }()
	if _, ok := lease.(GPULease); ok {
		t.Fatal("work that demanded no VRAM reported a device")
	}
}

func TestAdmitSelectsTheDeviceTheDemandNames(t *testing.T) {
	ctx := context.Background()
	one := admitHost(admitGPU(3, "GPU-sole"))
	two := admitHost(admitGPU(0, "GPU-a"), admitGPU(1, "GPU-b"))
	for _, tc := range []struct {
		name      string
		host      hostinventory.Snapshot
		uuid      string
		wantUUID  string
		wantIndex int
		refused   bool
	}{
		{name: "sole GPU needs no UUID", host: one, wantUUID: "GPU-sole", wantIndex: 3},
		{name: "sole GPU by UUID", host: one, uuid: "GPU-sole", wantUUID: "GPU-sole", wantIndex: 3},
		{name: "several GPUs by UUID", host: two, uuid: "GPU-b", wantUUID: "GPU-b", wantIndex: 1},
		{name: "several GPUs without a UUID", host: two, refused: true},
		{name: "unknown UUID", host: one, uuid: "GPU-other", refused: true},
		{name: "no GPU on the host", host: admitHost(), refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broker, store := admitBroker(t, tc.host)
			lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "forge:device", Demand: Demand{VRAMBytes: 1 << 30, GPUUUID: tc.uuid}})
			if tc.refused {
				if err != nil || lease != nil || verdict.Kind != "deny" || verdict.Reason == "" {
					t.Fatalf("admit = lease %v, verdict %+v, err %v; want a reasoned denial", lease != nil, verdict, err)
				}
				if left := ownerClaims(t, store, "forge:device"); len(left) != 0 {
					t.Fatalf("a refused device left claims: %+v", left)
				}
				return
			}
			if err != nil || lease == nil || verdict.Kind != "grant" {
				t.Fatalf("admit = lease %v, verdict %+v, err %v", lease != nil, verdict, err)
			}
			defer func() { _ = lease.Release(ctx) }()
			if got := lease.(GPULease).Identity(); got.UUID != tc.wantUUID || got.Index != tc.wantIndex {
				t.Fatalf("identity = %+v, want %s at index %d", got, tc.wantUUID, tc.wantIndex)
			}
			claims := ownerClaims(t, store, "forge:device")
			if len(claims) != 1 || claims[0].GPUIndex == nil || *claims[0].GPUIndex != tc.wantIndex {
				t.Fatalf("claims = %+v, want one on GPU index %d", claims, tc.wantIndex)
			}
		})
	}
}

// Claims name this process as holder, so the ledger releases them if it dies
// and attributes its children's GPU use to them. That holds for every pool.
func TestAdmitClaimsCarryTheCallingProcessAsHolder(t *testing.T) {
	ctx := context.Background()
	broker, store := admitBroker(t, admitHost(admitGPU(0, "GPU-only")))
	lease, verdict, err := broker.Admit(ctx, Work{OwnerID: "forge:holder", Demand: Demand{RAMBytes: 1 << 30, CPUMilli: 500, VRAMBytes: 1 << 30}})
	if err != nil || lease == nil || verdict.Kind != "grant" {
		t.Fatalf("admit = lease %v, verdict %+v, err %v", lease != nil, verdict, err)
	}
	defer func() { _ = lease.Release(ctx) }()
	claims := ownerClaims(t, store, "forge:holder")
	if len(claims) != 3 {
		t.Fatalf("claims = %+v, want three", claims)
	}
	for _, claim := range claims {
		if claim.Holder.IsZero() || claim.Holder != internalcapacity.CurrentHolder() || claim.Holder.PID != os.Getpid() {
			t.Fatalf("%s claim holder = %+v, want this process %+v", claim.ResourceKind, claim.Holder, internalcapacity.CurrentHolder())
		}
	}
}

func TestAdmitRefusesWorkThatDemandsNothingOrNegatives(t *testing.T) {
	ctx := context.Background()
	broker, _ := admitBroker(t, admitHost())
	for name, work := range map[string]Work{
		"nothing demanded": {OwnerID: "forge:empty"},
		"negative RAM":     {OwnerID: "forge:negative", Demand: Demand{RAMBytes: -1}},
		"no owner":         {Demand: Demand{RAMBytes: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			if lease, verdict, err := broker.Admit(ctx, work); err == nil && lease != nil {
				t.Fatalf("admitted %+v: verdict %+v", work, verdict)
			}
		})
	}
}
