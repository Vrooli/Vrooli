package capacity

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// workHost is a 16 GiB GPU beside 64 GiB of RAM with 24 GiB in use and 16 idle cores.
func workHost(vramUsedGiB int64) hostinventory.Snapshot {
	snapshot := snapshotWith(16, vramUsedGiB)
	snapshot.Memory = hostinventory.Memory{TotalBytes: uint64(64 * gib), AvailableBytes: uint64(40 * gib)}
	snapshot.CPU = hostinventory.CPU{Cores: 16, Utilization: &hostinventory.CPUUtilization{Busy: 0.25}}
	return snapshot
}

func admitWorkOptions(snapshot hostinventory.Snapshot, clk func() time.Time, enforce string) AdmissionOptions {
	return AdmissionOptions{Source: StaticSource{Inventory: snapshot}, Attributor: fakeAttributor{}, Clock: clk, Enforce: enforce}
}

func activeClaims(t *testing.T, store AdmitStore, owner string) []CapacityClaim {
	t.Helper()
	claims, err := store.ListClaims(context.Background(), ClaimFilter{OwnerID: owner, Statuses: ActiveClaimStatuses()})
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

func TestAdmitWorkGrantsEveryPartOrNone(t *testing.T) {
	ctx := context.Background()
	open, clk := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	holder := Holder{Namespace: "ns", PID: 4242, Start: "77"}
	job := Work{OwnerID: "forge:job-1", Priority: PriorityBatch, NoReclaim: true, Holder: holder, Parts: []Part{
		{ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), Amount: 9 * gib},
		{ResourceKind: ResourceKindRAM, Amount: 16 * gib},
		{ResourceKind: ResourceKindCPU, Amount: 2000},
	}}

	admitted, err := AdmitWork(ctx, store, job, admitWorkOptions(workHost(2), clk, EnforceOn))
	if err != nil || !admitted.Verdict.Granted() || len(admitted.Claims) != 3 {
		t.Fatalf("job that fits every pool = %+v, %v", admitted, err)
	}
	for _, claim := range admitted.Claims {
		if claim.OwnerKind != OwnerKindOp || claim.Status != StatusGranted || claim.ActivityState != ActivityActive || claim.Holder != holder || claim.Priority != PriorityBatch {
			t.Fatalf("recorded claim does not describe a working batch operation and its holder: %+v", claim)
		}
		if claim.HeartbeatDeadlineAt == nil || !claim.HeartbeatDeadlineAt.Equal(clk().Add(OperationLeaseTTL)) {
			t.Fatalf("claim deadline = %v, want now + %s", claim.HeartbeatDeadlineAt, OperationLeaseTTL)
		}
	}

	// The same job again: the GPU now has 9 GiB committed and 2 observed, so 9 more does not fit.
	// RAM is listed first so a claim is recorded before the refusal and must be rolled back.
	second := job
	second.OwnerID = "forge:job-2"
	second.Parts = []Part{job.Parts[1], job.Parts[0], job.Parts[2]}
	refused, err := AdmitWork(ctx, store, second, admitWorkOptions(workHost(2), clk, EnforceOn))
	if err != nil {
		t.Fatal(err)
	}
	if refused.Verdict.Granted() || refused.Refused == nil || refused.Refused.ResourceKind != ResourceKindVRAM || len(refused.Claims) != 0 {
		t.Fatalf("job that does not fit the GPU = %+v, want a VRAM refusal with no claims", refused)
	}
	if left := activeClaims(t, store, "forge:job-2"); len(left) != 0 {
		t.Fatalf("refused work left %d claim(s) in the ledger: %+v", len(left), left)
	}
	if kept := activeClaims(t, store, "forge:job-1"); len(kept) != 3 {
		t.Fatalf("a refusal disturbed another owner's claims: %+v", kept)
	}
}

