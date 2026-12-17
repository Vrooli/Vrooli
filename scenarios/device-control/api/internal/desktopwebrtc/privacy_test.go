package desktopwebrtc

import (
	"context"
	"errors"
	"testing"
	"time"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/proto"
)

type pauseCaptureProvider struct {
	fakeProvider
	captures chan context.Context
	finish   chan struct{}
}

func (p *pauseCaptureProvider) CaptureVP8(ctx context.Context, _ CaptureTarget) ([]byte, time.Duration, error) {
	p.captures <- ctx
	<-p.finish // Simulate a provider completing acquisition after cancellation.
	return []byte{0x10, 0, 0}, 33 * time.Millisecond, nil
}

func TestManualPreviewPauseCancelsBothPeersAndDiscardsTheirQueuedFrames(t *testing.T) {
	provider := &pauseCaptureProvider{
		fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY},
		captures:     make(chan context.Context, 4),
		finish:       make(chan struct{}),
	}
	m := NewManager(provider)
	var controller *desktopv1.DesktopSession
	var peers []*PionPeer
	for i := range 2 {
		session, err := m.Open(t.Context(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: i == 0})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			controller = session
		}
		peer := &PionPeer{videoQueue: NewBoundedQueue[queuedVideo](3)}
		if _, err := peer.videoQueue.Push(queuedVideo{}, true); err != nil {
			t.Fatal(err)
		}
		peers = append(peers, peer)
		m.mu.Lock()
		m.sessions[session.Ref.SessionId].peer = peer
		m.mu.Unlock()
		m.startCapture(session.Ref.SessionId, "main")
		t.Cleanup(func() { m.Revoke(session.Ref.SessionId) })
	}
	t.Cleanup(func() { close(provider.finish) })
	waitCapture := func() context.Context {
		t.Helper()
		select {
		case capture := <-provider.captures:
			return capture
		case <-time.After(time.Second):
			t.Fatal("peer capture did not begin")
			return nil
		}
	}
	started := []context.Context{waitCapture(), waitCapture()}
	change := &desktopv1.SetPreviewPrivacyRequest{Session: controller.Ref, LeaseId: controller.LeaseId, LeaseEpoch: controller.LeaseEpoch, Paused: proto.Bool(true)}
	if _, err := m.SetPreviewPrivacy(change); err != nil {
		t.Fatal(err)
	}
	for i, capture := range started {
		select {
		case <-capture.Done():
		case <-time.After(time.Second):
			t.Fatal("privacy pause did not interrupt capture")
		}
		if peers[i].videoQueue.Len() != 0 {
			t.Fatal("privacy pause left old video in a peer's queue")
		}
	}

	change.Paused = proto.Bool(false)
	if _, err := m.SetPreviewPrivacy(change); err != nil {
		t.Fatal(err)
	}
	provider.finish <- struct{}{}
	provider.finish <- struct{}{}
	waitCapture()
	waitCapture()
	for _, peer := range peers {
		if peer.videoQueue.Len() != 0 {
			t.Fatal("pre-pause capture returned pixels after resume")
		}
	}
}

