package control

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

func newRoutedGuestNode(t *testing.T) (*Service, *mediaLeases, *mediaNodePhone, string) {
	t.Helper()
	ctx := t.Context()
	guestAdapter := &mediaNodePhone{nativeWorkspaceFixture: &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}}
	guestService := New(registry.New(guestAdapter))
	if rows := guestService.Devices(ctx); len(rows) == 0 {
		t.Fatal("guest fixture discovered no device")
	}
	rows := guestService.devices.List()
	if len(rows) != 1 {
		t.Fatalf("guest records = %d, want one", len(rows))
	}
	guestID := rows[0].ID
	target, err := guestService.GetDeviceTarget(ctx, guestID, "guest-owner")
	if err != nil {
		t.Fatalf("guest target: %v", err)
	}
	var closed atomic.Bool
	var once sync.Once
	guest := &IsolatedAndroid{
		Service: guestService, Target: target, Done: make(chan struct{}),
		Close: func() error {
			once.Do(func() {
				closed.Store(true)
				_ = guestService.QuiesceObservers(context.Background())
			})
			return nil
		},
		adapter: guestAdapter,
	}
	base := fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)
	node := New(registry.New(base))
	node.routedGuestBoot = func(context.Context, string) (*IsolatedAndroid, error) {
		return guest, nil
	}
	leases := &mediaLeases{}
	if err := leases.Hold(ctx, "reach-guest-1", "reach-token", "device-control-guest", time.Minute); err != nil {
		t.Fatal(err)
	}
	node.SetBridgeDeviceLeases(leases)
	t.Cleanup(func() {
		node.routedGuestMu.Lock()
		sessions := make([]*routedGuestSession, 0, len(node.routedGuests))
		for _, session := range node.routedGuests {
			sessions = append(sessions, session)
		}
		node.routedGuestMu.Unlock()
		for _, session := range sessions {
			node.stopRoutedGuest(session)
		}
		_ = node.QuiesceObservers(context.Background())
	})
	return node, leases, guestAdapter, guestID
}

func TestRoutedGuestOpenServesNormalVerbsAndClosesUnderReach(t *testing.T) {
	node, leases, guestAdapter, guestID := newRoutedGuestNode(t)
	ctx := t.Context()
	info, err := node.RoutedGuestOpen(ctx, "reach-guest-1", "device-control-guest", "reach-token")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if info.GuestID != guestID || info.Serial == "" || info.ReachID != "reach-guest-1" {
		t.Fatalf("info = %+v", info)
	}
	record, found := node.devices.Get(guestID)
	if !found || !localAndroidTarget(record) {
		t.Fatalf("guest record = %+v found=%v", record, found)
	}
	described, err := node.DescribeDevice(ctx, info.Serial)
	if err != nil || described.ID != guestID {
		t.Fatalf("describe by serial = %+v, %v", described, err)
	}
	frame, err := node.ObserveDeviceTarget(ctx, guestID)
	if err != nil || frame.Width != 4 || len(frame.Bytes) == 0 {
		t.Fatalf("observe guest = %+v, %v", frame, err)
	}
	result, err := node.Run(ctx, Flow{ID: "guest-key", Steps: []Step{{ID: "key", Kind: "key", Target: "HOME", RequiredCapabilities: []string{strategy.CapInput}}}}, guestID, "operator")
	if err != nil || result.Disposition != "passed" {
		t.Fatalf("guest flow = %+v, %v", result, err)
	}
	if calls := guestAdapter.Calls(); len(calls) != 1 || calls[0].Key == nil || calls[0].Key.Key != "HOME" {
		t.Fatalf("guest adapter calls = %+v", calls)
	}
	// A control-plane workspace flow confirmed through Bridge uses the same
	// per-device override on the node's flow lane.
	if err := leases.Hold(ctx, "reach-guest-1", "workspace-token", "device-control-guest", time.Minute); err != nil {
		t.Fatal(err)
	}
	x, y := 1, 1
	tapFlow, err := workspaceInputFlow(DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 4, Height: 4})
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := node.RunWithLeaseConfirmed(ctx, tapFlow, info.Serial, deviceTargetActorPrefix+"alice", "workspace-token", true)
	if err != nil || confirmed.Disposition != "passed" {
		t.Fatalf("routed guest workspace flow = %+v, %v", confirmed, err)
	}
	if calls := guestAdapter.Calls(); len(calls) != 2 || calls[1].Pointer == nil || calls[1].Pointer.Kind != "tap" {
		t.Fatalf("guest adapter calls after workspace flow = %+v", calls)
	}
	// The routed frame lane confirms Bridge reach against the guest's reach id
	// and captures through the same bound adapter.
	if err := leases.Hold(ctx, "reach-guest-1", "viewer-token", "device-viewer@control", time.Minute); err != nil {
		t.Fatal(err)
	}
	frames, err := node.RoutedFrameBatch(ctx, info.Serial, "device-viewer@control", "viewer-token", 1, time.Second)
	if err != nil || len(frames) != 1 || frames[0].Width != 4 {
		t.Fatalf("routed guest frame batch = %+v, %v", frames, err)
	}
	media, err := node.RoutedMediaOpen(ctx, info.Serial, "device-viewer@control", "viewer-token", mediabundle.ModeFrames)
	if err != nil {
		t.Fatalf("routed guest media open: %v", err)
	}
	pulled, err := node.RoutedMediaPull(ctx, info.Serial, media.SessionID, "device-viewer@control", "viewer-token", 0, time.Second)
	if err != nil || pulled.Status != mediabundle.StatusFrames || len(pulled.Frames) != 1 || pulled.Frames[0].Width != 4 {
		t.Fatalf("routed guest media pull = %+v, %v", pulled, err)
	}
	if err := node.RoutedMediaClose(ctx, info.Serial, media.SessionID, "device-viewer@control", "viewer-token"); err != nil {
		t.Fatalf("routed guest media close: %v", err)
	}
	// A different token cannot close the guest.
	if err := node.RoutedGuestClose(ctx, "reach-guest-1", "intruder", "wrong-token"); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("wrong-token close error = %v", err)
	}
	if err := node.RoutedGuestClose(ctx, "reach-guest-1", "device-control-guest", "reach-token"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := node.DescribeDevice(ctx, info.Serial); err == nil {
		t.Fatal("closed guest remained addressable")
	}
	if _, found := node.deviceStrategy(guestID); found {
		t.Fatal("closed guest strategy override remained registered")
	}
	if node.isRoutedGuestDevice(guestID) {
		t.Fatal("closed guest reach mapping remained registered")
	}
}

