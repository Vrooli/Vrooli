package control

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyfakes "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

func fixturePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func frameBundleArtifact(t *testing.T, frames ...framebundle.Frame) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := framebundle.Write(&out, frames); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func remoteFramesService(t *testing.T) (*Service, *scriptedDispatch, *stubLeases, *stubArtifacts) {
	t.Helper()
	service := New(strategyregistry.New(strategyfakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1",
		StrategyID: "phone-1", Transport: "remote", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	})
	dispatcher := &scriptedDispatch{}
	leases := &stubLeases{}
	artifacts := &stubArtifacts{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	service.SetBridgeArtifacts(artifacts)
	return service, dispatcher, leases, artifacts
}

func TestRemoteObserveDeviceTargetDispatchesFrameBundle(t *testing.T) {
	service, dispatcher, leases, artifacts := remoteFramesService(t)
	payload := fixturePNG(t, 3, 4)
	artifact := frameBundleArtifact(t, framebundle.Frame{Width: 3, Height: 4, MediaType: "image/png", CapturedAt: time.Unix(1700000000, 0).UTC(), Bytes: payload})
	dispatcher.run = func(job FleetJob) FleetRun {
		return FleetRun{ID: "run-frames", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-frames/frames.bin"}}
	}
	artifacts.art = FleetArtifact{RunID: "run-frames", Name: "frames.bin", MediaType: "application/vnd.vrooli.frame-bundle", Data: artifact}
	frame, err := service.ObserveDeviceTarget(t.Context(), "remote-tv")
	if err != nil {
		t.Fatalf("remote observe: %v", err)
	}
	if frame.Width != 3 || frame.Height != 4 || frame.MediaType != "image/png" || len(frame.Bytes) == 0 {
		t.Fatalf("frame = %+v", frame)
	}
	if len(dispatcher.calls) != 1 {
		t.Fatalf("dispatches = %d, want one", len(dispatcher.calls))
	}
	job := dispatcher.calls[0]
	if job.Verb != "device frames" || job.NodeID != "mac-mini" || job.DeviceID != "remote-tv" || !job.Observation || job.LeaseToken == "" {
		t.Fatalf("dispatch job = %+v", job)
	}
	if !strings.Contains(strings.Join(job.Args, " "), "serial-1") || !strings.Contains(strings.Join(job.Args, " "), "--count 1") {
		t.Fatalf("dispatch args = %v", job.Args)
	}
	if len(leases.held) != 1 || len(leases.released) != 1 {
		t.Fatalf("Bridge reach = held %v released %v", leases.held, leases.released)
	}
}

func TestRemoteFramesRejectMissingArtifactOrCorruptBundle(t *testing.T) {
	service, dispatcher, _, artifacts := remoteFramesService(t)
	dispatcher.run = func(job FleetJob) FleetRun {
		return FleetRun{ID: "run-frames", NodeID: job.NodeID, ExitCode: 0}
	}
	if _, err := service.ObserveDeviceTarget(t.Context(), "remote-tv"); err == nil || !strings.Contains(err.Error(), "frame bundles") {
		t.Fatalf("missing artifact error = %v", err)
	}
	dispatcher.run = func(job FleetJob) FleetRun {
		return FleetRun{ID: "run-frames", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-frames/frames.bin"}}
	}
	artifacts.art = FleetArtifact{RunID: "run-frames", Name: "frames.bin", Data: []byte("not a frame bundle")}
	if _, err := service.ObserveDeviceTarget(t.Context(), "remote-tv"); err == nil || !strings.Contains(err.Error(), "decode frame bundle") {
		t.Fatalf("corrupt bundle error = %v", err)
	}
}

func TestRenewObservationLeaseExtendsAndRejectsReleased(t *testing.T) {
	service := New(strategyregistry.New(strategyfakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "remote-tv", Kind: "desktop", Serial: "serial-1", StrategyID: "phone-1"})
	lease, err := service.AcquireObservationContext(t.Context(), "remote-tv", "viewer", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := service.renewObservationLease(t.Context(), lease, 2*time.Minute)
	if err != nil || !renewed.ExpiresAt.After(lease.ExpiresAt) {
		t.Fatalf("renew = %+v, %v", renewed, err)
	}
	if _, err := service.ReleaseContext(t.Context(), lease.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.renewObservationLease(t.Context(), lease, 2*time.Minute); err == nil {
		t.Fatal("released observation lease must not renew")
	}
}

func TestNodeRoutedFrameBatchAdmitsBridgeConfirmedObservationLease(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	if len(svc.Devices(ctx)) == 0 {
		t.Fatal("node discovered no fixture device")
	}
	leases := &stubLeases{}
	if err := leases.Hold(ctx, svc.deviceReachID(localUSB), "viewer-token", "device-viewer@control", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc.SetBridgeDeviceLeases(leases)
	frames, err := svc.RoutedFrameBatch(ctx, "SERIAL1234", "device-viewer@control", "viewer-token", 1, time.Second)
	if err != nil {
		t.Fatalf("routed frame batch: %v", err)
	}
	if len(frames) != 1 || frames[0].Width != 2 || frames[0].MediaType != "image/png" || len(frames[0].Bytes) == 0 {
		t.Fatalf("frames = %+v", frames)
	}
	if len(phone.Calls()) != 0 {
		t.Fatal("frame observation applied input")
	}
	// A live batch on an idle/unsupported adapter falls back to the current
	// still frame instead of returning an empty viewer update.
	batch, err := svc.RoutedFrameBatch(ctx, "SERIAL1234", "device-viewer@control", "viewer-token", 4, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("routed frame batch fallback: %v", err)
	}
	if len(batch) != 1 || batch[0].Width != 2 {
		t.Fatalf("fallback batch = %+v", batch)
	}
	// A token Bridge does not confirm is refused.
	if _, err := svc.RoutedFrameBatch(ctx, "SERIAL1234", "device-viewer@control", "unconfirmed", 1, time.Second); err == nil {
		t.Fatal("unconfirmed token must not capture frames")
	}
}
