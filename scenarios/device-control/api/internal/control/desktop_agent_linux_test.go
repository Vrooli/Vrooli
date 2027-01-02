package control

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// Run the real signed helper on a private Xvfb. The synthetic login probe
// only recognizes the process and UID of this test's X server. No existing
// desktop, credentials, device discovery or OS login service is involved.
func desktopAgentFixture(t *testing.T, svc *Service, confirm func(context.Context, uuid.UUID) error) (*DesktopViewer, string) {
	t.Helper()
	dir := testutil.SocketDir(t)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("XAUTHORITY", "")
	t.Setenv("PATH", "/usr/bin:/bin")
	display, _, pid := testutil.IsolatedDisplay(t)
	lock := filepath.Join(dir, "locked")
	// Produce the observation at probe time without spawning a clock process.
	probe := fmt.Sprintf(`#!/bin/bash
test "$*" = "host desktop-session --session-id 42 --peer-pid %[1]d --json" || exit 1
TZ=UTC0 printf -v observed '%%(%%FT%%TZ)T' -1 || exit 1
if test ! -e "$HOME/probe-ready"; then printf '%%s' "$observed" > "$HOME/probe-ready"; fi
locked=false
if test -f "$HOME/locked"; then locked=true; fi
printf '{"sessionId":"42","peerPid":"%[1]d","uid":%[2]d,"peerUid":%[2]d,"type":"x11","matched":true,"active":true,"locked":%%s,"observedAt":"%%s"}\n' "$locked" "$observed"
`, pid, os.Getuid())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "vrooli"), []byte(probe), 0700))
	ready := filepath.Join(dir, "probe-ready")
	t.Setenv("PATH", dir)
	svc.registry = registry.New(hostdesktop.NewWithConfig(hostdesktop.Config{Display: os.Getenv("DISPLAY"), SessionType: "x11"}))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "fixture", HostNodeID: "fixture"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := desktophelper.Config{
		Version: 1, Surface: surface, SessionID: "42", Display: display, XAuthorityFile: os.Getenv("XAUTHORITY"), StateDirectory: filepath.Join(dir, "state"), GrantStatusFile: filepath.Join(dir, "grants.json"),
	}
	viewer := serveDesktopAgentFixture(t, svc, dir, "", config, confirm)
	require.FileExists(t, ready, "synthetic desktop source did not answer its login probe")
	return viewer, lock
}

func serveDesktopAgentFixture(t *testing.T, svc *Service, dir, ownerPath string, config desktophelper.Config, confirm func(context.Context, uuid.UUID) error) *DesktopViewer {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	path := filepath.Join(dir, "helper.json")
	config, err = desktophelper.ProvisionConfig(path, config, func(string) (string, error) { return base64.StdEncoding.EncodeToString(public), nil })
	require.NoError(t, err)
	owner, err := NewLocalDesktopAdmission(svc, private, hostdesktop.ID, config.Surface, func(ctx context.Context) (desktophelper.Registration, error) {
		return desktophelper.ReadRegistration(ctx, path)
	})
	require.NoError(t, err)
	owner.confirmAgent = confirm
	listener, closeListener, err := desktophelper.ListenOwner(filepath.Join(dir, "owner.json"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 2)
	go func() { done <- owner.serveDesktopOwner(ctx, listener, config) }()
	go func() { done <- desktophelper.RunBound(ctx, path, ownerPath, desktophelper.SessionEnvironment{}) }()
	t.Cleanup(func() {
		cancel()
		defer closeListener()
		for range 2 {
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("fixture shutdown timeout")
			}
		}
	})
	// Registration can appear while helper startup is still settling. Wait for
	// the durable running lifecycle so cleanup never cancels schema work.
	require.Eventually(t, func() bool {
		viewer := svc.desktopViewer.Load()
		if viewer == nil || viewer.State(ctx).Availability != "ready" {
			return false
		}
		receipt, err := desktophelper.ReadLifecycleReceipt(ctx, path)
		return err == nil && receipt.Status == sessions.HelperLifecycleRunning
	}, 15*time.Second, 25*time.Millisecond, "desktop helper did not reach running lifecycle")
	return svc.desktopViewer.Load()
}

