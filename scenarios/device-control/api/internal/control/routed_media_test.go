package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

type mediaNodePhone struct {
	*nativeWorkspaceFixture
	once sync.Once
}

func (p *mediaNodePhone) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: localUSB, Serial: "SERIAL1234", Endpoint: "usb:1-2", Model: "Fixture", StrategyID: p.ID(), Transport: "usb", Health: strategy.StatusAvailable, ObservedAt: time.Now()}}, nil
}

func (p *mediaNodePhone) ScopeWorkspace(context.Context) (strategy.Strategy, error) {
	return p, nil
}

func (p *mediaNodePhone) ReadWorkspaceDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return strategy.WorkspaceDisplay{Width: 4, Height: 4, Rotation: "0"}, nil
}

func (p *mediaNodePhone) ReadWorkspaceTVDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return p.ReadWorkspaceDisplay(context.Background())
}

func (p *mediaNodePhone) Observe(context.Context) (strategy.Frame, error) {
	return p.frame(1), nil
}

func (p *mediaNodePhone) frame(seq int) strategy.Frame {
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	_ = seq
	return strategy.Frame{Width: 4, Height: 4, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: out.Bytes()}
}

func (p *mediaNodePhone) CaptureWorkspaceLive(ctx context.Context, _ strategy.WorkspaceDisplay, _ bool, publish func(strategy.Frame)) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for index := 0; ; index++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			publish(p.frame(index))
		}
	}
}

