//go:build linux

package desktopcompanion

import (
	"context"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Run against a staged host CLI on a real unlocked local Wayland login.
// This exercises manifest dispatch and the companion wire format without
// requesting a portal grant, reading pixels or emitting input.
func TestLiveWaylandLoginProbe(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_TEST_WAYLAND_LOGIN") != "1" {
		t.Skip("requires a local Wayland login and the host CLI on PATH")
	}
	var probe wayland.SessionProbe
	defer probe.Close()
	pin := waylandSessionPin{requested: "active-user", uid: uint32(os.Getuid())}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var previous string
	for i := 0; i < 2; i++ {
		facts, err := probe.Check(ctx)
		require.NoError(t, err)
		require.NoError(t, pin.accept(facts, time.Now()))
		require.NotEqual(t, previous, facts.ObservedAt)
		previous = facts.ObservedAt
	}
}
