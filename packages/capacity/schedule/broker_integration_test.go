package schedule

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	ledger "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity"
)

func TestSchedulerCompetesWithLiveBrokerLease(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	store, err := ledger.NewSQLiteStore(ctx, ledger.Config{DBPath: filepath.Join(dir, "ledger.db")})
	if err != nil {
		t.Fatal(err)
	}
	broker := capacity.NewBrokerWithSource(store, ledger.StaticSource{Inventory: hostinventory.Snapshot{
		CPU: hostinventory.CPU{Cores: 8}, Memory: hostinventory.Memory{TotalBytes: 16 << 30, AvailableBytes: 16 << 30},
	}})
	defer broker.Close()
	admission, err := NewBrokerAdmission(broker, "")
	if err != nil {
		t.Fatal(err)
	}
	executor := &fakeExecutor{}
	h := newHarness(t, harnessOptions{Admission: admission, Executor: executor})
	now := time.Now().UTC().Add(-time.Second)
	h.clock.Set(now)
	deadline := now.Add(time.Minute)
	work := jobSpec("render", "embed", "local", func(j *Job) {
		j.Demand.RAMBytes = 9 << 30
		j.Deadline = &deadline
		j.Estimate.Seconds = 120
	})
	h.submit(t, work)
	req := startRequest([]Job{h.job(t, work.ID)})
	req.SelfAdmits = true
	if l, preview, err := admission.Start(ctx, req); err != nil || !preview.Run || l != nil {
		t.Fatalf("non-reserving preview: %+v %v", preview, err)
	}
	occupied, verdict, err := broker.Admit(ctx, capacity.Work{OwnerID: "active:build", Demand: work.Demand, NoReclaim: true})
	if err != nil || occupied == nil {
		t.Fatalf("competing claim: %+v %v", verdict, err)
	}
	held := h.mustTick(t)
	pending := h.job(t, work.ID)
	if held.Held != 1 || pending.Hold != "noRoom" || pending.LastReason == "" || pending.Attempts != 0 || len(executor.seen()) != 0 {
		t.Fatalf("held %+v job %+v", held, pending)
	}
	t.Logf("admission rechecked: %s", pending.LastReason)
	if err := occupied.Release(ctx); err != nil {
		t.Fatal(err)
	}
	executor.set(func(ctx context.Context, job Job) (Result, error) {
		claims, err := store.ListClaims(ctx, ledger.ClaimFilter{Statuses: ledger.ActiveClaimStatuses()})
		if err != nil || len(claims) != 1 || claims[0].OwnerID != "deferred:local:render" || claims[0].AmountBytes != work.Demand.RAMBytes {
			t.Errorf("running claims %+v %v", claims, err)
		}
		return Result{}, nil
	})
	if got := h.mustTick(t); got.Ran != 1 || len(executor.seen()) != 1 || h.job(t, work.ID).State != StateCompleted {
		t.Fatalf("after release %+v", got)
	}
	claims, err := store.ListClaims(ctx, ledger.ClaimFilter{Statuses: ledger.ActiveClaimStatuses()})
	if err != nil || len(claims) != 0 {
		t.Fatalf("leaked claims %+v %v", claims, err)
	}
}

func TestAdmissionCannotTransferToReplacement(t *testing.T) {
	for _, decision := range []capacity.Start{{Run: true}, {Hold: "noRoom", Reason: "old job did not fit"}} {
		t.Run("decision-"+decision.Hold, func(t *testing.T) {
			var h *harness
			admission := AdmissionFunc(func(ctx context.Context, req StartRequest) (Lease, capacity.Start, error) {
				if _, err := h.store.Cancel(ctx, "job", "withdraw"); err != nil {
					t.Fatal(err)
				}
				h.submit(t, jobSpec("job", "embed", "new", func(j *Job) { j.Demand.RAMBytes = 12 << 30 }))
				if decision.Run {
					return releasedLease{}, decision, nil
				}
				return nil, decision, nil
			})
			h = newHarness(t, harnessOptions{Admission: admission})
			h.submit(t, jobSpec("job", "embed", "old"))
			result := h.mustTick(t)
			got := h.job(t, "job")
			if result.Ran != 0 || result.Held != 0 || got.Owner != "new" || got.State != StateQueued || got.Hold != "" || got.Attempts != 0 {
				t.Fatalf("old admission affected replacement: ran=%d held=%d state=%s hold=%s", result.Ran, result.Held, got.State, got.Hold)
			}
		})
	}
}

func TestReplacementRejectsLeaseFromEarlierSubmission(t *testing.T) {
	store, _ := newTestStore(t)
	ctx := context.Background()
	issue := func() LeaseClaim {
		if _, err := store.Submit(ctx, jobSpec("job", "embed", "owner")); err != nil {
			t.Fatal(err)
		}
		leased, err := store.Lease(ctx, LeaseOptions{Owner: "same-runner", JobIDs: []string{"job"}})
		if err != nil {
			t.Fatal(err)
		}
		return leased[0].Job.LeaseClaim()
	}
	previous := issue()
	if _, err := store.Cancel(ctx, "job", "withdraw"); err != nil {
		t.Fatal(err)
	}
	current := issue()
	if previous == current {
		t.Fatal("lease identity reused")
	}
	if _, err := store.HeartbeatLease(ctx, previous, time.Minute); err == nil {
		t.Fatal("old heartbeat accepted")
	}
	if _, err := store.HeartbeatLease(ctx, current, time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestRescheduleRejectsWholePendingBatch(t *testing.T) {
	ctx := context.Background()
	for _, decision := range []capacity.Start{{Run: true}, {Hold: "noRoom", Reason: "batch too large"}} {
		var h *harness
		admission := AdmissionFunc(func(ctx context.Context, req StartRequest) (Lease, capacity.Start, error) {
			if len(req.JobIDs) != 2 {
				t.Fatalf("expected pair, got %v", req.JobIDs)
			}
			if _, err := h.store.Reschedule(ctx, req.JobIDs[1], h.clock.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if decision.Run {
				return releasedLease{}, decision, nil
			}
			return nil, decision, nil
		})
		h = newHarness(t, harnessOptions{Admission: admission})
		h.submit(t, jobSpec("a", "embed", "owner"), jobSpec("b", "embed", "owner"))
		result := h.mustTick(t)
		if result.Held != 0 || result.Ran != 0 || len(h.executor.seen()) != 0 {
			t.Fatalf("stale batch %+v", result)
		}
		for _, id := range []string{"a", "b"} {
			job := h.job(t, id)
			if job.State != StateQueued || job.Hold != "" || job.Attempts != 0 {
				t.Fatalf("partial update %+v", job)
			}
		}
		ready, err := h.store.Ready(ctx, nil, 10)
		if err != nil || len(ready) != 1 {
			t.Fatalf("ready after move %+v %v", ready, err)
		}
	}
}