func TestManualPreviewPauseFencesDisplayViewersAndSurvivesHandoff(t *testing.T) {
	ctx := t.Context()
	provider := &frameProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}}
	manager := NewManager(provider)
	now := time.Now()
	manager.now = func() time.Time { return now }
	open := func(control bool) *desktopv1.DesktopSession {
		t.Helper()
		now = now.Add(time.Millisecond)
		session, err := manager.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: control})
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	controller, viewer := open(true), open(false)
	setPrivacy := func(s *desktopv1.DesktopSession, paused bool) (*desktopv1.SetPreviewPrivacyResponse, error) {
		return manager.SetPreviewPrivacy(&desktopv1.SetPreviewPrivacyRequest{Session: s.GetRef(), LeaseId: s.GetLeaseId(), LeaseEpoch: s.GetLeaseEpoch(), Paused: proto.Bool(paused)})
	}
	verifyPrivacy := func(s *desktopv1.DesktopSession, paused bool) {
		t.Helper()
		receipt, err := setPrivacy(s, paused)
		if err != nil || receipt.Paused == nil || receipt.GetPaused() != paused {
			t.Fatalf("preview pause=%v receipt: %v, %v", paused, receipt, err)
		}
	}
	ready, err := manager.Readiness(ctx, surface(), "main")
	if err != nil || !ready.GetPreviewPrivacyAllowed() || ready.GetPreviewPaused() {
		t.Fatalf("initial readiness: %v, %v", ready, err)
	}
	if _, err := setPrivacy(viewer, true); !errors.Is(err, ErrNotControl) {
		t.Fatalf("viewer pause: %v", err)
	}
	wrongSurface := proto.CloneOf(controller)
	wrongSurface.Ref.Surface.SurfaceId = "other"
	if _, err := setPrivacy(wrongSurface, true); !errors.Is(err, ErrNotControl) {
		t.Fatalf("wrong-surface pause: %v", err)
	}
	if _, err := manager.SetPreviewPrivacy(&desktopv1.SetPreviewPrivacyRequest{Session: controller.Ref, LeaseId: controller.LeaseId, LeaseEpoch: controller.LeaseEpoch}); !errors.Is(err, ErrInvalidCall) {
		t.Fatalf("omitted decision: %v", err)
	}
	readViewer := &desktopv1.ReadFrameRequest{Session: viewer.Ref, LeaseId: viewer.LeaseId, LeaseEpoch: viewer.LeaseEpoch}
	provider.beforeCapture = func() {
		verifyPrivacy(controller, true)
		verifyPrivacy(controller, false)
	}
	if frame, err := manager.ReadFrame(ctx, readViewer); frame != nil || !errors.Is(err, ErrPreviewPaused) {
		t.Fatalf("cross-transition JPEG escaped: %v, %v", frame, err)
	}
	provider.beforeCapture = func() { t.Error("native capture invoked during privacy pause") }
	verifyPrivacy(controller, true)
	if frame, err := manager.ReadFrame(ctx, readViewer); frame != nil || !errors.Is(err, ErrPreviewPaused) {
		t.Fatalf("viewer during privacy pause: %v, %v", frame, err)
	}
	if _, err := manager.Input(ctx, &desktopv1.InputRequest{Session: controller.Ref, LeaseId: controller.LeaseId, LeaseEpoch: controller.LeaseEpoch,
		DisplayId: controller.SelectedDisplayId, GeometryRevision: controller.GeometryRevision,
		Action: &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: desktopv1.KeyAction_KIND_PRESS, Key: "x"}}},
	}); err != nil || provider.inputs != 1 {
		t.Fatalf("native input while paused: %v, inputs: %d", err, provider.inputs)
	}
	released, err := manager.ReleaseControl(ctx, &desktopv1.ReleaseControlRequest{Session: controller.Ref, LeaseId: controller.LeaseId, LeaseEpoch: controller.LeaseEpoch})
	if err != nil || !released.GetPreviewPaused() {
		t.Fatalf("release lost preview state: %v, %v", released, err)
	}
	taken, err := manager.TakeControl(ctx, &desktopv1.TakeControlRequest{Session: controller.Ref, Takeover: true})
	if err != nil || !taken.GetPreviewPaused() {
		t.Fatalf("takeover lost preview state: %v, %v", taken, err)
	}
	if _, err := setPrivacy(controller, false); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("previous controller epoch resumed preview: %v", err)
	}
	if _, err := manager.Close(ctx, &desktopv1.CloseSessionRequest{Session: controller.Ref}); err != nil {
		t.Fatal(err)
	}
	ready, err = manager.Readiness(ctx, surface(), "main")
	if err != nil || !ready.GetPreviewPaused() {
		t.Fatalf("reopen readiness: %v, %v", ready, err)
	}
	reconnected := open(true)
	if !reconnected.GetPreviewPaused() {
		t.Fatal("reconnect lost display privacy")
	}
	verifyPrivacy(reconnected, false)
	provider.beforeCapture = nil
	now = now.Add(time.Second)
	if frame, err := manager.ReadFrame(ctx, readViewer); err != nil || len(frame.GetJpeg()) == 0 {
		t.Fatalf("viewer did not resume: %v, %v", frame, err)
	}
}

func TestUnsupportedPreviewOwnerDoesNotAdvertiseManualCapturePrivacy(t *testing.T) {
	manager := NewManager(&fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY})
	ready, err := manager.Readiness(t.Context(), surface(), "main")
	if err != nil || ready.GetPreviewPrivacyAllowed() {
		t.Fatalf("privacy capability on an owner with no capture: %v, %v", ready, err)
	}
	if _, err := manager.SetPreviewPrivacy(&desktopv1.SetPreviewPrivacyRequest{
		Session: &commonv1.SessionRef{SessionId: "session"}, LeaseId: "lease", LeaseEpoch: 1, Paused: proto.Bool(true),
	}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("unsupported privacy request: %v", err)
	}
}
