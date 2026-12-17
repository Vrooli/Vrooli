package androidadb

import (
	"bufio"
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestGuestDisplayExactStateAndBounds(t *testing.T) {
	screen, err := parseGuestDisplay("ON 320 640 0")
	require.NoError(t, err)
	require.Equal(t, WorkspaceDisplay{Width: 320, Height: 640, Rotation: "0"}, screen)
	_, err = parseGuestDisplay("LOCKED")
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
	for _, value := range []string{"", "LOCKED ON", "ON 320 0 0", "OFF 320 640 0", "ON 320 640 4", "ON 320 640 0 stale", "ON 65535 65535 0", "ON 8193 8193 1", "ON -10 2 0"} {
		_, err := parseGuestDisplay(value)
		require.ErrorIs(t, err, ErrWorkspaceDisplayUnavailable, value)
	}
}

func TestGuestDisplayNeverReusesAProbeOrPromotesAnOrdinaryRoute(t *testing.T) {
	const id = "emulator-avd-0123456789abcdef0123456789abcdef"
	const home = "/tmp/agent-avd-fixture"
	base := NewIsolatedGuest("40561", home, "emulator-5586")
	guest := runnerGuest(base.runner)
	require.True(t, guest.bind("agent-avd-fixture", home+"/agent-avd-fixture.avd", id, "2"))
	a := base.ForDevice(id).(*Adapter)
	require.Len(t, a.ControllerProfile().Buttons, len(guestButtons))
	stale := base.ForDevice(id).(*Adapter)
	pinned := a.runner.(avdRunner)
	pinned.pinnedTransport = "3"
	stale.runner = pinned
	require.Empty(t, stale.ControllerProfile())
	require.Nil(t, stale.pinnedGuest())
	require.Error(t, stale.SetControllerState(t.Context(), strategy.ControllerState{Buttons: []string{"BACK"}}))
	host, peer := net.Pipe()
	defer peer.Close()
	require.NoError(t, host.SetDeadline(time.Now().Add(3*time.Second)))
	done := make(chan struct{})
	close(done)
	guest.display.wire = &workspaceInputWire{stdin: host, stdout: host, cancel: func() { _ = host.Close() }, done: done}
	guest.display.reader = bufio.NewReaderSize(host, 64)
	defer base.CloseGuestDisplay()
	complete := make(chan bool, 1)
	go func() {
		for _, step := range []struct{ command, reply string }{
			{"?", "ON 320 640 0\n"}, {"?", "LOCKED\n"}, {"?", "ON 640 320 1\n"}, {"K\x05", "OK\n"}, {"K\x00", "OK\n"},
		} {
			in := make([]byte, len(step.command))
			if _, err := io.ReadFull(peer, in); err != nil || string(in) != step.command {
				complete <- false
				return
			}
			if _, err := io.WriteString(peer, step.reply); err != nil {
				complete <- false
				return
			}
		}
		complete <- true
	}()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := a.ReadWorkspaceDisplay(ctx)
	require.Error(t, err)
	first, err := a.ReadWorkspaceDisplay(t.Context())
	require.NoError(t, err)
	require.Equal(t, 320, first.Width)
	_, err = a.ReadWorkspaceDisplay(t.Context())
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
	next, err := a.ReadWorkspaceDisplay(t.Context())
	require.NoError(t, err)
	require.Equal(t, 640, next.Width)
	require.Equal(t, "1", next.Rotation)
	for _, state := range []strategy.ControllerState{{Buttons: []string{"DPAD_UP", "DPAD_UP"}}, {Buttons: []string{"arbitrary"}}, {Axes: []strategy.ControllerAxis{{Name: "axis", Value: 1}}}} {
		require.Error(t, a.SetControllerState(t.Context(), state))
	}
	require.NoError(t, a.SetControllerState(t.Context(), strategy.ControllerState{Buttons: []string{"DPAD_UP", "DPAD_LEFT"}}))
	require.NoError(t, a.SetControllerState(t.Context(), strategy.ControllerState{}))
	require.True(t, <-complete)
	physical := NewWithRunner(&scriptedRunner{}, "fake-device")
	require.Empty(t, physical.ControllerProfile())
	require.Error(t, physical.SetControllerState(t.Context(), strategy.ControllerState{Buttons: []string{"DPAD_UP"}}))
}