func TestAdmitWorkRefusesUnsizedWork(t *testing.T) {
	ctx := context.Background()
	open, clk := admitTestStore(t)
	store, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for name, work := range map[string]Work{
		"no parts":    {OwnerID: "job", Priority: PriorityBatch},
		"zero amount": {OwnerID: "job", Priority: PriorityBatch, Parts: []Part{{ResourceKind: ResourceKindRAM}}},
		"no owner":    {Priority: PriorityBatch, Parts: []Part{{ResourceKind: ResourceKindRAM, Amount: gib}}},
		"same pool twice": {OwnerID: "job", Priority: PriorityBatch, Parts: []Part{
			{ResourceKind: ResourceKindRAM, Amount: gib}, {ResourceKind: ResourceKindRAM, Amount: gib}}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := AdmitWork(ctx, store, work, admitWorkOptions(workHost(0), clk, EnforceOn))
			if err == nil || got.Verdict.Granted() || len(got.Claims) != 0 {
				t.Fatalf("unsized work was admitted: %+v, %v", got, err)
			}
		})
	}
}

// unloadingSource is a host whose resident gives its GPU memory back when its
// owner's degrade verb has run, the way a real model server does.
type unloadingSource struct {
	loaded, unloaded hostinventory.Snapshot
	owner            *fakeExecutor
	// lagging keeps showing the loaded reading after the owner stepped down.
	lagging bool
}

func (s unloadingSource) Snapshot(context.Context) (hostinventory.Snapshot, error) {
	if len(s.owner.calls) > 0 && !s.lagging {
		return s.unloaded, nil
	}
	return s.loaded, nil
}

// Work that fits only by reclaiming an idle claim is granted when enforcement
// is on and the owner really gave the capacity back. The grant never rests on
// capacity an owner has only been asked for: while the host still shows the
// memory in use, the answer is "queue", and the resident has stepped down.
func TestAdmitWorkReclaimsThenAdmitsFromFreeCapacity(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, enforce string
		lagging       bool
		verdict       string
		steppedDown   bool
	}{
		{"advisory never reclaims", EnforceAdvisory, false, VerdictQueue, false},
		{"enforced and returned", EnforceOn, false, VerdictGrant, true},
		{"enforced but not yet free", EnforceOn, true, VerdictQueue, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open, clk := admitTestStore(t)
			store, err := open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			idleSince := clk().Add(-time.Hour)
			resident, err := store.CreateClaim(ctx, unloadable(CapacityClaim{
				OwnerKind: OwnerKindResource, OwnerID: "resident", ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0),
				AmountBytes: 12 * gib, PreferredBytes: 12 * gib, Priority: PriorityService, YieldWhenIdle: true,
				Status: StatusGranted, ActivityState: ActivityIdle, LastActiveAt: &idleSince,
			}), time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			loaded, attributor := residentSnapshot(clk(), 16, map[string]int64{"resident": 12})
			unloaded, _ := residentSnapshot(clk(), 16, nil)
			owner := newFakeExecutor()
			opts := AdmissionOptions{
				Source:     unloadingSource{loaded: loaded, unloaded: unloaded, owner: owner, lagging: tc.lagging},
				Attributor: attributor, Exec: owner, Clock: clk, Enforce: tc.enforce,
			}
			work := Work{OwnerID: "forge:job", Priority: PriorityBatch, Parts: []Part{{ResourceKind: ResourceKindVRAM, GPUIndex: gpu(0), Amount: 10 * gib}}}

			notifications := 0
			ctx := WithReclaimProgress(ctx, func() { notifications++ })
			if _, err := ProbeWork(ctx, store, work, opts); err != nil || notifications != 0 {
				t.Fatalf("read-only probe began reclaim: %v %d", err, notifications)
			}
			got, err := AdmitWork(ctx, store, work, opts)
			if err != nil {
				t.Fatal(err)
			}
			if (notifications == 1) != tc.steppedDown || notifications > 1 {
				t.Fatalf("notifications %d for step-down=%v", notifications, tc.steppedDown)
			}
			if got.Verdict.Kind != tc.verdict || (len(got.Claims) == 1) != (tc.verdict == VerdictGrant) {
				t.Fatalf("verdict = %+v with %d claim(s), want %s", got.Verdict, len(got.Claims), tc.verdict)
			}
			after, err := store.GetClaim(ctx, resident.ClaimID)
			if err != nil {
				t.Fatal(err)
			}
			if stepped := after.AmountBytes == 0; stepped != tc.steppedDown {
				t.Fatalf("resident amount %d, want stepped down=%t", after.AmountBytes, tc.steppedDown)
			}
			if left := activeClaims(t, store, "forge:job"); len(left) != len(got.Claims) {
				t.Fatalf("ledger holds %d claim(s) for the job, answer reported %d", len(left), len(got.Claims))
			}
		})
	}
}
