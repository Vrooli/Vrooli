package desktopwebrtc

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type fakeProvider struct {
	noCapture, readOnly, noClipboard bool
	ready                            desktopv1.ReadinessState
	relativePointer                  bool
	selectedDisplay                  string
	clipboard                        string
	inputs                           int
	releases                         int
	closes                           int
	releaseSignal                    chan struct{}
	releaseErr                       error
	closeErr                         error
}

type captureProvider struct {
	fakeProvider
	captures   chan struct{}
	captureErr error
}

type blockingInputProvider struct {
	fakeProvider
	entered, release chan struct{}
}

type orderedReleaseProvider struct {
	fakeProvider
	inputEntered  chan struct{}
	inputFinish   chan struct{}
	releaseStart  chan struct{}
	releaseFinish chan struct{}
}

func (p *orderedReleaseProvider) ApplyInput(ctx context.Context, _ *desktopv1.InputRequest) error {
	close(p.inputEntered)
	select {
	case <-p.inputFinish:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *orderedReleaseProvider) ReleaseHeld(context.Context) error {
	close(p.releaseStart)
	<-p.releaseFinish
	p.fakeProvider.releases++
	return nil
}

type blockingCaptureProvider struct {
	fakeProvider
	entered, release, finished chan struct{}
}

func (p *blockingCaptureProvider) CaptureVP8(context.Context, CaptureTarget) ([]byte, time.Duration, error) {
	close(p.entered)
	<-p.release // Deliberately ignore cancellation to test the owner boundary.
	close(p.finished)
	return nil, 0, errors.New("capture stopped")
}

func (p *blockingInputProvider) ApplyInput(ctx context.Context, _ *desktopv1.InputRequest) error {
	close(p.entered)
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestIceConfigurationPreservesEphemeralTURNMetadata(t *testing.T) {
	configuration := iceConfiguration([]*desktopv1.IceServer{
		{Url: "turn:relay.example", Username: "user", Credential: "credential"},
	})
	if len(configuration.ICEServers) != 1 || configuration.ICEServers[0].URLs[0] != "turn:relay.example" || configuration.ICEServers[0].Credential != "credential" {
		t.Fatalf("configuration = %+v", configuration)
	}
}

func (p *captureProvider) CaptureVP8(context.Context, CaptureTarget) ([]byte, time.Duration, error) {
	select {
	case p.captures <- struct{}{}:
	default:
	}
	if p.captureErr != nil {
		return nil, 0, p.captureErr
	}
	return []byte{0x10, 0x00, 0x00}, 33 * time.Millisecond, nil
}

func (f *fakeProvider) Readiness(context.Context, string) (*desktopv1.DesktopReadiness, error) {
	display := f.selectedDisplay
	if display == "" {
		display = "main"
	}
	return &desktopv1.DesktopReadiness{State: f.ready, CaptureAllowed: !f.noCapture, InputAllowed: !f.readOnly, ClipboardAllowed: !f.noClipboard, ReasonCode: "fixture", SelectedDisplayId: display, GeometryRevision: "geometry-1", RelativePointerAllowed: f.relativePointer}, nil
}

func TestManagerRequiresAdvertisedRelativePointerCapability(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, relativePointer: allowed}
		m := NewManager(p)
		s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
		if err != nil {
			t.Fatal(err)
		}
		req := &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, DisplayId: "main", GeometryRevision: s.GeometryRevision, Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "main", X: 1}}}}
		_, err = m.Input(context.Background(), req)
		if allowed && (err != nil || p.inputs != 1) {
			t.Fatalf("advertised input: err=%v inputs=%d", err, p.inputs)
		}
		if !allowed && (!errors.Is(err, ErrInvalidCall) || p.inputs != 0) {
			t.Fatalf("unadvertised input: err=%v inputs=%d", err, p.inputs)
		}
	}
}

func TestManagerRejectsInvalidRelativePointerBeforeProvider(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, relativePointer: true}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, pointer := range []*desktopv1.PointerAction{
		{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "other", X: 1},
		{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "main", X: 2049},
		{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "main", X: math.NaN()},
		{Kind: desktopv1.PointerAction_KIND_RELATIVE_DOWN, DisplayId: "main", X: 1, Button: desktopv1.PointerAction_BUTTON_PRIMARY},
	} {
		req := &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, DisplayId: "main", GeometryRevision: s.GeometryRevision, Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: pointer}}}
		if _, err := m.Input(context.Background(), req); !errors.Is(err, ErrInvalidCall) {
			t.Fatalf("pointer=%v err=%v", pointer, err)
		}
	}
	if p.inputs != 0 {
		t.Fatalf("provider received %d invalid actions", p.inputs)
	}
}
func (f *fakeProvider) ApplyInput(context.Context, *desktopv1.InputRequest) error {
	f.inputs++
	return nil
}
func (f *fakeProvider) ReadClipboard(context.Context) (string, error) { return f.clipboard, nil }
func (f *fakeProvider) WriteClipboard(_ context.Context, text string) error {
	f.clipboard = text
	return nil
}
func (f *fakeProvider) ReleaseHeld(context.Context) error {
	f.releases++
	if f.releaseSignal != nil {
		select {
		case <-f.releaseSignal:
		default:
			close(f.releaseSignal)
		}
	}
	return f.releaseErr
}
func (f *fakeProvider) Close(context.Context) error {
	f.closes++
	return f.closeErr
}

