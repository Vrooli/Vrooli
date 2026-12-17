package desktopwebrtc

import (
	"context"
	"errors"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

func TestLifecycleInventoryTracksActivePendingAndCompletedSessions(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	work, blockers, complete := m.LifecycleInventory(context.Background())
	if !complete || len(work) != 1 || work[0].Status != "active" || len(blockers) != 1 {
		t.Fatalf("active inventory: work=%v blockers=%v complete=%v", work, blockers, complete)
	}

	request := &desktopv1.CloseSessionRequest{Session: s.Ref}
	m.mu.Lock()
	state := m.sessions[s.Ref.SessionId]
	state.revoked, state.cleanupPending = true, true
	state.captureDone = make(chan struct{})
	m.mu.Unlock()
	work, blockers, complete = m.LifecycleInventory(context.Background())
	if !complete || work[0].Status != "stopping" || len(blockers) != 1 {
		t.Fatalf("pending inventory: work=%v blockers=%v complete=%v", work, blockers, complete)
	}

	close(state.captureDone)
	if _, err := m.Close(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	work, blockers, complete = m.LifecycleInventory(context.Background())
	if !complete || work[0].Status != "completed" || len(blockers) != 0 {
		t.Fatalf("completed inventory: work=%v blockers=%v complete=%v", work, blockers, complete)
	}
}

func TestLifecycleInventoryKeepsFailedProviderCloseUnknown(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, closeErr: errors.New("provider close failed")}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: s.Ref}); err == nil {
		t.Fatal("expected provider close failure")
	}
	work, blockers, complete := m.LifecycleInventory(context.Background())
	if !complete || work[0].Status != "uncertain" || len(blockers) != 1 || blockers[0].Disposition != commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN {
		t.Fatalf("failed cleanup inventory: work=%v blockers=%v complete=%v", work, blockers, complete)
	}
}

type sharingFixture struct {
	fakeProvider
	prompt func(context.Context) error
}

func (p *sharingFixture) RequestSharing(ctx context.Context, _ string) error {
	if p.prompt != nil {
		return p.prompt(ctx)
	}
	return nil
}

func TestSharingShutdownDismissesThePendingDialog(t *testing.T) {
	started := make(chan struct{})
	p := &sharingFixture{prompt: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		return ErrSharingTimeout
	}}
	m := NewManager(p)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := m.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main"})
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	work, blockers, complete := m.LifecycleInventory(ctx)
	if !complete || len(work) != 1 || len(blockers) != 1 || work[0].Status != "pending" {
		t.Fatal(work, blockers)
	}
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrSharingTimeout) {
		t.Fatal(err)
	}
	if p.closes != 1 {
		t.Fatal("sharing provider was not closed exactly once")
	}
	work, blockers, complete = m.LifecycleInventory(ctx)
	if !complete || len(work) != 1 || len(blockers) != 0 || work[0].Status != "idle" {
		t.Fatal(work, blockers)
	}
}

func TestSharingRefusalKeepsTheAdmittedObserver(t *testing.T) {
	p := &sharingFixture{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, readOnly: true}}
	m := NewManager(p)
	ctx := t.Context()
	observer, err := m.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}); !errors.Is(err, ErrSharingViewOnly) {
		t.Fatal(err)
	}
	if p.closes != 0 {
		t.Fatal("sharing refusal closed another observer's grant")
	}
	if _, err = m.Close(ctx, &desktopv1.CloseSessionRequest{Session: observer.Ref}); err != nil || p.closes != 1 {
		t.Fatal(err, p.closes)
	}
}

func TestSharingTracksFailedCleanupWithoutIssuingANewGrant(t *testing.T) {
	requests := 0
	p := &sharingFixture{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, readOnly: true, closeErr: errors.New("fixture close failed")}, prompt: func(context.Context) error { requests++; return nil }}
	m := NewManager(p)
	req := &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}
	for range 2 {
		if _, err := m.Open(t.Context(), req); !errors.Is(err, ErrCleanupPending) {
			t.Fatal(err)
		}
	}
	if requests != 1 {
		t.Fatal("requested another grant during cleanup")
	}
	work, blockers, complete := m.LifecycleInventory(t.Context())
	if !complete || len(work) != 1 || len(blockers) != 1 || work[0].Status != "stopping" {
		t.Fatal(work, blockers)
	}
	p.closeErr = nil
	if err := m.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	work, blockers, complete = m.LifecycleInventory(t.Context())
	if !complete || len(work) != 1 || len(blockers) != 0 || work[0].Status != "idle" {
		t.Fatal(work, blockers)
	}
}
