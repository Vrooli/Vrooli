package control

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/hostdesktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// check-gnome --handoff supplies a throwaway login, GNOME Shell and GTK
// window. Only the login probe and assignment are synthetic. The two native
// confirmations, single chooser, signed IPC and native effects must be real.
func TestPrivateGNOMEAgentHandoff(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_NESTED_GNOME") != "handoff" {
		t.Skip("requires the private GNOME handoff launcher")
	}
	testutil.IsolatedGNOMELogin(t)
	t.Setenv("VROOLI_DESKTOP_REMEMBER_SHARING", "0")
	env := environment.OSReader{}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	dir := desktophelper.RuntimeOwnerDirectory(env)
	require.NotEmpty(t, dir)
	phase := func(name string) {
		t.Log(name)
		require.NoError(t, os.WriteFile("/tmp/phase-"+name, []byte("1"), 0600))
	}
	path := filepath.Join(dir, "owner.json")
	setup := desktophelper.NewLocalEnrollment(env, "fixture-host", func(created string) error {
		require.Equal(t, path, created)
		return nil
	})
	phase("connect")
	require.Equal(t, "starting", setup.Setup(ctx, true).State)
	owner, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	svc, _ := testService(t)
	svc.registry = registry.New(hostdesktop.NewWithConfig(hostdesktop.Config{SessionType: "wayland"}))
	viewer := serveDesktopAgentFixture(t, svc, dir, path, owner.Helper, desktophelper.AgentConfirmation(path, owner))
	require.True(t, viewer.CanRequestAgent(ctx))
	binding := DeviceTargetRunBinding{RunID: uuid.New(), TargetID: hostdesktop.ID, Owner: "workspace", GrantReceipt: "fixture", ExpiresAt: time.Now().Add(time.Minute)}
	request, err := svc.RequestDesktopTurn(ctx, binding)
	require.NoError(t, err)
	human, err := viewer.Claim(ctx, "")
	require.NoError(t, err)
	tab := uuid.NewString()
	live, leaveHuman, err := viewer.Subscribe(ctx, tab)
	require.NoError(t, err)
	defer leaveHuman()
	phase("chooser")
	picture, err := live.observe(ctx)
	require.NoError(t, err)
	require.Equal(t, 800, picture.Width)
	require.Equal(t, 600, picture.Height)
	phase("delegate")
	require.NoError(t, viewer.ShareDesktop(ctx, request.ID, human.LeaseToken, human.ControlID, tab, func(_ context.Context, request DeviceTargetRunBinding) (bool, error) { return request == binding, nil }))
	leaveHuman()
	agent := svc.CurrentDesktopAgent(ctx)
	require.NotNil(t, agent)
	stream, leave, err := viewer.Subscribe(ctx, tab)
	require.NoError(t, err)
	defer leave()
	_, err = stream.observe(ctx)
	require.NoError(t, err)
	_, err = agent.Attach(ctx)
	require.NoError(t, err)
	watch, stop := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() { defer close(ended); _ = stream.Watch(watch, func(strategy.Frame) {}) }()
	defer func() { stop(); <-ended }()
	waitFor := func(red, green, blue int) string {
		t.Helper()
		started := time.Now()
		for {
			revision := uuid.NewString()
			frame, err := agent.Observe(ctx, revision)
			require.NoError(t, err)
			img, err := png.Decode(bytes.NewReader(frame.Bytes))
			require.NoError(t, err)
			r, g, b, _ := img.At(200, 300).RGBA()
			near := func(v uint32, want int) bool { diff := int(v>>8) - want; return diff >= -15 && diff <= 15 }
			if near(r, red) && near(g, green) && near(b, blue) {
				t.Log("observed", r>>8, g>>8, b>>8, time.Since(started))
				return revision
			}
			require.Less(t, time.Since(started), 5*time.Second)
		}
	}
	revision := waitFor(17, 54, 94)
	tap := workspaceTap(300, 300, picture.Width, picture.Height)
	require.NoError(t, agent.Input(ctx, revision, tap))
	require.ErrorIs(t, agent.Input(ctx, revision, tap), ErrDeviceTargetFrame)
	revision = waitFor(9, 132, 88)
	require.NoError(t, agent.Input(ctx, revision, DeviceTargetInput{Kind: "select"}))
	revision = waitFor(184, 78, 32)
	recovered, err := viewer.TakeControl(ctx, agent.ID())
	require.NoError(t, err)
	require.ErrorIs(t, agent.Input(ctx, revision, tap), ErrDeviceTargetFrame)
	require.NoError(t, viewer.Release(ctx, recovered.LeaseToken))
	require.Empty(t, svc.ListLiveSessions())
}

// This is the configuration installed by prepare-portal-owner --confirm-on-desktop.
// Studio must still be able to remember an approved monitor before an account is linked.
func TestPrivateGNOMEPairableOwner(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_NESTED_GNOME") != "owner" {
		t.Skip("requires the private GNOME owner launcher")
	}
	testutil.IsolatedGNOMELogin(t)
	authority, err := credentialauthority.Default()
	require.NoError(t, err)
	_, err = authority.ActiveReferenceVersion("vrooli/device-control", "fixture-unconfigured")
	require.ErrorIs(t, err, credentialauthority.ErrUnconfigured)
	ctx, cancel := context.WithTimeout(t.Context(), 28*time.Second)
	defer cancel()
	dir := desktophelper.RuntimeOwnerDirectory(environment.OSReader{})
	require.NotEmpty(t, dir)
	owner, err := desktophelper.CreatePairablePortalOwner(dir, "fixture-host", hostdesktop.ID, desktophelper.Config{SessionID: "fixture-login", WaylandBackend: "gnome"})
	require.NoError(t, err)
	svc, _ := testService(t)
	svc.registry = registry.New(hostdesktop.NewWithConfig(hostdesktop.Config{SessionType: "wayland"}))
	path := filepath.Join(dir, "owner.json")
	viewer := serveDesktopAgentFixture(t, svc, dir, path, owner.Helper, nil)
	require.False(t, viewer.CanRequestAgent(ctx))
	// The operator first opens a preview, then takes and releases control twice.
	// Each transition opens a fresh signed session, with only one chooser.
	for i := range 3 {
		var token string
		if i != 0 {
			claim, err := viewer.Claim(ctx, "")
			require.NoError(t, err)
			token = claim.LeaseToken
		}
		live, leave, err := viewer.Subscribe(ctx, uuid.NewString())
		require.NoError(t, err)
		if i == 0 {
			require.NoError(t, os.WriteFile("/tmp/phase-chooser", []byte("1"), 0600))
		}
		read, stop := context.WithTimeout(ctx, 7*time.Second)
		picture, err := live.observe(read)
		stop()
		leave()
		require.NoError(t, err)
		require.Equal(t, 800, picture.Width)
		require.Equal(t, 600, picture.Height)
		if token != "" {
			require.NoError(t, viewer.Release(ctx, token))
		}
		t.Logf("turn %d (control=%t) received a frame and released", i+1, i != 0)
	}
	current, err := desktophelper.LoadOwnerBootstrap(path)
	require.NoError(t, err)
	require.Equal(t, owner, current, "screen permission must not change Portal account pairing")
}