func surface() *commonv1.SurfaceRef {
	return &commonv1.SurfaceRef{SurfaceId: "desktop", OwnerScenario: "device-control", Target: &commonv1.TargetRef{OwnerScenario: "device-control", ResourceId: "minimouse"}}
}

func TestManagerRefusesNotReadyAndRequiresExplicitDisplay(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_NO_SESSION}
	m := NewManager(p)
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}); err == nil {
		t.Fatal("expected no-session readiness refusal")
	}
	p.ready = desktopv1.ReadinessState_READINESS_STATE_READY
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), Control: true}); err != ErrInvalidCall {
		t.Fatalf("missing display error = %v", err)
	}
}

func TestManagerReleaseControlIsBoundedAndIdempotent(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	opened, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	request := &desktopv1.ReleaseControlRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch}
	if _, err := m.ReleaseControl(context.Background(), &desktopv1.ReleaseControlRequest{Session: opened.Ref, LeaseId: "foreign", LeaseEpoch: opened.LeaseEpoch}); !errors.Is(err, ErrNotControl) {
		t.Fatalf("foreign lease release error = %v", err)
	}
	if p.releases != 0 {
		t.Fatalf("foreign release effects = %d", p.releases)
	}
	if _, err := m.ReleaseControl(context.Background(), &desktopv1.ReleaseControlRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch + 1}); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("stale lease release error = %v", err)
	}
	if p.releases != 0 {
		t.Fatalf("stale release effects = %d", p.releases)
	}
	released, err := m.ReleaseControl(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if released.Controller || released.LeaseEpoch != opened.LeaseEpoch+1 || p.releases != 1 {
		t.Fatalf("release state = controller %v epoch %d effects %d", released.Controller, released.LeaseEpoch, p.releases)
	}
	retry, err := m.ReleaseControl(context.Background(), request)
	if err != nil {
		t.Fatalf("duplicate retry: %v", err)
	}
	if retry.Controller || retry.LeaseEpoch != released.LeaseEpoch || p.releases != 1 {
		t.Fatalf("retry state = controller %v epoch %d effects %d", retry.Controller, retry.LeaseEpoch, p.releases)
	}
	if _, err := m.ReleaseControl(context.Background(), &desktopv1.ReleaseControlRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch + 1}); !errors.Is(err, ErrNotControl) {
		t.Fatalf("stale completed binding error = %v", err)
	}
}

func TestManagerReleaseControlDrainsActionsAndReleasesBeforeRevocation(t *testing.T) {
	p := &orderedReleaseProvider{inputEntered: make(chan struct{}), inputFinish: make(chan struct{}), releaseStart: make(chan struct{}), releaseFinish: make(chan struct{})}
	p.ready = desktopv1.ReadinessState_READINESS_STATE_READY
	p.relativePointer = true
	m := NewManager(p)
	opened, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	inputDone := make(chan error, 1)
	go func() {
		_, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch, DisplayId: "main", GeometryRevision: "geometry-1", CommandId: "in-flight", Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_RELATIVE_DOWN, DisplayId: "main", Button: desktopv1.PointerAction_BUTTON_PRIMARY}}}})
		inputDone <- err
	}()
	<-p.inputEntered
	type releaseResult struct {
		session *desktopv1.DesktopSession
		err     error
	}
	releaseDone := make(chan releaseResult, 1)
	go func() {
		s, err := m.ReleaseControl(context.Background(), &desktopv1.ReleaseControlRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch})
		releaseDone <- releaseResult{s, err}
	}()
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		releasing := m.sessions[opened.Ref.GetSessionId()].releasing
		m.mu.Unlock()
		if releasing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("release did not close the mutation gate")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-p.releaseStart:
		t.Fatal("held input release began before the in-flight action completed")
	default:
	}
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: opened.Ref, LeaseId: opened.LeaseId, LeaseEpoch: opened.LeaseEpoch, DisplayId: "main", GeometryRevision: "geometry-1", CommandId: "after-release-start", Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_RELATIVE_MOVE, DisplayId: "main", X: 1}}}}); !errors.Is(err, ErrNotControl) {
		t.Fatalf("action accepted after release gate closed: %v", err)
	}
	close(p.inputFinish)
	if err := <-inputDone; err != nil {
		t.Fatal(err)
	}
	<-p.releaseStart
	// While native held-input cleanup is running, controller authority is still
	// recorded, but action requests remain fenced by the release gate.
	m.mu.Lock()
	controllerDuringRelease := m.sessions[opened.Ref.SessionId].session.Controller
	m.mu.Unlock()
	if !controllerDuringRelease {
		t.Fatal("controller authority revoked before held input cleanup")
	}
	close(p.releaseFinish)
	result := <-releaseDone
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.session.Controller || result.session.LeaseEpoch != opened.LeaseEpoch+1 || p.releases != 1 {
		t.Fatalf("final state = controller %v epoch %d releases %d", result.session.Controller, result.session.LeaseEpoch, p.releases)
	}
}

