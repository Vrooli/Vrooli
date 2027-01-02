package capacity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// fakeLease is a granted lease: it records how it was renewed and released.
type fakeLease struct {
	mu           sync.Mutex
	claims       []sharedcapacity.ClaimRef
	heartbeats   int
	releases     int
	heartbeatErr error
	beat         chan struct{}
	releaseCtxs  []context.Context
}

func vramLease(id string, generation int64) *fakeLease {
	return &fakeLease{claims: []sharedcapacity.ClaimRef{{ID: id, Generation: generation, ResourceKind: "vram", AmountBytes: 7516192768}}}
}

func (l *fakeLease) Heartbeat(context.Context) error {
	l.mu.Lock()
	l.heartbeats++
	err := l.heartbeatErr
	beat := l.beat
	l.mu.Unlock()
	if beat != nil {
		select {
		case beat <- struct{}{}:
		default:
		}
	}
	return err
}

func (l *fakeLease) Release(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.releases++
	l.releaseCtxs = append(l.releaseCtxs, ctx)
	return nil
}

func (l *fakeLease) Claims() []sharedcapacity.ClaimRef { return l.claims }

func (l *fakeLease) releaseCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.releases
}

type fakeBroker struct {
	works   []sharedcapacity.Work
	lease   sharedcapacity.RenewableLease
	verdict sharedcapacity.Verdict
	err     error
	// onAdmit runs inside Admit, for a cancellation that races the grant.
	onAdmit func()
}

func (b *fakeBroker) Admit(_ context.Context, work sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error) {
	b.works = append(b.works, work)
	if b.onAdmit != nil {
		b.onAdmit()
	}
	return b.lease, b.verdict, b.err
}

func TestAdmitAsksOneBatchVRAMGrantWithoutReclaimAndRecordsTheClaim(t *testing.T) {
	lease := vramLease("claim-1", 11)
	broker := &fakeBroker{lease: lease}
	release, meta, err := Admit(context.Background(), func(error) {}, broker, "job-1", 7516192768)
	if err != nil {
		t.Fatal(err)
	}
	want := sharedcapacity.Work{OwnerID: "music-tools:job-1", Tier: "batch", NoReclaim: true, Demand: sharedcapacity.Demand{VRAMBytes: 7516192768}}
	if len(broker.works) != 1 || broker.works[0] != want {
		t.Fatalf("admissions = %+v, want one %+v", broker.works, want)
	}
	if meta["capacity_claim_id"] != "claim-1" || meta["capacity_claim_generation"] != "11" || meta["capacity_admitted_rung"] != "full" || meta["capacity_degrade"] != "" || meta["applied_rung"] != "" {
		t.Fatalf("admission facts = %v", meta)
	}
	release()
	if lease.releaseCount() != 1 {
		t.Fatalf("releases = %d, want 1", lease.releaseCount())
	}
}

func TestAdmitWithoutABrokerPerformsNoArbitration(t *testing.T) {
	release, meta, err := Admit(context.Background(), func(error) {}, nil, "job", 7)
	if release != nil || meta != nil || err != nil {
		t.Fatalf("nil broker: release=%v meta=%v err=%v", release != nil, meta, err)
	}
}

func TestAdmitReleasesClaimCommittedAlongsideJobCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	lease := vramLease("claim-raced", 11)
	broker := &fakeBroker{lease: lease, onAdmit: cancel}
	release, meta, err := Admit(ctx, func(error) {}, broker, "job-canceled", 7)
	if !errors.Is(err, context.Canceled) || release != nil || meta != nil {
		t.Fatalf("canceled admission: release=%v meta=%v err=%v", release != nil, meta, err)
	}
	if lease.releaseCount() != 1 {
		t.Fatalf("canceled claim releases = %d, want 1", lease.releaseCount())
	}
}