func TestRoutedGuestOpenRequiresBridgeConfirmedReachAndBoundsSessions(t *testing.T) {
	node, leases, _, _ := newRoutedGuestNode(t)
	ctx := t.Context()
	if _, err := node.RoutedGuestOpen(ctx, "unknown-reach", "actor", "token"); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("unconfirmed open error = %v", err)
	}
	// A reach held with a different token is not accepted.
	if err := leases.Hold(ctx, "reach-guest-2", "other-token", "x", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := node.RoutedGuestOpen(ctx, "reach-guest-2", "actor", "reach-token"); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("mismatched open error = %v", err)
	}
}

func TestRoutedGuestStatusReportsLivenessWithoutRefreshingIdle(t *testing.T) {
	node, leases, _, guestID := newRoutedGuestNode(t)
	ctx := t.Context()
	info, err := node.RoutedGuestOpen(ctx, "reach-guest-1", "device-control-guest", "reach-token")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	status, err := node.RoutedGuestStatus(ctx, "reach-guest-1", "reach-token")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !status.Alive || status.GuestID != guestID || status.Serial != info.Serial || status.Name == "" || status.ExpiresAt == "" || status.IdleDeadline == "" {
		t.Fatalf("status = %+v", status)
	}
	// Observing liveness must not count as use; the idle deadline cannot move.
	time.Sleep(15 * time.Millisecond)
	again, err := node.RoutedGuestStatus(ctx, "reach-guest-1", "reach-token")
	if err != nil {
		t.Fatalf("second status: %v", err)
	}
	if again.IdleDeadline != status.IdleDeadline || again.LastUsedAt != status.LastUsedAt {
		t.Fatalf("status refreshed idle clock: first=%+v second=%+v", status, again)
	}
	if _, err := node.RoutedGuestStatus(ctx, "reach-guest-1", "wrong-token"); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("wrong-token status error = %v", err)
	}
	// A reach Bridge no longer confirms is refused even with the session token.
	if err := leases.Release(ctx, "reach-guest-1", "reach-token"); err != nil {
		t.Fatal(err)
	}
	if _, err := node.RoutedGuestStatus(ctx, "reach-guest-1", "reach-token"); !errors.Is(err, ErrDeviceTargetLease) {
		t.Fatalf("unconfirmed status error = %v", err)
	}
	if err := leases.Hold(ctx, "reach-guest-1", "reach-token", "device-control-guest", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := node.RoutedGuestClose(ctx, "reach-guest-1", "device-control-guest", "reach-token"); err != nil {
		t.Fatalf("close: %v", err)
	}
	closed, err := node.RoutedGuestStatus(ctx, "reach-guest-1", "reach-token")
	if err != nil || closed.Alive || closed.Reason != "not_found" {
		t.Fatalf("closed status = %+v, %v", closed, err)
	}
}