func TestManagerRejectsMalformedSessionCalls(t *testing.T) {
	m := NewManager(&fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY})
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: &commonv1.SurfaceRef{SurfaceId: "desktop"}, DisplayId: "main"}); err != ErrInvalidCall {
		t.Fatalf("missing target error=%v", err)
	}
	if _, err := m.AttachViewer(context.Background(), nil); err != ErrInvalidCall {
		t.Fatalf("nil viewer error=%v", err)
	}
	if _, err := m.TakeControl(context.Background(), nil); err != ErrInvalidCall {
		t.Fatalf("nil takeover error=%v", err)
	}
	if _, err := m.Close(context.Background(), nil); err != ErrInvalidCall {
		t.Fatalf("nil close error=%v", err)
	}
}

func TestProviderCloseWaitsForRevokedSessionWork(t *testing.T) {
	provider := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(provider)
	m.sessions["pending"] = &state{
		session:        &desktopv1.DesktopSession{},
		revoked:        true,
		cleanupPending: true,
		inFlight:       1,
	}
	if err := m.closeProviderIfIdleLocked(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if provider.closes != 0 {
		t.Fatalf("provider closed while revoked session still had work: closes=%d", provider.closes)
	}
}

func TestManagerFencesRequestedDisplayAndControllerExclusivity(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, selectedDisplay: "other"}
	m := NewManager(p)
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}); err == nil {
		t.Fatal("expected selected-display mismatch refusal")
	}
	p.selectedDisplay = "main"
	first, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}); err != ErrNotControl {
		t.Fatalf("second controller error=%v, want=%v", err, ErrNotControl)
	}
	if !m.Revoke(first.GetRef().GetSessionId()) {
		t.Fatal("expected first controller revoke")
	}
}

func TestManagerEnforcesControllerEpochAndExplicitClipboard(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true, Clipboard: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.AttachViewer(context.Background(), &desktopv1.AttachViewerRequest{Session: s.Ref}); err != nil {
		t.Fatal(err)
	}
	stale := &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch + 1, DisplayId: "main", GeometryRevision: s.GeometryRevision, CommandId: "stale"}
	if receipt, err := m.Input(context.Background(), stale); err != ErrStaleEpoch || receipt.GetOutcome() != desktopv1.InputOutcome_INPUT_OUTCOME_REJECTED {
		t.Fatalf("stale input receipt=%v err=%v", receipt, err)
	}
	valid := &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, DisplayId: "main", GeometryRevision: s.GeometryRevision, CommandId: "click", Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK}}}}
	if receipt, err := m.Input(context.Background(), valid); err != nil || receipt.GetOutcome() != desktopv1.InputOutcome_INPUT_OUTCOME_ACCEPTED || p.inputs != 1 {
		t.Fatalf("valid input receipt=%v err=%v inputs=%d", receipt, err, p.inputs)
	}
	wrongGeometry := proto.Clone(valid).(*desktopv1.InputRequest)
	wrongGeometry.GeometryRevision = "stale-geometry"
	if receipt, err := m.Input(context.Background(), wrongGeometry); err == nil || receipt.GetOutcome() != desktopv1.InputOutcome_INPUT_OUTCOME_REJECTED {
		t.Fatalf("stale geometry receipt=%v err=%v", receipt, err)
	}
	clip := &desktopv1.ClipboardRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Direction: desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_TO_DESKTOP, Text: "héllo", CommandId: "clip"}
	if receipt, err := m.Clipboard(context.Background(), clip); err != nil || receipt.GetOutcome() != desktopv1.InputOutcome_INPUT_OUTCOME_ACCEPTED {
		t.Fatalf("clipboard receipt=%v err=%v", receipt, err)
	}
	if p.clipboard != "héllo" {
		t.Fatalf("clipboard = %q", p.clipboard)
	}
	if !m.Revoke(s.Ref.SessionId) {
		t.Fatal("expected revoke")
	}
	if _, err := m.Input(context.Background(), valid); err != ErrRevoked {
		t.Fatalf("post-revoke error = %v", err)
	}
}

func TestManagerRejectsSignalWithoutGeneration(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Signal(context.Background(), &desktopv1.DesktopSignalRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER, Payload: []byte(`{"type":"offer"}`)}); err != ErrInvalidCall {
		t.Fatalf("missing generation error=%v", err)
	}
}

func TestManagerRejectsMalformedSignalBeforeCreatingPeer(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Signal(context.Background(), &desktopv1.DesktopSignalRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER, Generation: "generation-1", Payload: []byte("not-json")}); err == nil {
		t.Fatal("expected malformed offer refusal")
	}
	m.newPeer = func(context.Context, webrtc.Configuration, DataMessageHandler) (*PionPeer, error) {
		t.Error("unbound ICE or empty offer started peer setup")
		return nil, ErrInvalidCall
	}
	for _, kind := range []desktopv1.DesktopSignalKind{desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER, desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE} {
		_, err := m.Signal(t.Context(), &desktopv1.DesktopSignalRequest{
			Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch,
			Kind: kind, Generation: "pending", Payload: []byte(`{}`),
		})
		if !errors.Is(err, ErrInvalidCall) {
			t.Fatalf("unbound signal %v was admitted: %v", kind, err)
		}
	}
	m.mu.Lock()
	peer := m.sessions[s.Ref.GetSessionId()].peer
	m.mu.Unlock()
	if peer != nil {
		t.Fatal("malformed offer created a peer")
	}
}

