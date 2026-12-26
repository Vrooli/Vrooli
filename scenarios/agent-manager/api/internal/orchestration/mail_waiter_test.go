package orchestration_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"github.com/google/uuid"
)

type mailStatusFixture struct {
	mu     sync.Mutex
	calls  int
	run    uuid.UUID
	handle string
	fail   bool
	expiry time.Time
}

func (f *mailStatusFixture) StatusForRun(_ context.Context, run uuid.UUID, handle string) (orchestration.MailReplyStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.run, f.handle = run, handle
	if f.fail {
		return orchestration.MailReplyStatus{}, errors.New("private upstream detail")
	}
	if f.expiry.IsZero() {
		f.expiry = time.Now().Add(time.Minute)
	}
	count := int64(0)
	if f.calls > 1 {
		count = 1
	}
	return orchestration.MailReplyStatus{Count: count, ExpiresAt: f.expiry}, nil
}

func TestMailWaiterRegistryUsesActualRunAndWakesOnPossibleReply(t *testing.T) {
	f := &mailStatusFixture{}
	waker := newRecordingWaker()
	registry := orchestration.NewAwaitRegistry(waker, orchestration.NewMailReplyWaiter(f, time.Millisecond))
	waker.reg = registry
	defer registry.Stop()
	run := uuid.New()
	registry.Register(run, handle(orchestration.ProducerMailReply, "opaque", nil))
	wake := waker.awaitWake(t)
	if wake.RunID != run || wake.TimedOut || !strings.Contains(wake.Result, "unverified") {
		t.Fatalf("wake %+v", wake)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls < 2 || f.run != run || f.handle != "opaque" {
		t.Fatalf("calls=%d run=%v handle=%q", f.calls, f.run, f.handle)
	}
}

func TestMailWaiterDoesNotLeakUpstreamErrors(t *testing.T) {
	f := &mailStatusFixture{fail: true}
	waiter := orchestration.NewMailReplyWaiter(f, time.Millisecond)
	if _, err := waiter.Wait(context.Background(), "opaque"); err == nil {
		t.Fatal("unscoped wait accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	_, err := waiter.(orchestration.RunWaiter).WaitForRun(ctx, uuid.New(), "opaque")
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "private upstream detail") {
		t.Fatalf("error %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls < 2 {
		t.Fatalf("unavailable status was not retried: %d calls", f.calls)
	}
}

type recoveringMailFixture struct {
	calls  int
	expiry time.Time
}

func (f *recoveringMailFixture) StatusForRun(context.Context, uuid.UUID, string) (orchestration.MailReplyStatus, error) {
	f.calls++
	switch f.calls {
	case 1:
		return orchestration.MailReplyStatus{ExpiresAt: f.expiry}, nil
	case 2, 3:
		return orchestration.MailReplyStatus{}, errors.New("temporary outage")
	default:
		return orchestration.MailReplyStatus{Count: 1, ExpiresAt: f.expiry}, nil
	}
}
func TestMailWaiterRecoversFromOutageWithoutWakingEarly(t *testing.T) {
	f := &recoveringMailFixture{expiry: time.Now().Add(time.Minute)}
	w := orchestration.NewMailReplyWaiter(f, time.Millisecond).(orchestration.RunWaiter)
	message, err := w.WaitForRun(context.Background(), uuid.New(), "opaque")
	if err != nil || f.calls != 4 || !strings.Contains(message, "unverified") {
		t.Fatalf("calls=%d message=%q err=%v", f.calls, message, err)
	}
}

func TestMailWaiterRecoveredParkUsesPersistedRunIdentity(t *testing.T) {
	reader := &recoveringMailFixture{expiry: time.Now().Add(time.Minute)}
	waker := newRecordingWaker()
	run := uuid.New()
	deadline := time.Now().Add(time.Minute)
	waker.parked = []*domain.Run{{ID: run, Status: domain.RunStatusParked, AwaitHandle: handle(orchestration.ProducerMailReply, "opaque", &deadline)}}
	registry := orchestration.NewAwaitRegistry(waker, orchestration.NewMailReplyWaiter(reader, time.Millisecond))
	waker.reg = registry
	defer registry.Stop()
	count, err := registry.RecoverParkedRuns(context.Background())
	if err != nil || count != 1 {
		t.Fatalf("recovery count=%d err=%v", count, err)
	}
	wake := waker.awaitWake(t)
	if wake.RunID != run || wake.TimedOut || !strings.Contains(wake.Result, "unverified") || reader.calls != 4 {
		t.Fatalf("wake=%+v calls=%d", wake, reader.calls)
	}
}

type failingAfterStatus struct {
	calls  int
	expiry time.Time
}

func (f *failingAfterStatus) StatusForRun(context.Context, uuid.UUID, string) (orchestration.MailReplyStatus, error) {
	f.calls++
	if f.calls == 1 {
		return orchestration.MailReplyStatus{ExpiresAt: f.expiry}, nil
	}
	return orchestration.MailReplyStatus{}, errors.New("unavailable")
}
func TestMailWaiterOutageAtExpiryReportsUnknown(t *testing.T) {
	f := &failingAfterStatus{expiry: time.Now().Add(15 * time.Millisecond)}
	message, err := orchestration.NewMailReplyWaiter(f, time.Millisecond).(orchestration.RunWaiter).WaitForRun(context.Background(), uuid.New(), "opaque")
	if err != nil || f.calls < 2 || !strings.Contains(message, "unknown") {
		t.Fatalf("calls=%d message=%q err=%v", f.calls, message, err)
	}
}

type waitingMailFixture struct {
	expires time.Time
	calls   chan struct{}
}

func (f waitingMailFixture) StatusForRun(context.Context, uuid.UUID, string) (orchestration.MailReplyStatus, error) {
	select {
	case f.calls <- struct{}{}:
	default:
	}
	return orchestration.MailReplyStatus{ExpiresAt: f.expires}, nil
}

func TestMailWaiterHonorsCancellationAndExpiry(t *testing.T) {
	f := waitingMailFixture{expires: time.Now().Add(time.Hour), calls: make(chan struct{}, 1)}
	w := orchestration.NewMailReplyWaiter(f, time.Hour).(orchestration.RunWaiter)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := w.WaitForRun(ctx, uuid.New(), "opaque"); done <- err }()
	<-f.calls
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel err=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("wait ignored cancellation")
	}
	f.expires = time.Now().Add(-time.Second)
	message, err := orchestration.NewMailReplyWaiter(f, time.Hour).(orchestration.RunWaiter).WaitForRun(context.Background(), uuid.New(), "opaque")
	if err != nil || !strings.Contains(message, "expired") || !strings.Contains(message, "unknown") {
		t.Fatalf("expiry result=%q err=%v", message, err)
	}
}