func (p *mediaNodePhone) CaptureWorkspaceH264Pictures(ctx context.Context, _ strategy.WorkspaceDisplay, publish func(strategy.WorkspaceH264Picture) error) error {
	for index := 0; ; index++ {
		picture := strategy.WorkspaceH264Picture{
			AnnexB:   []byte{0x00, 0x00, 0x00, 0x01, byte(index + 1)},
			Keyframe: index == 0, ReceivedAt: time.Now().UTC(), Width: 4, Height: 4,
		}
		if err := publish(picture); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

type mediaLeases struct {
	mu   sync.Mutex
	held map[string]string
}

func (m *mediaLeases) Hold(_ context.Context, deviceID, token, _ string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.held == nil {
		m.held = map[string]string{}
	}
	m.held[deviceID] = token
	return nil
}

func (m *mediaLeases) Release(_ context.Context, deviceID, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.held[deviceID] == token {
		delete(m.held, deviceID)
	}
	return nil
}

func (m *mediaLeases) Held(_ context.Context, deviceID, token string) (bool, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held[deviceID] != "" && m.held[deviceID] == token, time.Now().Add(time.Minute), nil
}

func newMediaNode(t *testing.T) (*Service, *mediaLeases, string) {
	t.Helper()
	remote := &attachedFixture{device: AttachedDevice{ID: "bridge-phone", Name: "Paired phone", Kind: "android", HostNodeID: "bridge-node", Transport: "remote", Serial: "SERIAL1234", TrustState: "trusted", Reachability: "reachable"}}
	phone := &mediaNodePhone{nativeWorkspaceFixture: &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}}
	svc := NewWithAttached(registry.New(phone), remote)
	t.Cleanup(func() {
		svc.routedMediaMu.Lock()
		sessions := make([]*routedMediaSession, 0, len(svc.routedMediaSessions))
		for _, session := range svc.routedMediaSessions {
			sessions = append(sessions, session)
		}
		svc.routedMediaMu.Unlock()
		for _, session := range sessions {
			svc.stopRoutedMediaSession(session, true)
		}
		_ = svc.QuiesceObservers(context.Background())
	})
	if rows := svc.Devices(t.Context()); len(rows) == 0 {
		t.Fatal("node discovered no fixture device")
	}
	leases := &mediaLeases{}
	if err := leases.Hold(t.Context(), svc.deviceReachID(localUSB), "viewer-token", "device-viewer@control", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc.SetBridgeDeviceLeases(leases)
	return svc, leases, localUSB
}

func TestRoutedMediaSessionStreamsFramesThenStopsOnLeaseLoss(t *testing.T) {
	svc, leases, id := newMediaNode(t)
	ctx := t.Context()
	info, err := svc.RoutedMediaOpen(ctx, "SERIAL1234", "device-viewer@control", "viewer-token", mediabundle.ModeFrames)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if info.SessionID == "" || info.Mode != mediabundle.ModeFrames || info.DeviceID != id {
		t.Fatalf("info = %+v", info)
	}
	bundle, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", 0, time.Second)
	if err != nil {
		t.Fatalf("first pull: %v", err)
	}
	if bundle.Status != mediabundle.StatusFrames || len(bundle.Frames) != 1 || bundle.NextSeq < 1 {
		t.Fatalf("first bundle = %+v", bundle)
	}
	firstSeq := bundle.NextSeq
	second, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", firstSeq, time.Second)
	if err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if second.Status != mediabundle.StatusFrames || second.NextSeq <= firstSeq {
		t.Fatalf("second bundle = %+v", second)
	}
	// A token the control plane no longer holds at Bridge fails closed even
	// though the node-local session is still resident.
	if err := leases.Release(ctx, svc.deviceReachID(id), "viewer-token"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", second.NextSeq, 200*time.Millisecond); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("pull after reach release error = %v, want lease error", err)
	}
	// Closing with the opened token is idempotent; the session is gone.
	if err := svc.RoutedMediaClose(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", 0, 100*time.Millisecond); err == nil {
		t.Fatal("closed session remained active")
	}
}

func TestRoutedMediaSessionStreamsH264PicturesFromKeyframe(t *testing.T) {
	svc, _, id := newMediaNode(t)
	ctx := t.Context()
	info, err := svc.RoutedMediaOpen(ctx, "SERIAL1234", "device-viewer@control", "viewer-token", mediabundle.ModeH264)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() {
		_ = svc.RoutedMediaClose(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token")
	}()
	bundle, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", 0, time.Second)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if bundle.Status != mediabundle.StatusPictures || len(bundle.Pictures) == 0 || !bundle.Pictures[0].Keyframe {
		t.Fatalf("first H.264 bundle = %+v", bundle)
	}
	last := bundle.Pictures[len(bundle.Pictures)-1].Seq
	next, err := svc.RoutedMediaPull(ctx, "SERIAL1234", info.SessionID, "device-viewer@control", "viewer-token", last, time.Second)
	if err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if next.Status != mediabundle.StatusPictures || len(next.Pictures) == 0 || next.Pictures[0].Seq != last+1 {
		t.Fatalf("second H.264 bundle = %+v, want continuation after %d", next, last)
	}
	_ = id
}

func TestRoutedMediaH264ReportsStaleContinuationInsteadOfSkipping(t *testing.T) {
	session := &routedMediaSession{
		id: "sess", mode: mediabundle.ModeH264, nextSeq: 10,
		pictures: []routedMediaPicture{
			{seq: 5, keyframe: true, width: 4, height: 4, annexB: []byte("key")},
			{seq: 6, width: 4, height: 4, annexB: []byte("p6")},
			{seq: 7, width: 4, height: 4, annexB: []byte("p7")},
		},
	}
	bundle, ok, err := routedMediaDeliverable(session, 2)
	if err != nil || !ok || bundle.Status != mediabundle.StatusStale {
		t.Fatalf("stale = %+v ok=%v err=%v", bundle, ok, err)
	}
	bundle, ok, err = routedMediaDeliverable(session, 5)
	if err != nil || !ok || bundle.Status != mediabundle.StatusPictures || len(bundle.Pictures) != 2 || bundle.Pictures[0].Seq != 6 {
		t.Fatalf("continuation = %+v ok=%v err=%v", bundle, ok, err)
	}
	bundle, ok, err = routedMediaDeliverable(session, 0)
	if err != nil || !ok || bundle.Status != mediabundle.StatusPictures || bundle.Pictures[0].Seq != 5 || !bundle.Pictures[0].Keyframe {
		t.Fatalf("keyframe start = %+v ok=%v err=%v", bundle, ok, err)
	}
}

func TestRoutedMediaOpenRefusesUnconfirmedLease(t *testing.T) {
	svc, leases, _ := newMediaNode(t)
	ctx := t.Context()
	_ = leases.Release(ctx, svc.deviceReachID(localUSB), "viewer-token")
	if _, err := svc.RoutedMediaOpen(ctx, "SERIAL1234", "device-viewer@control", "viewer-token", mediabundle.ModeFrames); err == nil {
		t.Fatal("unconfirmed lease opened a media session")
	}
}

func mediaBundleArtifact(t *testing.T, bundle mediabundle.Bundle) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := mediabundle.Write(&out, bundle); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestRemoteMediaWatchUsesPersistentSessionAndClosesIt(t *testing.T) {
	service, dispatcher, _, artifacts := remoteFramesService(t)
	payload := fixturePNG(t, 2, 2)
	artifact := mediaBundleArtifact(t, mediabundle.Bundle{
		SessionID: "sess-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 3,
		Frames: []mediabundle.Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload}},
	})
	var mu sync.Mutex
	var closed bool
	dispatcher.run = func(job FleetJob) FleetRun {
		mu.Lock()
		defer mu.Unlock()
		switch job.Verb {
		case "device media-open":
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: `{"session_id":"sess-1","device_id":"remote-tv","mode":"frames"}`}
		case "device media-pull":
			artifacts.art = FleetArtifact{RunID: "pull", Name: "media.bin", Data: artifact}
			return FleetRun{ID: "pull", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/pull/media.bin"}}
		case "device media-close":
			closed = true
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var frames int
	err := service.WatchDeviceTargetFrames(ctx, "remote-tv", func(frame strategy.Frame) {
		if frame.Width != 2 || frame.Height != 2 || len(frame.Bytes) == 0 {
			t.Errorf("frame = %+v", frame)
		}
		frames++
		cancel()
	})
	if err != context.Canceled || frames != 1 {
		t.Fatalf("watch err=%v frames=%d", err, frames)
	}
	mu.Lock()
	defer mu.Unlock()
	if !closed {
		t.Fatal("remote media session was not closed after viewer exit")
	}
	var verbs []string
	for _, call := range dispatcher.calls {
		verbs = append(verbs, call.Verb)
		if call.Verb != "device media-close" && !call.Observation {
			t.Fatalf("media job not marked observation: %+v", call)
		}
	}
	joined := strings.Join(verbs, ",")
	if !strings.Contains(joined, "device media-open") || !strings.Contains(joined, "device media-pull") || !strings.Contains(joined, "device media-close") {
		t.Fatalf("dispatched verbs = %v", verbs)
	}
	for _, call := range dispatcher.calls {
		if call.Verb == "device media-open" && !strings.Contains(strings.Join(call.Args, " "), "--mode frames") {
			t.Fatalf("open args = %v", call.Args)
		}
		if call.Verb == "device media-pull" {
			if !strings.Contains(strings.Join(call.Args, " "), "--session sess-1") {
				t.Fatalf("pull args = %v", call.Args)
			}
			if !strings.Contains(strings.Join(call.Args, " "), "--after 0") {
				t.Fatalf("pull after args = %v", call.Args)
			}
		}
	}
}

func TestRemoteH264WatchPublishesKeyframeThenInterAndRejectsStale(t *testing.T) {
	service, dispatcher, _, artifacts := remoteFramesService(t)
	keyframe := mediabundle.Picture{Seq: 1, Keyframe: true, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte{1}}
	inter := mediabundle.Picture{Seq: 2, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte{2}}
	artifact := mediaBundleArtifact(t, mediabundle.Bundle{SessionID: "h264-1", Mode: mediabundle.ModeH264, Status: mediabundle.StatusPictures, NextSeq: 2, Pictures: []mediabundle.Picture{keyframe, inter}})
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "device media-open":
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: `{"session_id":"h264-1","device_id":"remote-tv","mode":"h264"}`}
		case "device media-pull":
			artifacts.art = FleetArtifact{RunID: "pull", Name: "media.bin", Data: artifact}
			return FleetRun{ID: "pull", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/pull/media.bin"}}
		case "device media-close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var pictures []strategy.WorkspaceH264Picture
	err := service.WatchDeviceTargetH264Pictures(ctx, "remote-tv", func(picture strategy.WorkspaceH264Picture) error {
		pictures = append(pictures, picture)
		if len(pictures) == 2 {
			cancel()
		}
		return nil
	})
	if err != context.Canceled || len(pictures) != 2 || !pictures[0].Keyframe || pictures[1].Keyframe || pictures[1].AnnexB[0] != 2 {
		t.Fatalf("watch err=%v pictures=%+v", err, pictures)
	}
	// A stale continuation must fail rather than skip dependent pictures.
	stale := mediaBundleArtifact(t, mediabundle.Bundle{SessionID: "h264-1", Mode: mediabundle.ModeH264, Status: mediabundle.StatusStale, NextSeq: 20})
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "device media-open":
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: `{"session_id":"h264-1","mode":"h264"}`}
		case "device media-pull":
			artifacts.art = FleetArtifact{RunID: "pull", Name: "media.bin", Data: stale}
			return FleetRun{ID: "pull", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/pull/media.bin"}}
		case "device media-close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	err = service.WatchDeviceTargetH264Pictures(t.Context(), "remote-tv", func(strategy.WorkspaceH264Picture) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale error = %v", err)
	}
}