func TestManagerTakeoverDemotesExistingController(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	controller, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: false}); err != ErrNotControl {
		t.Fatalf("non-takeover result=%v, want=%v", err, ErrNotControl)
	}
	claimed, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: true})
	if err != nil || !claimed.GetController() {
		t.Fatalf("takeover session=%v err=%v", claimed, err)
	}
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: controller.Ref, LeaseId: controller.LeaseId, LeaseEpoch: controller.LeaseEpoch, DisplayId: "main", GeometryRevision: "geometry-1", CommandId: "old-controller", Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, DisplayId: "main"}}}}); err != ErrNotControl {
		t.Fatalf("demoted controller input error=%v, want=%v", err, ErrNotControl)
	}
	if p.releases != 1 {
		t.Fatalf("takeover releases=%d, want=1", p.releases)
	}
}

func TestManagerReapsExpiredSessionResources(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	m.now = func() time.Time { return now }
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true, TtlSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: s.Ref}); err != ErrRevoked {
		t.Fatalf("expired input error=%v, want=%v", err, ErrRevoked)
	}
	if _, ok := m.sessions[s.Ref.GetSessionId()]; ok {
		t.Fatal("expired session remained in manager state")
	}
	if p.releases != 1 || p.closes != 1 {
		t.Fatalf("expired cleanup releases=%d closes=%d, want 1/1", p.releases, p.closes)
	}
}

func TestManagerFailedReleaseRemainsReconcilable(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, releaseErr: errors.New("release failed")}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	req := &desktopv1.CloseSessionRequest{Session: s.Ref}
	if _, err := m.Close(context.Background(), req); err == nil {
		t.Fatal("failed release reported success")
	}
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: s.Ref}); err != ErrRevoked {
		t.Fatalf("input after failed close: %v", err)
	}
	if live, pending := managerInventory(m); live != 0 || pending != 1 {
		t.Fatalf("inventory live=%d pending=%d", live, pending)
	}
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}); err != ErrCleanupPending {
		t.Fatalf("new control while release pending: %v", err)
	}
	wrong := proto.Clone(s.Ref).(*commonv1.SessionRef)
	wrong.Surface.SurfaceId = "other"
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: wrong}); err != ErrInvalidCall {
		t.Fatalf("wrong cleanup target: %v", err)
	}
	p.releaseErr = nil
	if _, err := m.Close(context.Background(), req); err != nil {
		t.Fatalf("retry of exact cleanup failed: %v", err)
	}
	if live, pending := managerInventory(m); live != 0 || pending != 0 {
		t.Fatalf("inventory after cleanup live=%d pending=%d", live, pending)
	}
}

func TestManagerCloseWaitsForInFlightInputBeforeRelease(t *testing.T) {
	p := &blockingInputProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}, entered: make(chan struct{}), release: make(chan struct{})}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, DisplayId: "main", GeometryRevision: "geometry-1", CommandId: "command"})
		finished <- err
	}()
	<-p.entered
	closeRequest := &desktopv1.CloseSessionRequest{Session: s.Ref}
	if _, err := m.Close(context.Background(), closeRequest); err != ErrCleanupPending {
		t.Fatalf("close while input active: %v", err)
	}
	if p.releases != 0 {
		t.Fatal("released held input while an earlier call was active")
	}
	if live, pending := managerInventory(m); live != 0 || pending != 1 {
		t.Fatalf("inventory live=%d pending=%d", live, pending)
	}
	close(p.release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err := m.Close(context.Background(), closeRequest); err != nil {
		t.Fatal(err)
	}
	if p.releases != 1 {
		t.Fatalf("release count %d", p.releases)
	}
}

func TestManagerCloseRetainsPendingWhileCaptureIgnoresCancellation(t *testing.T) {
	p := &blockingCaptureProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}, entered: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	peer := &PionPeer{videoQueue: NewBoundedQueue[queuedVideo](1), controlQueue: NewBoundedQueue[[]byte](1), dataQueue: NewBoundedQueue[[]byte](1)}
	m.mu.Lock()
	m.sessions[s.Ref.SessionId].peer = peer
	m.mu.Unlock()
	m.startCapture(s.Ref.SessionId, "main")
	<-p.entered
	request := &desktopv1.CloseSessionRequest{Session: s.Ref}
	if _, err := m.Close(context.Background(), request); err != ErrCleanupPending {
		t.Fatalf("close while capture active: %v", err)
	}
	if live, pending := managerInventory(m); live != 0 || pending != 1 {
		t.Fatalf("inventory live=%d pending=%d", live, pending)
	}
	close(p.release)
	<-p.finished
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		count := m.sessions[s.Ref.SessionId].inFlight
		m.mu.Unlock()
		if count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("capture did not settle")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := m.Close(context.Background(), request); err != nil {
		t.Fatal(err)
	}
}