func TestRefusalIsDistinguishableFromLedgerFailure(t *testing.T) {
	refused := &fakeBroker{verdict: sharedcapacity.Verdict{Kind: "queue", Reason: "insufficient free VRAM"}}
	_, _, err := Admit(context.Background(), func(error) {}, refused, "job-1", 7)
	var unavailable *sharedcapacity.UnavailableError
	if !errors.As(err, &unavailable) || unavailable.Verdict.Reason != "insufficient free VRAM" {
		t.Fatalf("refusal = %v, want *capacity.UnavailableError carrying the verdict", err)
	}
	failed := &fakeBroker{err: errors.New("ledger unreachable")}
	_, _, err = Admit(context.Background(), func(error) {}, failed, "job-1", 7)
	if err == nil || errors.As(err, &unavailable) || !strings.Contains(err.Error(), "ledger unreachable") {
		t.Fatalf("failure = %v, want the ledger failure and not a refusal", err)
	}
}

func TestAdmissionRequiresARealClaimIdentityAndReleasesTheGrant(t *testing.T) {
	for name, claims := range map[string][]sharedcapacity.ClaimRef{
		"no claim id":      {{Generation: 3, ResourceKind: "vram"}},
		"no generation":    {{ID: "owned-claim", ResourceKind: "vram"}},
		"no claims":        nil,
		"not a vram claim": {{ID: "owned-claim", Generation: 3, ResourceKind: "ram"}},
		"several claims":   {{ID: "a", Generation: 1, ResourceKind: "vram"}, {ID: "b", Generation: 1, ResourceKind: "vram"}},
	} {
		t.Run(name, func(t *testing.T) {
			lease := &fakeLease{claims: claims}
			release, meta, err := Admit(t.Context(), func(error) {}, &fakeBroker{lease: lease}, "job", 7)
			if err == nil || release != nil || meta != nil {
				t.Fatalf("unowned admission accepted: release=%v meta=%v err=%v", release != nil, meta, err)
			}
			if lease.releaseCount() != 1 {
				t.Fatalf("releases = %d, want the unusable grant released", lease.releaseCount())
			}
		})
	}
}

func TestLeaseRenewalFailureCancelsOwnedWorkAndReleaseIsOnce(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	lease := vramLease("claim", 11)
	lease.heartbeatErr = errors.New("lost lease")
	release, _, err := admit(ctx, cancel, &fakeBroker{lease: lease}, "job", 7, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("lease loss did not cancel work")
	}
	if !strings.Contains(context.Cause(ctx).Error(), "lease renewal failed") {
		t.Fatalf("cause %v", context.Cause(ctx))
	}
	release()
	release()
	if lease.releaseCount() != 1 {
		t.Fatalf("release count %d", lease.releaseCount())
	}
}

func TestMaintainedLeaseRenewsTheSameLeaseAndReleasesOnce(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	lease := vramLease("owned", 61)
	lease.beat = make(chan struct{}, 8)
	release, _, err := admit(ctx, cancel, &fakeBroker{lease: lease}, "job", 7, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for range 2 {
		select {
		case <-lease.beat:
		case <-time.After(time.Second):
			t.Fatal("heartbeat not observed")
		}
	}
	release()
	release()
	if lease.releaseCount() != 1 {
		t.Fatalf("release count %d, want 1", lease.releaseCount())
	}
	if ctx.Err() != nil {
		t.Fatalf("valid heartbeats canceled work: %v", context.Cause(ctx))
	}
}

func TestMaintainedLeaseBoundsDetachedRelease(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	lease := vramLease("owned", 11)
	release, _, err := admit(ctx, cancel, &fakeBroker{lease: lease}, "job", 7, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cancel(nil) // the job context ends first; cleanup must not inherit it
	release()
	if len(lease.releaseCtxs) != 1 {
		t.Fatalf("releases = %d", len(lease.releaseCtxs))
	}
	deadline, ok := lease.releaseCtxs[0].Deadline()
	if !ok {
		t.Fatal("capacity release must have a deadline independent of the completed job context")
	}
	if remaining := time.Until(deadline); remaining > 5*time.Second {
		t.Fatalf("capacity release deadline exceeds owner bound: %s", remaining)
	}
}
