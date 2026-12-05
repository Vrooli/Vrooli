package residency

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func leaseFixture(t *testing.T) (*LeaseRegistry, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var loads, admissions atomic.Int32
	reg := &LeaseRegistry{Path: filepath.Join(t.TempDir(), "leases.json"), Now: func() time.Time { return time.Unix(100, 0) }}
	reg.LoadSlot = func(context.Context) (func(), error) { return func() {}, nil }
	reg.Hooks = LeaseHooks{
		Identity:       func(context.Context, string) (string, error) { return "sha256:abc", nil },
		Admit:          func(context.Context, int64) (bool, string, error) { admissions.Add(1); return true, "", nil },
		EnsureResident: func(context.Context, string, int64) error { loads.Add(1); return nil },
	}
	return reg, &loads, &admissions
}

func fixtureRequest() LeaseRequest {
	return LeaseRequest{Owner: "device-control", Role: "decide.local.accurate", Model: "laya", Digest: "sha256:abc", MaxDwell: time.Minute, QueueTimeout: time.Second, DeclaredVRAMBytes: 4 << 30}
}

func TestLeaseExpiresAndCannotBeRenewed(t *testing.T) {
	reg, _, _ := leaseFixture(t)
	lease, err := reg.Acquire(t.Context(), fixtureRequest())
	if err != nil {
		t.Fatal(err)
	}
	reg.Now = func() time.Time { return lease.ExpiresAt }
	active, err := reg.Active("laya")
	if err != nil || len(active) != 0 {
		t.Fatalf("expired active=%v err=%v", active, err)
	}
	if _, err := reg.Renew(lease.ID, lease.Owner, time.Minute); err == nil {
		t.Fatal("expired lease renewed")
	}
}

func TestAcquireReportsColdWarmAndObservedVRAMSeparatelyFromDeclaration(t *testing.T) {
	reg, _, _ := leaseFixture(t)
	var observations int
	reg.Hooks.InspectResident = func(context.Context, string, string) (bool, int64, error) {
		observations++
		if observations == 1 {
			return false, 0, nil
		}
		return true, 3 << 30, nil
	}
	request := fixtureRequest()
	lease, err := reg.Acquire(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if observations != 2 || lease.ResidentBeforeAcquire || !lease.MemoryObserved || lease.EnsureResidentMS < 0 || lease.ObservedVRAMBytes != 3<<30 || lease.DeclaredVRAMBytes != request.DeclaredVRAMBytes {
		t.Fatalf("lease residency measurement=%+v observations=%d declaration=%d", lease, observations, request.DeclaredVRAMBytes)
	}
	// The fixture's observed 3 GiB is intentionally different from the 4 GiB
	// policy ask: observed use and broker declaration must remain separate.
}

func TestDigestMismatchDoesNotAdmitOrLoad(t *testing.T) {
	reg, loads, admissions := leaseFixture(t)
	reg.Hooks.Identity = func(context.Context, string) (string, error) { return "sha256:other", nil }
	request := fixtureRequest()
	if _, err := reg.Acquire(t.Context(), request); err == nil {
		t.Fatal("digest mismatch acquired")
	}
	if loads.Load() != 0 || admissions.Load() != 0 {
		t.Fatalf("load=%d admission=%d", loads.Load(), admissions.Load())
	}
}

func TestBrokerRefusalDoesNotLoadOrPersist(t *testing.T) {
	reg, loads, _ := leaseFixture(t)
	reg.Hooks.Admit = func(context.Context, int64) (bool, string, error) { return false, "full", nil }
	if _, err := reg.Acquire(t.Context(), fixtureRequest()); err == nil {
		t.Fatal("broker refusal acquired")
	}
	if loads.Load() != 0 {
		t.Fatalf("load=%d", loads.Load())
	}
	active, err := reg.Active("laya")
	if err != nil || len(active) != 0 {
		t.Fatalf("active=%v err=%v", active, err)
	}
}

func TestQueueTimeoutDoesNotVerifyAdmitOrLoad(t *testing.T) {
	reg, loads, admissions := leaseFixture(t)
	reg.LoadSlot = func(context.Context) (func(), error) { return nil, context.DeadlineExceeded }
	if _, err := reg.Acquire(t.Context(), fixtureRequest()); err == nil {
		t.Fatal("queue timeout acquired")
	}
	if loads.Load() != 0 || admissions.Load() != 0 {
		t.Fatalf("load=%d admission=%d", loads.Load(), admissions.Load())
	}
}

func TestQueueTimeoutOnlyBoundsWaitingAndNotOwnerLoad(t *testing.T) {
	reg, loads, admissions := leaseFixture(t)
	reg.LoadSlot = func(context.Context) (func(), error) { return func() {}, nil }
	reg.Hooks.EnsureResident = func(ctx context.Context, _ string, _ int64) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
			loads.Add(1)
			return nil
		}
	}
	request := fixtureRequest()
	request.QueueTimeout = time.Millisecond
	if _, err := reg.Acquire(t.Context(), request); err != nil {
		t.Fatalf("queue deadline leaked past slot acquisition: %v", err)
	}
	if loads.Load() != 1 || admissions.Load() != 1 {
		t.Fatalf("load=%d admission=%d", loads.Load(), admissions.Load())
	}
}