func TestManagerExpiryRetainsFailedCleanup(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, releaseErr: errors.New("release failed")}
	m := NewManager(p)
	now := time.Now()
	m.now = func() time.Time { return now }
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true, TtlSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: s.Ref}); err != ErrRevoked {
		t.Fatalf("expired input: %v", err)
	}
	if live, pending := managerInventory(m); live != 0 || pending != 1 {
		t.Fatalf("inventory live=%d pending=%d", live, pending)
	}
	p.releaseErr = nil
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: s.Ref}); err != nil {
		t.Fatal(err)
	}
	if live, pending := managerInventory(m); live != 0 || pending != 0 {
		t.Fatalf("inventory after cleanup live=%d pending=%d", live, pending)
	}
}

func TestManagerObserverCloseDoesNotReleaseControllerInput(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	_, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: viewer.Ref}); err != nil {
		t.Fatal(err)
	}
	if p.releases != 0 {
		t.Fatal("observer close released controller input")
	}
}

func TestManagerOneControllerPerSharedNativeProvider(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	_, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	other := proto.Clone(surface()).(*commonv1.SurfaceRef)
	other.Target.ResourceId = "other-target"
	if _, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: other, DisplayId: "main", Control: true}); err != ErrNotControl {
		t.Fatalf("second controller on shared provider: %v", err)
	}
	viewer, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: other, DisplayId: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: true}); err != ErrNotControl {
		t.Fatalf("cross-target takeover: %v", err)
	}
	independent := NewManager(&fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY})
	if _, err := independent.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: other, DisplayId: "main", Control: true}); err != nil {
		t.Fatalf("independent provider should admit its own controller: %v", err)
	}
}

func TestManagerFailedTakeoverRevokesControllerAndRetainsCleanup(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	controller, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main"})
	if err != nil {
		t.Fatal(err)
	}
	p.releaseErr = errors.New("release failed")
	if _, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: true}); err == nil {
		t.Fatal("failed release allowed takeover")
	}
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: controller.Ref}); err != ErrRevoked {
		t.Fatalf("old controller after failure: %v", err)
	}
	if _, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: true}); err != ErrCleanupPending {
		t.Fatalf("takeover while pending: %v", err)
	}
	p.releaseErr = nil
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: controller.Ref}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TakeControl(context.Background(), &desktopv1.TakeControlRequest{Session: viewer.Ref, Takeover: true}); err != nil {
		t.Fatal(err)
	}
}

func TestManagerRevokesSessionWhenNativeCaptureFails(t *testing.T) {
	released := make(chan struct{})
	p := &captureProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, releaseSignal: released}, captures: make(chan struct{}, 1), captureErr: errors.New("screen capture permission revoked")}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	peer := &PionPeer{videoQueue: NewBoundedQueue[queuedVideo](1), controlQueue: NewBoundedQueue[[]byte](1), dataQueue: NewBoundedQueue[[]byte](1)}
	m.mu.Lock()
	m.sessions[s.GetRef().GetSessionId()].peer = peer
	m.mu.Unlock()
	m.startCapture(s.GetRef().GetSessionId(), "main")
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("capture failure did not revoke and release the session")
	}
	m.mu.Lock()
	state := m.sessions[s.GetRef().GetSessionId()]
	m.mu.Unlock()
	if state == nil || !state.revoked {
		t.Fatalf("session state after capture failure = %+v", state)
	}
}

func TestManagerReturnsClipboardTextOnlyInAuthorizedReceipt(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, clipboard: "héllo"}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true, Clipboard: true})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := m.Clipboard(context.Background(), &desktopv1.ClipboardRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Direction: desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_FROM_DESKTOP, CommandId: "read"})
	if err != nil || receipt.GetText() != "héllo" || receipt.GetTextLength() != uint32(len([]byte("héllo"))) {
		t.Fatalf("clipboard receipt=%v err=%v", receipt, err)
	}
}

func TestManagerReleasesHeldInputWhenControllerClosesWithViewerAttached(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.AttachViewer(context.Background(), &desktopv1.AttachViewerRequest{Session: s.Ref}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: s.Ref}); err != nil {
		t.Fatal(err)
	}
	if p.releases != 1 {
		t.Fatalf("release count = %d", p.releases)
	}
}

func TestManagerDoesNotPersistClipboardContent(t *testing.T) {
	const secret = "DEVICE_CONTROL_SYNTHETIC_SECRET_99bd"
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true, Clipboard: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Clipboard(context.Background(), &desktopv1.ClipboardRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Direction: desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_TO_DESKTOP, Text: secret}); err != nil {
		t.Fatalf("clipboard transfer: %v", err)
	}
	if _, err := m.Input(context.Background(), &desktopv1.InputRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, DisplayId: "main", GeometryRevision: "geometry-1", Action: &desktopv1.Action{Action: &desktopv1.Action_Text{Text: &desktopv1.TextAction{Text: secret}}}}); err != nil {
		t.Fatalf("text input transfer: %v", err)
	}
	if p.clipboard != secret {
		t.Fatal("fake device provider did not receive clipboard write")
	}
	m.mu.Lock()
	state := m.sessions[s.Ref.GetSessionId()]
	if state == nil {
		m.mu.Unlock()
		t.Fatal("session state disappeared during privacy check")
	}
	stateText := state.session.String() + state.cleanupError + state.releasedLeaseID
	if state.peer != nil && state.peer.Stats() != nil {
		stateText += state.peer.Stats().String()
	}
	m.mu.Unlock()
	if strings.Contains(stateText, secret) {
		t.Fatalf("transient clipboard/input content entered session state or transport stats: %q", stateText)
	}
}

