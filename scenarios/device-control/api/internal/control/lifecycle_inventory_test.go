package control

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type lifecyclePairingSession struct {
	started  chan struct{}
	release  chan struct{}
	closeErr error
	closes   atomic.Int32
}

func (*lifecyclePairingSession) Complete(context.Context, []byte) (strategy.PairResult, error) {
	return strategy.PairResult{}, nil
}

func (p *lifecyclePairingSession) Close() error {
	if p.closes.Add(1) == 1 {
		close(p.started)
	}
	<-p.release
	return p.closeErr
}

func TestLifecycleInventoryReportsActiveOwnersAndClearsAfterCompletion(t *testing.T) {
	s := newService(nil, nil)
	now := time.Now().UTC()
	s.sessionMu.Lock()
	s.sessions["lease-1"] = Session{ID: "lease-1", State: "held", ExpiresAt: now.Add(time.Minute)}
	s.activeCancels["lease-1"] = func() {}
	s.sessionMu.Unlock()
	s.mu.Lock()
	s.externalRecordings["recording-1"] = externalRecording{DeviceID: "device-1"}
	s.observerCancels["device-1"] = &observerJob{}
	s.pendingPairings["pairing-1"] = pendingPairing{deviceID: "device-2"}
	s.mu.Unlock()

	work, blockers, complete := s.LifecycleInventory(context.Background())
	if !complete {
		t.Fatal("known Device Control in-process owners should be completely inventoried")
	}
	for _, kind := range []string{"flows-and-cleanup", "durable-leases-and-recovery", "recordings", "observers", "pairing", "agents"} {
		if !hasLifecycleWork(work, kind) {
			t.Errorf("missing lifecycle owner %q in %+v", kind, work)
		}
	}
	if len(blockers) < 5 {
		t.Fatalf("active operation, lease, recording, observer and pairing should block: %+v", blockers)
	}

	s.sessionMu.Lock()
	delete(s.activeCancels, "lease-1")
	s.sessions["lease-1"] = Session{ID: "lease-1", State: "released", ExpiresAt: now}
	s.sessionMu.Unlock()
	s.mu.Lock()
	delete(s.externalRecordings, "recording-1")
	delete(s.observerCancels, "device-1")
	delete(s.pendingPairings, "pairing-1")
	s.mu.Unlock()

	work, blockers, complete = s.LifecycleInventory(context.Background())
	if !complete || len(blockers) != 0 {
		t.Fatalf("terminal owner state should have no blockers: complete=%v blockers=%+v", complete, blockers)
	}
	for _, item := range work {
		if item.GetStatus() != "idle" && item.GetStatus() != "completed" {
			t.Errorf("owner %q remains nonterminal after cleanup: %+v", item.GetKind(), item)
		}
	}
}