func TestConcurrentAcquiresShareSerializedLoadSlotAndAccounting(t *testing.T) {
	reg, loads, admissions := leaseFixture(t)
	semaphore := make(chan struct{}, 1)
	reg.LoadSlot = func(ctx context.Context) (func(), error) {
		select {
		case semaphore <- struct{}{}:
			return func() { <-semaphore }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := reg.Acquire(t.Context(), fixtureRequest()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	active, err := reg.Active("laya")
	if err != nil || len(active) != 12 {
		t.Fatalf("active=%d err=%v", len(active), err)
	}
	if loads.Load() != 12 || admissions.Load() != 12 {
		t.Fatalf("load=%d admission=%d", loads.Load(), admissions.Load())
	}
}

func TestLeaseOwnershipAndReleaseAreIdempotent(t *testing.T) {
	reg, _, _ := leaseFixture(t)
	lease, err := reg.Acquire(t.Context(), fixtureRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Renew(lease.ID, "other", time.Minute); err == nil {
		t.Fatal("foreign owner renewed lease")
	}
	if ok, err := reg.Release(lease.ID, "other"); err != nil || ok {
		t.Fatalf("foreign release=%v err=%v", ok, err)
	}
	for i := 0; i < 2; i++ {
		if _, err := reg.Release(lease.ID, lease.Owner); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenewAndReleaseUseTheSameSerializedLoadSlot(t *testing.T) {
	reg, _, _ := leaseFixture(t)
	var slots atomic.Int32
	reg.LoadSlot = func(context.Context) (func(), error) { slots.Add(1); return func() {}, nil }
	lease, err := reg.Acquire(t.Context(), fixtureRequest())
	if err != nil {
		t.Fatal(err)
	}
	var refreshed atomic.Int32
	reg.Hooks.Refresh = func(_ context.Context, got Lease, dwell time.Duration) error {
		if got.ID != lease.ID || dwell != 2*time.Minute {
			t.Errorf("refresh lease=%+v dwell=%s", got, dwell)
		}
		refreshed.Add(1)
		return nil
	}
	if _, err := reg.RenewContext(t.Context(), lease.ID, lease.Owner, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.ReleaseContext(t.Context(), lease.ID, lease.Owner); err != nil {
		t.Fatal(err)
	}
	if slots.Load() != 3 || refreshed.Load() != 1 {
		t.Fatalf("slots=%d refresh=%d, want 3 and 1", slots.Load(), refreshed.Load())
	}
}

func TestIdentityProbeErrorsFailClosed(t *testing.T) {
	reg, loads, _ := leaseFixture(t)
	reg.Hooks.Identity = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	if _, err := reg.Acquire(t.Context(), fixtureRequest()); err == nil {
		t.Fatal("identity probe failure acquired")
	}
	if loads.Load() != 0 {
		t.Fatalf("load=%d", loads.Load())
	}
}