func TestManagerAnswersBrowserOfferThroughTypedSignal(t *testing.T) {
	p := &captureProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}, captures: make(chan struct{}, 1)}
	m := NewManager(p)
	settings := loopbackSettings(t)
	m.newPeer = func(ctx context.Context, configuration webrtc.Configuration, handler DataMessageHandler) (*PionPeer, error) {
		return newPionPeerWithSettings(ctx, configuration, handler, &settings)
	}
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	mediaEngine := &webrtc.MediaEngine{}
	if err := mediaEngine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, PayloadType: 96}, webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	browser, err := webrtc.NewAPI(webrtc.WithMediaEngine(mediaEngine), webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	if _, err := browser.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-webrtc.GatheringCompletePromise(browser):
	case <-time.After(5 * time.Second):
		t.Fatal("browser ICE gathering timed out")
	}
	offerBytes, err := json.Marshal(*browser.LocalDescription())
	if err != nil {
		t.Fatal(err)
	}
	answer, err := m.Signal(context.Background(), &desktopv1.DesktopSignalRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER, Generation: "generation-1", Payload: offerBytes})
	if err != nil || !answer.GetAccepted() || answer.GetKind() != desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ANSWER {
		t.Fatalf("answer=%v err=%v", answer, err)
	}
	defer m.Revoke(s.Ref.SessionId)
	m.mu.Lock()
	started := m.sessions[s.Ref.SessionId].captureCancel != nil
	m.mu.Unlock()
	if started {
		t.Fatal("offer alone started native VP8 capture before the receiver connected")
	}
	_, err = m.Signal(t.Context(), &desktopv1.DesktopSignalRequest{
		Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch,
		Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE, Generation: "older",
		Payload: []byte(`{"candidate":""}`),
	})
	if !errors.Is(err, ErrInvalidCall) {
		t.Fatalf("candidate from another generation: %v", err)
	}
	var description webrtc.SessionDescription
	if err := json.Unmarshal(answer.GetPayload(), &description); err != nil || description.Type != webrtc.SDPTypeAnswer {
		t.Fatalf("answer description=%+v err=%v", description, err)
	}
	if err := browser.SetRemoteDescription(description); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.captures:
	case <-time.After(3 * time.Second):
		t.Fatal("connected receiver got no native VP8 capture")
	}
	if _, err := m.Signal(context.Background(), &desktopv1.DesktopSignalRequest{Session: s.Ref, LeaseId: s.LeaseId + "-stale", LeaseEpoch: s.LeaseEpoch, Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_ICE, Generation: "generation-1", Payload: []byte(`{"candidate":"candidate"}`)}); err != ErrNotControl {
		t.Fatalf("stale signal error=%v", err)
	}
	if !m.Revoke(s.Ref.SessionId) {
		t.Fatal("expected revoke")
	}
}

func TestManagerHandlesBrowserDataInputWithReceipt(t *testing.T) {
	p := &captureProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}, captures: make(chan struct{}, 1)}
	m := NewManager(p)
	settings := loopbackSettings(t)
	m.newPeer = func(ctx context.Context, configuration webrtc.Configuration, handler DataMessageHandler) (*PionPeer, error) {
		return newPionPeerWithSettings(ctx, configuration, handler, &settings)
	}
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	// This test runs a real ICE and SCTP handshake before it can send input.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	browser, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	responsePayload := make(chan []byte, 1)
	browser.OnDataChannel(func(channel *webrtc.DataChannel) {
		if channel.Label() != "data" {
			return
		}
		channel.OnMessage(func(message webrtc.DataChannelMessage) {
			responsePayload <- append([]byte(nil), message.Data...)
		})
		channel.OnOpen(func() {
			request, marshalErr := protojson.Marshal(&desktopv1.InputRequest{
				Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch,
				CommandId: "data-input", DisplayId: "main", GeometryRevision: "geometry-1",
				Action: &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE, DisplayId: "main", X: 1, Y: 2}}},
			})
			if marshalErr != nil {
				t.Errorf("marshal input: %v", marshalErr)
				return
			}
			payload, marshalErr := json.Marshal(map[string]any{"kind": "input", "request": json.RawMessage(request)})
			if marshalErr != nil {
				t.Errorf("marshal data envelope: %v", marshalErr)
				return
			}
			if err := channel.SendText(string(payload)); err != nil {
				t.Errorf("send data input: %v", err)
			}
		})
	})
	if _, err := browser.CreateDataChannel("browser-init", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-webrtc.GatheringCompletePromise(browser):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	offerBytes, err := json.Marshal(*browser.LocalDescription())
	if err != nil {
		t.Fatal(err)
	}
	answer, err := m.Signal(ctx, &desktopv1.DesktopSignalRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Kind: desktopv1.DesktopSignalKind_DESKTOP_SIGNAL_KIND_OFFER, Generation: "generation-data", Payload: offerBytes})
	if err != nil {
		t.Fatal(err)
	}
	var description webrtc.SessionDescription
	if err := json.Unmarshal(answer.GetPayload(), &description); err != nil {
		t.Fatal(err)
	}
	if err := browser.SetRemoteDescription(description); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-responsePayload:
		var response dataReceipt
		if err := json.Unmarshal(payload, &response); err != nil {
			t.Fatal(err)
		}
		if response.Kind != "input" || response.Error != "" {
			t.Fatalf("response=%+v", response)
		}
		var receipt desktopv1.InputReceipt
		if err := protojson.Unmarshal(response.Receipt, &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.GetOutcome() != desktopv1.InputOutcome_INPUT_OUTCOME_ACCEPTED || receipt.GetCommandId() != "data-input" {
			t.Fatalf("receipt=%v", &receipt)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for browser data receipt")
	}
	if p.inputs != 1 {
		t.Fatalf("input count = %d", p.inputs)
	}
	if !m.Revoke(s.Ref.SessionId) {
		t.Fatal("expected revoke")
	}
}