func TestQuiesceObserversWaitsForExitReceipt(t *testing.T) {
	s := newService(nil, nil)
	observerCtx, cancel := context.WithCancel(context.Background())
	job := &observerJob{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	s.observerCancels["device-1"] = job
	s.mu.Unlock()

	quiesced := make(chan error, 1)
	go func() { quiesced <- s.QuiesceObservers(context.Background()) }()
	select {
	case <-observerCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("quiesce did not request observer cancellation")
	}
	select {
	case err := <-quiesced:
		t.Fatalf("quiesce returned before the worker exit receipt: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	s.mu.Lock()
	if !s.observerCancels["device-1"].stopping {
		t.Fatal("observer inventory did not report stopping during cancellation")
	}
	delete(s.observerCancels, "device-1")
	s.mu.Unlock()
	close(job.done)
	select {
	case err := <-quiesced:
		if err != nil {
			t.Fatalf("quiesce returned error after observer exit: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("quiesce did not return after observer exit receipt")
	}
}

func TestQuiesceObserversPreservesBlockerOnIncompleteJob(t *testing.T) {
	s := newService(nil, nil)
	s.mu.Lock()
	s.observerCancels["device-1"] = &observerJob{cancel: func() {}}
	s.mu.Unlock()
	if err := s.QuiesceObservers(context.Background()); err == nil {
		t.Fatal("quiesce accepted an observer without a completion receipt")
	}
	_, blockers, complete := s.LifecycleInventory(context.Background())
	if !complete || len(blockers) == 0 {
		t.Fatalf("incomplete observer ownership must remain visible: complete=%v blockers=%+v", complete, blockers)
	}
	s.mu.Lock()
	s.startObserverLocked(devicedomain.Record{ID: "late-device", StrategyID: "polling-state"})
	_, admitted := s.observerCancels["late-device"]
	s.mu.Unlock()
	if admitted {
		t.Fatal("observer started after lifecycle quiescence began")
	}
}

func TestQuiesceObserversCancelsValidWorkersWhenAnotherOwnerIsMalformed(t *testing.T) {
	s := newService(nil, nil)
	observerCtx, cancelObserver := context.WithCancel(context.Background())
	valid := &observerJob{cancel: cancelObserver, done: make(chan struct{})}
	go func() {
		<-observerCtx.Done()
		s.mu.Lock()
		if s.observerCancels["valid-device"] == valid {
			delete(s.observerCancels, "valid-device")
		}
		s.mu.Unlock()
		close(valid.done)
	}()
	malformedCancelCalled := make(chan struct{})
	s.mu.Lock()
	s.observerCancels["valid-device"] = valid
	s.observerCancels["malformed-device"] = &observerJob{cancel: func() { close(malformedCancelCalled) }}
	s.observerCancels["missing-cancel-device"] = &observerJob{done: make(chan struct{})}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := s.QuiesceObservers(ctx)
	if err == nil || !strings.Contains(err.Error(), "missing cancellation or completion ownership") {
		t.Fatalf("quiesce error=%v, want explicit incomplete-owner error", err)
	}
	select {
	case <-observerCtx.Done():
	default:
		t.Fatal("valid sibling observer was not cancelled")
	}
	select {
	case <-valid.done:
	default:
		t.Fatal("quiesce returned before the valid sibling exit receipt")
	}
	select {
	case <-malformedCancelCalled:
	default:
		t.Fatal("cancellable malformed observer was not cancelled")
	}
	work, blockers, complete := s.LifecycleInventory(context.Background())
	if !complete || len(blockers) < 2 || lifecyclePairingStatus(work, "observer/malformed-device") != "stopping" || lifecyclePairingStatus(work, "observer/missing-cancel-device") != "stopping" {
		t.Fatalf("malformed owner must remain a visible lifecycle blocker: work=%+v blockers=%+v complete=%v", work, blockers, complete)
	}
	s.mu.Lock()
	if !s.observerAdmissionClosed {
		t.Fatal("observer admission reopened after incomplete quiescence")
	}
	s.mu.Unlock()
}

func TestLeaseFinishRetainsActiveOwnerUntilOperationCleanup(t *testing.T) {
	s := newService(nil, nil)
	session := Session{ID: "lease-1", DeviceID: "device-1", State: "held", LeaseToken: "token", ExpiresAt: time.Now().Add(time.Minute)}
	s.sessionMu.Lock()
	s.sessions[session.ID] = session
	s.sessionMu.Unlock()

	operationCtx, cleanup, err := s.registerSessionOperation(context.Background(), session, session.DeviceID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Release(session.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-operationCtx.Done():
	default:
		t.Fatal("lease finish did not cancel the active operation")
	}
	s.sessionMu.Lock()
	_, stillOwned := s.activeCancels[session.ID]
	s.sessionMu.Unlock()
	if !stillOwned {
		t.Fatal("lease finish removed active ownership before operation cleanup unwound")
	}
	cleanup()
	cleanup() // The cleanup completion receipt must be idempotent.
	s.sessionMu.Lock()
	_, stillOwned = s.activeCancels[session.ID]
	s.sessionMu.Unlock()
	if stillOwned {
		t.Fatal("operation cleanup did not release active ownership")
	}
}

func lifecyclePairingStatus(work []*commonv1.LifecycleWorkItem, id string) string {
	for _, item := range work {
		if item.GetId() == id {
			return item.GetStatus()
		}
	}
	return ""
}

func hasLifecycleWork(work []*commonv1.LifecycleWorkItem, kind string) bool {
	for _, item := range work {
		if item.GetKind() == kind {
			return true
		}
	}
	return false
}