func TestDesktopAgentRequiresConsentAndOneObservedFramePerEffect(t *testing.T) {
	svc, _ := testService(t)
	ctx := t.Context()
	binding := DeviceTargetRunBinding{RunID: uuid.New(), TargetID: hostdesktop.ID, Owner: "workspace", GrantReceipt: "fixture", ExpiresAt: time.Now().Add(2 * time.Minute)}
	var permit, active atomic.Bool
	active.Store(true)
	type barrier struct{}
	status := func(ctx context.Context, request DeviceTargetRunBinding) (bool, error) {
		if entered, ok := ctx.Value(barrier{}).(chan struct{}); ok {
			close(entered)
			<-ctx.Done()
			return false, ctx.Err()
		}
		return active.Load() && request.RunID == binding.RunID && request.GrantReceipt == binding.GrantReceipt, nil
	}
	var questions atomic.Int32
	viewer, lock := desktopAgentFixture(t, svc, func(_ context.Context, run uuid.UUID) error {
		if questions.Add(1) == 1 {
			// A competing peer must never be able to answer the person’s prompt.
			d := svc.desktopViewer.Load()
			d.mu.Lock()
			stream, token, frame := d.stream, d.token, d.frame
			d.mu.Unlock()
			require.ErrorIs(t, d.Input(ctx, token, frame.revision, "ArrowDown", DeviceTargetInput{}), ErrDeviceTargetLease)
			action, err := frame.action("ArrowDown", DeviceTargetInput{})
			require.NoError(t, err)
			_, err = d.client.Act(ctx, connect.NewRequest(&desktopv1.OwnerActRequest{Session: stream.session, CommandId: uuid.NewString(), GeometryRevision: frame.geometry, Action: action}))
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		}
		if permit.Load() && run == binding.RunID {
			return nil
		}
		return ErrDesktopSharingDeclined
	})
	_, err := svc.RequestDesktopTurn(coredb.WithTestMode(ctx), binding)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	lifetime := time.Minute
	tab := uuid.NewString()
	begin := func() (*DesktopAgentTurn, *DesktopStream, func()) {
		human, err := viewer.Claim(ctx, "")
		require.NoError(t, err)
		live, leaveHuman, err := viewer.Subscribe(ctx, tab)
		require.NoError(t, err)
		_, err = live.observe(ctx)
		require.NoError(t, err)
		require.Nil(t, svc.CurrentDesktopAgent(ctx))
		// Start the controlled lifetime after preview setup so CPU load cannot
		// consume the turn's expiry before consent begins.
		candidate := binding
		candidate.ExpiresAt = time.Now().Add(lifetime)
		pending, err := svc.RequestDesktopTurn(ctx, candidate)
		require.NoError(t, err)
		require.Nil(t, svc.CurrentDesktopAgent(ctx))
		require.ErrorIs(t, viewer.ShareDesktop(ctx, pending.ID, "wrong", human.ControlID, tab, status), ErrDeviceTargetLease)
		require.ErrorIs(t, viewer.ShareDesktop(ctx, pending.ID, human.LeaseToken, human.ControlID, uuid.NewString(), status), ErrDeviceTargetLease)
		if !permit.Load() {
			require.Zero(t, questions.Load())
			require.ErrorIs(t, viewer.ShareDesktop(ctx, pending.ID, human.LeaseToken, human.ControlID, tab, status), ErrDesktopSharingDeclined)
			require.ErrorIs(t, viewer.ShareDesktop(ctx, pending.ID, human.LeaseToken, human.ControlID, tab, status), ErrDeviceTargetLease)
			candidate.ExpiresAt = time.Now().Add(lifetime)
			pending, err = svc.RequestDesktopTurn(ctx, candidate)
			require.NoError(t, err)
			permit.Store(true)
		}
		require.NoError(t, viewer.ShareDesktop(ctx, pending.ID, human.LeaseToken, human.ControlID, tab, status))
		leaveHuman()
		agent := svc.CurrentDesktopAgent(ctx)
		require.NotNil(t, agent)
		require.NotEqual(t, human.ControlID, agent.ID())
		leases := svc.ListLiveSessions()
		require.Len(t, leases, 1)
		require.Equal(t, desktopOwnerActorPrefix+agent.actor(), leases[0].Actor)
		require.False(t, leases[0].ExpiresAt.After(candidate.ExpiresAt))
		viewer.rpc.mu.Lock()
		signed := viewer.rpc.sessions[agent.ID()].grant
		viewer.rpc.mu.Unlock()
		require.Contains(t, signed.Operations, "transfer")
		require.NotContains(t, signed.Operations, "open")
		require.Nil(t, svc.CurrentDesktopAgent(coredb.WithTestMode(ctx)))
		require.ErrorIs(t, viewer.Release(ctx, human.LeaseToken), ErrDeviceTargetLease)
		_, err = viewer.Claim(ctx, "")
		require.ErrorIs(t, err, ErrDeviceTargetBusy)
		_, err = viewer.client.Observe(ctx, connect.NewRequest(&desktopv1.OwnerObserveRequest{Session: agent.stream.session}))
		require.Error(t, err, "a local Unix peer cannot impersonate the delegated actor")
		current, leave, err := viewer.Subscribe(ctx, tab)
		require.NoError(t, err)
		_, err = current.observe(ctx)
		require.NoError(t, err)
		target, err := agent.Attach(ctx)
		require.NoError(t, err)
		require.Equal(t, "agent", target.Driver)
		require.Equal(t, binding.RunID.String(), target.AgentRunID)
		return agent, current, leave
	}
	agent, stream, leave := begin()
	sub, err := viewer.SubscribeActivity(ctx)
	require.NoError(t, err)
	defer sub.Close()
	watched, stop := context.WithCancel(ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- stream.Watch(watched, func(strategy.Frame) {}) }()
	tap := workspaceTap(217, 123, 640, 480)
	require.ErrorIs(t, agent.Input(ctx, uuid.NewString(), tap), ErrDeviceTargetFrame)
	for _, action := range []DeviceTargetInput{tap, {Kind: "right"}} {
		revision := uuid.NewString()
		shot, err := agent.Observe(ctx, revision)
		require.NoError(t, err)
		require.Equal(t, 640, shot.Width)
		require.Equal(t, 480, shot.Height)
		require.Equal(t, revision, shot.Revision)
		require.ErrorIs(t, agent.Input(ctx, revision, DeviceTargetInput{Kind: "home"}), ErrDeviceTargetInput)
		require.NoError(t, agent.Input(ctx, revision, action))
		require.ErrorIs(t, agent.Input(ctx, revision, action), ErrDeviceTargetFrame)
		_, err = agent.Observe(ctx, revision)
		require.ErrorIs(t, err, ErrDeviceTargetLease)
		select {
		case event := <-sub.Events():
			if action.Kind == "tap" {
				require.Equal(t, surfaceactivity.Click, event.Kind)
				require.Equal(t, 217, event.At.X)
			} else {
				require.Equal(t, surfaceactivity.Key, event.Kind)
				require.Nil(t, event.At)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing gesture feedback")
		}
	}
	if _, err := os.Stat("/usr/bin/xdotool"); err == nil {
		cmd := exec.CommandContext(ctx, "/usr/bin/xdotool", "getmouselocation", "--shell")
		cmd.Env = []string{"DISPLAY=" + os.Getenv("DISPLAY"), "XAUTHORITY=" + os.Getenv("XAUTHORITY"), "HOME=" + os.Getenv("HOME")}
		coords, err := cmd.Output()
		require.NoError(t, err)
		require.Contains(t, string(coords), "X=217\nY=123\n")
	}
	_, err = viewer.TakeControl(ctx, uuid.NewString())
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	revision := uuid.NewString()
	_, err = agent.Observe(ctx, revision)
	require.NoError(t, err)
	// Hold the last authority check. Taking over must cancel the in-flight
	// operation and prevent a queued command from following the new owner.
	entered, result := make(chan struct{}), make(chan error, 1)
	bounded, cancel := context.WithTimeout(context.WithValue(ctx, barrier{}, entered), 3*time.Second)
	defer cancel()
	go func() { result <- agent.Input(bounded, revision, tap) }()
	select {
	case <-entered:
	case <-bounded.Done():
		t.Fatal("input never reached its authority check")
	}
	_, err = agent.Observe(ctx, uuid.NewString())
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	human, err := viewer.TakeControl(ctx, agent.ID())
	require.NoError(t, err)
	select {
	case err := <-result:
		require.ErrorIs(t, err, ErrDeviceTargetLease)
	case <-time.After(time.Second):
		t.Fatal("takeover failed to cancel pending input")
	}
	stop()
	<-stopped
	leave()
	require.NotEqual(t, human.ControlID, agent.ID())
	leases := svc.ListLiveSessions()
	require.Len(t, leases, 1)
	require.Equal(t, desktopOwnerActorPrefix+viewer.owner.principal.String(), leases[0].Actor)
	require.Nil(t, svc.CurrentDesktopAgent(ctx))
	require.NoError(t, viewer.Release(ctx, human.LeaseToken))
	select {
	case <-sub.Done():
	default:
		t.Fatal("presentation survived takeover")
	}
	_, err = agent.Observe(ctx, uuid.NewString())
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	agent, stream, leave = begin()
	active.Store(false)
	require.Eventually(t, func() bool {
		if svc.CurrentDesktopAgent(ctx) != nil || len(svc.ListLiveSessions()) != 0 {
			return false
		}
		viewer.mu.Lock()
		defer viewer.mu.Unlock()
		return viewer.stream == nil && viewer.retiring == nil
	}, 3*time.Second, 20*time.Millisecond)
	leave()
	active.Store(true)
	agent, stream, leave = begin()
	other, leaveOther, err := viewer.Subscribe(ctx, uuid.NewString())
	require.NoError(t, err)
	require.Same(t, stream, other)
	leave()
	require.Nil(t, svc.CurrentDesktopAgent(ctx), "another viewer cannot extend the approved turn")
	leaveOther()
	_, err = agent.Attach(ctx)
	require.ErrorIs(t, err, ErrDeviceTargetLease)

	lifetime = 2 * time.Second
	agent, stream, leave = begin()
	require.Eventually(t, func() bool {
		if svc.CurrentDesktopAgent(ctx) != nil || len(svc.ListLiveSessions()) != 0 {
			return false
		}
		viewer.mu.Lock()
		defer viewer.mu.Unlock()
		return viewer.stream == nil && viewer.retiring == nil
	}, 4*time.Second, 20*time.Millisecond)
	require.False(t, time.Now().Before(agent.binding.ExpiresAt))
	leave()

	lifetime = time.Minute
	agent, stream, leave = begin()
	require.NoError(t, os.WriteFile(lock, []byte("locked"), 0600))
	_, err = stream.observe(ctx)
	require.Error(t, err)
	require.Eventually(t, func() bool {
		if svc.CurrentDesktopAgent(ctx) != nil || len(svc.ListLiveSessions()) != 0 {
			return false
		}
		viewer.mu.Lock()
		defer viewer.mu.Unlock()
		return viewer.stream == nil && viewer.retiring == nil
	}, 3*time.Second, 20*time.Millisecond)
	leave()
}

func TestDesktopAgentRequiresFreshPixelsFromTheApprovedDisplay(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	display := desktopFrame{geometry: "original", display: "screen", width: 640, height: 480}
	request := make(chan struct{})
	agent := &DesktopAgentTurn{ctx: ctx, cancel: cancel, display: display, requested: time.Now(), observed: request}
	require.NoError(t, agent.acceptedFrame(strategy.Frame{Timestamp: agent.requested.Add(-time.Millisecond)}, display))
	select {
	case <-request:
		t.Fatal("an earlier in-flight capture answered the new request")
	default:
	}
	require.NoError(t, agent.acceptedFrame(strategy.Frame{Timestamp: time.Now()}, display))
	select {
	case <-request:
	default:
		t.Fatal("missing fresh approved capture")
	}
	display.geometry = "replacement"
	require.ErrorIs(t, agent.acceptedFrame(strategy.Frame{Timestamp: time.Now()}, display), ErrDeviceTargetFrame)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}