func TestManagerRevokesSessionWhenPeerTransportFails(t *testing.T) {
	p := &captureProvider{
		fakeProvider: fakeProvider{
			ready:         desktopv1.ReadinessState_READINESS_STATE_READY,
			releaseSignal: make(chan struct{}),
		},
		captures: make(chan struct{}, 1),
	}
	m := NewManager(p)
	s, err := m.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	peer, err := NewPionPeer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	m.mu.Lock()
	m.sessions[s.Ref.SessionId].peer = peer
	m.mu.Unlock()
	peer.videoQueue.Close()
	m.startCapture(s.Ref.SessionId, "main")

	select {
	case <-p.releaseSignal:
	case <-time.After(time.Second):
		t.Fatal("peer transport failure did not revoke the session")
	}
	m.mu.Lock()
	state := m.sessions[s.Ref.SessionId]
	revoked := state != nil && state.revoked
	m.mu.Unlock()
	if !revoked {
		t.Fatal("session remained active after peer transport failure")
	}
	if p.releases != 1 {
		t.Fatalf("release count = %d", p.releases)
	}
}

// managerInventory observes the private cleanup state only within regression tests.
func managerInventory(m *Manager) (live, pending int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s == nil {
			pending++
			continue
		}
		if !s.revoked {
			live++
		}
		if s.cleanupPending {
			pending++
		}
	}
	return live, pending
}

func TestRevokeAfterCloseDoesNotRepeatTerminalCleanup(t *testing.T) {
	provider := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	manager := NewManager(provider)
	session, err := manager.Open(context.Background(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Close(context.Background(), &desktopv1.CloseSessionRequest{Session: session.Ref}); err != nil {
		t.Fatal(err)
	}
	if provider.releases != 1 || provider.closes != 1 {
		t.Fatalf("initial cleanup counts: releases=%d closes=%d", provider.releases, provider.closes)
	}
	if !manager.Revoke(session.Ref.SessionId) {
		t.Fatal("Revoke after a completed Close should retain the terminal session record")
	}
	if provider.releases != 1 || provider.closes != 1 {
		t.Fatalf("terminal cleanup repeated: releases=%d closes=%d", provider.releases, provider.closes)
	}
}

func TestSignedChannelRevokesOnlyExactCurrentLease(t *testing.T) {
	ctx := context.Background()
	provider := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	manager := NewManager(provider)
	opened, err := manager.Open(ctx, &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	current, err := manager.TakeControl(ctx, &desktopv1.TakeControlRequest{Session: opened.GetRef(), Takeover: true})
	if err != nil {
		t.Fatal(err)
	}
	wrongRef := proto.CloneOf(current.GetRef())
	wrongRef.Surface.SurfaceId = "other"
	for _, test := range []struct {
		name  string
		ref   *commonv1.SessionRef
		lease string
		epoch uint64
		want  error
	}{
		{"missing binding", current.GetRef(), "", 0, ErrInvalidCall},
		{"wrong surface", wrongRef, current.GetLeaseId(), current.GetLeaseEpoch(), ErrInvalidCall},
		{"wrong lease", current.GetRef(), "another-lease", current.GetLeaseEpoch(), ErrNotControl},
		{"previous epoch", current.GetRef(), current.GetLeaseId(), opened.GetLeaseEpoch(), ErrStaleEpoch},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := manager.RevokeLease(ctx, &desktopv1.RevokeSessionRequest{Session: test.ref, LeaseId: test.lease, LeaseEpoch: test.epoch})
			if !errors.Is(err, test.want) {
				t.Fatalf("revoke returned %v, want %v", err, test.want)
			}
		})
	}
	if provider.releases != 0 || provider.closes != 0 {
		t.Fatal("rejected revocation changed native owner state")
	}
	for range 2 {
		response, err := manager.RevokeLease(ctx, &desktopv1.RevokeSessionRequest{
			Session: current.GetRef(), LeaseId: current.GetLeaseId(), LeaseEpoch: current.GetLeaseEpoch(),
		})
		if err != nil || !response.GetClosed() {
			t.Fatalf("revoke receipt = %v, %v", response, err)
		}
	}
	if provider.releases != 1 || provider.closes != 1 {
		t.Fatalf("terminal cleanup counts: releases=%d closes=%d", provider.releases, provider.closes)
	}
}

func TestCompanionShutdownDrainsLiveInputAndFencesNewAdmissions(t *testing.T) {
	p := &blockingInputProvider{fakeProvider: fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}, entered: make(chan struct{}), release: make(chan struct{})}
	m := NewManager(p)
	open := &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true}
	session, err := m.Open(t.Context(), open)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.Input(t.Context(), &desktopv1.InputRequest{Session: session.Ref, LeaseId: session.LeaseId, LeaseEpoch: session.LeaseEpoch, DisplayId: "main", GeometryRevision: session.GeometryRevision, CommandId: "test"})
		done <- err
	}()
	<-p.entered
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if err := m.Shutdown(ctx); !errors.Is(err, ErrCleanupPending) {
		t.Fatalf("expected a pending drain, got %v", err)
	}
	if _, err := m.Open(t.Context(), open); !errors.Is(err, ErrRevoked) {
		t.Fatalf("shutdown accepted a session: %v", err)
	}
	if p.releases != 0 || p.closes != 0 {
		t.Fatal("shutdown completed before last action")
	}
	close(p.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := m.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if p.releases != 1 || p.closes != 1 {
		t.Fatalf("releases=%d closes=%d", p.releases, p.closes)
	}
}