func TestRemoteSurfaceAdvertisesDeclaredH264Only(t *testing.T) {
	service, _, _, _ := remoteFramesService(t)
	observed := time.Now().UTC()
	description := Device{
		ID: "node-remote", Name: "Remote TV", Kind: "physical", DeviceClass: "tv",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: observed,
		Transports: []strategy.DeviceTransport{{
			StrategyID: "android-adb", Name: "remote", TransportKind: "adb", DeviceClass: "tv",
			Health: strategy.StatusAvailable, ObservedAt: &observed, LiveCapture: []string{"frame-stream"},
			Capabilities: map[string]strategy.Capability{strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable}},
		}},
	}
	encoded, err := json.Marshal(map[string]any{"device": description})
	if err != nil {
		t.Fatal(err)
	}
	service.SetFleetDispatch(&scriptedDispatch{run: func(job FleetJob) FleetRun {
		return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(encoded)}
	}})
	row, found := service.devices.Get("remote-tv")
	if !found {
		t.Fatal("fixture remote device missing")
	}
	surface, ok := service.remoteNativeSurface(t.Context(), row, "owner")
	if !ok || containsAction(surface.Actions, "h264-stream") {
		t.Fatalf("surface without h264 declaration = %+v ok=%v", surface.Actions, ok)
	}
	description.Transports[0].LiveCapture = append(description.Transports[0].LiveCapture, "h264-stream")
	encoded, _ = json.Marshal(map[string]any{"device": description})
	service.remoteSurfaceMu.Lock()
	service.remoteSurfaceCache = map[string]remoteSurfaceCacheEntry{}
	service.remoteSurfaceMu.Unlock()
	service.SetFleetDispatch(&scriptedDispatch{run: func(job FleetJob) FleetRun {
		return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(encoded)}
	}})
	surface, ok = service.remoteNativeSurface(t.Context(), row, "owner")
	if !ok || !containsAction(surface.Actions, "h264-stream") || containsAction(surface.Actions, "never") {
		t.Fatalf("surface with h264 declaration = %+v ok=%v", surface.Actions, ok)
	}
}

func containsAction(actions []string, want string) bool {
	for _, action := range actions {
		if action == want {
			return true
		}
	}
	return false
}

func TestInventoryTransportDeclaresLiveCaptureFromAdapterInterfaces(t *testing.T) {
	svc, _, _ := newMediaNode(t)
	record, found := svc.devices.Get(localUSB)
	if !found {
		t.Fatal("fixture device missing")
	}
	declared := false
	for _, profile := range record.Transports {
		if profile.StrategyID != "android-adb" {
			continue
		}
		declared = len(profile.LiveCapture) == 2
		for _, want := range []string{"frame-stream", "h264-stream"} {
			found := false
			for _, mode := range profile.LiveCapture {
				if mode == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("profile %+v is missing LiveCapture %q", profile.LiveCapture, want)
			}
		}
	}
	if !declared {
		t.Fatalf("android-adb profile did not persist live capture declarations: %+v", record.Transports)
	}
}
