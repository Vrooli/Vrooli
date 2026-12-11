package capacity

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
)

// probeLedger is the whole of what a probe must leave alone: every claim, in
// every status, and the admissions counted in the usage record.
type probeLedger struct {
	claims     []internalcapacity.CapacityClaim
	admissions []internalcapacity.AdmissionCount
}

func readProbeLedger(t *testing.T, store *internalcapacity.SQLiteStore) probeLedger {
	t.Helper()
	ctx := context.Background()
	claims, err := store.ListClaims(ctx, internalcapacity.ClaimFilter{})
	if err != nil {
		t.Fatal(err)
	}
	admissions, err := store.ListAdmissions(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return probeLedger{claims: claims, admissions: admissions}
}

func probeStore(t *testing.T, enforce string) *internalcapacity.SQLiteStore {
	t.Helper()
	t.Setenv(internalcapacity.EnvEnforce, "")
	ctx := context.Background()
	store, err := internalcapacity.NewSQLiteStore(ctx, internalcapacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.SetPolicyKey(ctx, "idle_grace", "0s"); err != nil {
		t.Fatal(err)
	}
	if enforce != "" {
		if _, err := store.SetPolicyKey(ctx, "enforce", enforce); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// idleRAMService holds ram bytes as an idle service claim that can step down
// to 1 MiB.
func idleRAMService(t *testing.T, store *internalcapacity.SQLiteStore, ram int64) {
	t.Helper()
	_, err := store.CreateClaim(context.Background(), internalcapacity.CapacityClaim{
		OwnerKind: internalcapacity.OwnerKindResource, OwnerID: "idle-ram-service",
		ResourceKind: internalcapacity.ResourceKindRAM, AmountBytes: ram,
		PreferredBytes: ram, FloorBytes: ram, Priority: internalcapacity.PriorityService,
		YieldWhenIdle: true, Status: internalcapacity.StatusGranted,
		ActivityState: internalcapacity.ActivityIdle,
		DegradeProfile: &internalcapacity.DegradeProfile{Steps: []internalcapacity.DegradeStep{
			{Label: "loaded", AmountBytes: ram}, {Label: "unloaded", AmountBytes: 1 << 20},
		}},
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
}

func probeBroker(store *internalcapacity.SQLiteStore, memory hostinventory.Memory) *Broker {
	return NewBrokerWithSource(store, &countingSource{cores: 4, memory: memory})
}

func TestProbeRecordsNothingAndAdmitCountsItsAdmission(t *testing.T) {
	ctx := context.Background()
	store := probeStore(t, "")
	broker := probeBroker(store, hostinventory.Memory{TotalBytes: 100 << 20, AvailableBytes: 100 << 20})
	work := Work{OwnerID: "probe:owner", Tier: "batch", Demand: Demand{RAMBytes: 10 << 20, CPUMilli: 500}}

	before := readProbeLedger(t, store)
	verdict, err := broker.Probe(ctx, work)
	if err != nil || verdict.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("probe = %+v, %v; want a grant", verdict, err)
	}
	if after := readProbeLedger(t, store); !reflect.DeepEqual(before, after) {
		t.Fatalf("probe changed the ledger:\nbefore %+v\nafter  %+v", before, after)
	}

	lease, admitted, err := broker.Admit(ctx, work)
	if err != nil || lease == nil || admitted.Kind != internalcapacity.VerdictGrant {
		t.Fatalf("admit = %+v, %v", admitted, err)
	}
	t.Cleanup(func() { _ = lease.Release(ctx) })
	admitLedger := readProbeLedger(t, store)
	if len(admitLedger.claims) != 2 || len(admitLedger.admissions) == 0 {
		t.Fatalf("admit left claims %d and counted admissions %d; the probe comparison above would prove nothing", len(admitLedger.claims), len(admitLedger.admissions))
	}
}

func TestProbeAndAdmitGiveTheSameAnswerOnTheSameHost(t *testing.T) {
	ctx := context.Background()
	memory := hostinventory.Memory{TotalBytes: 100 << 20, AvailableBytes: 100 << 20}
	cases := []struct {
		name  string
		work  Work
		setup func(*testing.T, *internalcapacity.SQLiteStore)
		kind  string
	}{
		{name: "fits", work: Work{OwnerID: "same:fits", Demand: Demand{RAMBytes: 10 << 20}}, kind: internalcapacity.VerdictGrant},
		{name: "too large", work: Work{OwnerID: "same:large", Demand: Demand{RAMBytes: 500 << 20}}, kind: internalcapacity.VerdictDeny},
		{name: "second pool refuses", work: Work{OwnerID: "same:cpu", Demand: Demand{RAMBytes: 10 << 20, CPUMilli: 90000}}, kind: internalcapacity.VerdictDeny},
		{
			name: "held by an idle claim, no reclaim allowed", work: Work{OwnerID: "same:noreclaim", NoReclaim: true, Demand: Demand{RAMBytes: 90 << 20}},
			setup: func(t *testing.T, s *internalcapacity.SQLiteStore) { idleRAMService(t, s, 90<<20) }, kind: internalcapacity.VerdictDeny,
		},
		{
			name: "held by an idle claim, advisory", work: Work{OwnerID: "same:advisory", Tier: "interactive", Demand: Demand{RAMBytes: 90 << 20}},
			setup: func(t *testing.T, s *internalcapacity.SQLiteStore) { idleRAMService(t, s, 90<<20) }, kind: internalcapacity.VerdictQueue,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := probeStore(t, "advisory")
			if tc.setup != nil {
				tc.setup(t, store)
			}
			broker := probeBroker(store, memory)
			probed, err := broker.Probe(ctx, tc.work)
			if err != nil {
				t.Fatal(err)
			}
			lease, admitted, err := broker.Admit(ctx, tc.work)
			if err != nil {
				t.Fatal(err)
			}
			if lease != nil {
				t.Cleanup(func() { _ = lease.Release(ctx) })
			}
			if admitted.Kind != tc.kind {
				t.Fatalf("admit kind = %s (%s), want %s; the case does not test what it names", admitted.Kind, admitted.Reason, tc.kind)
			}
			// A probe grant that would reclaim is, when admission may not, the
			// refusal admission reports, so compare the kind admission reached.
			if want := probed.Kind; want != admitted.Kind && !(probed.Kind == internalcapacity.VerdictGrant && probed.ReclaimBytes > 0 && admitted.Kind == internalcapacity.VerdictQueue) {
				t.Fatalf("probe kind = %s (%s), admit kind = %s (%s)", probed.Kind, probed.Reason, admitted.Kind, admitted.Reason)
			}
			if admitted.Kind == internalcapacity.VerdictDeny && probed.Refusal != admitted.Refusal {
				t.Fatalf("probe refusal = %q, admit refusal = %q", probed.Refusal, admitted.Refusal)
			}
		})
	}
}

func TestProbeNamesTheReclaimAdmissionWouldNeedAndTheEnforceMode(t *testing.T) {
	ctx := context.Background()
	memory := hostinventory.Memory{TotalBytes: 100 << 20, AvailableBytes: 100 << 20}
	work := Work{OwnerID: "reclaim:owner", Tier: "interactive", Demand: Demand{RAMBytes: 90 << 20}}
	for _, tc := range []struct {
		enforce      string
		wantReclaims bool
	}{{"on", true}, {"advisory", false}} {
		t.Run(tc.enforce, func(t *testing.T) {
			store := probeStore(t, tc.enforce)
			idleRAMService(t, store, 90<<20)
			broker := probeBroker(store, memory)
			before := readProbeLedger(t, store)

			verdict, err := broker.Probe(ctx, work)
			if err != nil {
				t.Fatal(err)
			}
			if verdict.Kind != internalcapacity.VerdictGrant || verdict.ReclaimBytes <= 0 {
				t.Fatalf("probe = %+v, want a grant that needs reclaim", verdict)
			}
			if verdict.Enforce != tc.enforce || verdict.Reclaims() != tc.wantReclaims {
				t.Fatalf("probe enforce = %q, Reclaims = %v; want %q and %v", verdict.Enforce, verdict.Reclaims(), tc.enforce, tc.wantReclaims)
			}
			if after := readProbeLedger(t, store); !reflect.DeepEqual(before, after) {
				t.Fatalf("probe stepped something down or recorded it:\nbefore %+v\nafter  %+v", before, after)
			}
		})
	}
}

func TestProbeRefusalNamesTheModelReason(t *testing.T) {
	ctx := context.Background()
	store := probeStore(t, "")
	broker := probeBroker(store, hostinventory.Memory{TotalBytes: 100 << 20, AvailableBytes: 100 << 20})
	verdict, err := broker.Probe(ctx, Work{OwnerID: "refuse:owner", Demand: Demand{RAMBytes: 500 << 20}})
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Kind != internalcapacity.VerdictDeny || verdict.Refusal != "insufficient" {
		t.Fatalf("probe = %+v, want an insufficient denial", verdict)
	}
}

func TestProbeRejectsWhatAdmitRejects(t *testing.T) {
	ctx := context.Background()
	store := probeStore(t, "")
	broker := probeBroker(store, hostinventory.Memory{TotalBytes: 100 << 20, AvailableBytes: 100 << 20})
	for name, work := range map[string]Work{
		"no owner":    {Demand: Demand{RAMBytes: 1}},
		"no demand":   {OwnerID: "probe:none"},
		"bad tier":    {OwnerID: "probe:tier", Tier: "urgent", Demand: Demand{RAMBytes: 1}},
		"negative":    {OwnerID: "probe:neg", Demand: Demand{RAMBytes: -1}},
		"missing GPU": {OwnerID: "probe:gpu", Demand: Demand{VRAMBytes: 1 << 20}},
	} {
		_, _, admitErr := broker.Admit(ctx, work)
		verdict, probeErr := broker.Probe(ctx, work)
		if (admitErr == nil) != (probeErr == nil) {
			t.Fatalf("%s: admit err = %v, probe err = %v", name, admitErr, probeErr)
		}
		if probeErr == nil && verdict.Kind == internalcapacity.VerdictGrant {
			t.Fatalf("%s: probe granted work admit refuses", name)
		}
	}
}