func TestCompanionShutdownRetriesFailedProviderWithoutRepeatingInputRelease(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, closeErr: errors.New("encoder failed")}
	m := NewManager(p)
	_, err := m.Open(t.Context(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Shutdown(t.Context()); !errors.Is(err, p.closeErr) {
		t.Fatalf("lost provider error: %v", err)
	}
	p.closeErr = nil
	if err := m.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p.releases != 1 || p.closes != 2 {
		t.Fatalf("releases=%d closes=%d", p.releases, p.closes)
	}
}

func TestDesktopGrantsRemainDistinctAcrossSameClockAndSurfaceSubstitution(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY}
	m := NewManager(p)
	now := time.Now()
	m.now = func() time.Time { return now }
	defer m.Shutdown(t.Context())
	a, err := m.Open(t.Context(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Control: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Open(t.Context(), &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if a.GetRef().GetSessionId() == b.GetRef().GetSessionId() || a.LeaseId == b.LeaseId || a.ChannelId == b.ChannelId {
		t.Fatal("simultaneous admissions shared a binding")
	}
	other := proto.CloneOf(a.Ref)
	other.Surface.SurfaceId = "another-surface"
	if _, err := m.Input(t.Context(), &desktopv1.InputRequest{Session: other, LeaseId: a.LeaseId, LeaseEpoch: a.LeaseEpoch, GeometryRevision: a.GeometryRevision, DisplayId: "main"}); !errors.Is(err, ErrNotControl) || p.inputs != 0 {
		t.Fatalf("cross-surface input: %v", err)
	}
	if _, err := m.AttachViewer(t.Context(), &desktopv1.AttachViewerRequest{Session: other}); !errors.Is(err, ErrNotControl) {
		t.Fatalf("cross-surface attach: %v", err)
	}
}

func TestManagerHonorsReadinessThroughHandoff(t *testing.T) {
	p := &fakeProvider{ready: desktopv1.ReadinessState_READINESS_STATE_READY, noCapture: true}
	m := NewManager(p)
	defer m.Shutdown(t.Context())
	req := &desktopv1.OpenSessionRequest{Surface: surface(), DisplayId: "main", Clipboard: true}
	if _, err := m.Open(t.Context(), req); !errors.Is(err, ErrNotReady) {
		t.Fatalf("capture denied, open returned %v", err)
	}
	p.noCapture, p.readOnly, req.Control = false, true, true
	if _, err := m.Open(t.Context(), req); !errors.Is(err, ErrNotControl) {
		t.Fatalf("control denied, open returned %v", err)
	}
	req.Control = false
	observer, err := m.Open(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	p.readOnly = false
	if _, err := m.TakeControl(t.Context(), &desktopv1.TakeControlRequest{Session: observer.Ref, Takeover: true}); !errors.Is(err, ErrNotControl) {
		t.Fatalf("view-only takeover returned %v", err)
	}
	p.noClipboard, req.Control = true, true
	s, err := m.Open(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Surface.Target.ResourceId = "changed-after-open"
	_, err = m.Clipboard(t.Context(), &desktopv1.ClipboardRequest{Session: s.Ref, LeaseId: s.LeaseId, LeaseEpoch: s.LeaseEpoch, Direction: desktopv1.ClipboardDirection_CLIPBOARD_DIRECTION_TO_DESKTOP, Text: "fixture"})
	if !errors.Is(err, ErrClipboard) || p.clipboard != "" {
		t.Fatalf("clipboard capability bypassed, got %v", err)
	}
}
