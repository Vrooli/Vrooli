//go:build linux

package desktopcompanion

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"google.golang.org/protobuf/proto"
)

func TestWaylandSessionFactsRequireExactFreshUnlockedPeer(t *testing.T) {
	now := time.Now().UTC()
	base := cliv1.CliDesktopSessionFacts{SessionId: "86", PeerPid: 42, Uid: 1000, PeerUid: 1000, Type: "wayland", Active: true, Matched: true, ObservedAt: now.Format(time.RFC3339Nano)}
	require.NoError(t, verifyWaylandSession(&base, "86", 42, 1000, now))
	require.NoError(t, verifyWaylandSession(&base, "86", 0, 1000, now), "host-discovered positive peer is accepted")
	missing := proto.CloneOf(&base)
	missing.PeerPid = 0
	require.Error(t, verifyWaylandSession(missing, "86", 0, 1000, now))
	cases := []func(*cliv1.CliDesktopSessionFacts){
		func(f *cliv1.CliDesktopSessionFacts) { f.Locked = true }, func(f *cliv1.CliDesktopSessionFacts) { f.Active = false },
		func(f *cliv1.CliDesktopSessionFacts) { f.Remote = true }, func(f *cliv1.CliDesktopSessionFacts) { f.Matched = false },
		func(f *cliv1.CliDesktopSessionFacts) { f.Type = "x11" }, func(f *cliv1.CliDesktopSessionFacts) { f.PeerPid = 43 },
		func(f *cliv1.CliDesktopSessionFacts) { f.PeerUid = 0 }, func(f *cliv1.CliDesktopSessionFacts) { f.SessionId = "87" },
		func(f *cliv1.CliDesktopSessionFacts) {
			f.ObservedAt = now.Add(-3 * time.Second).Format(time.RFC3339Nano)
		},
		func(f *cliv1.CliDesktopSessionFacts) { f.ObservedAt = now.Add(time.Second).Format(time.RFC3339Nano) },
	}
	for _, mutate := range cases {
		f := proto.CloneOf(&base)
		mutate(f)
		require.Error(t, verifyWaylandSession(f, "86", 42, 1000, now))
	}
}

func TestActiveWaylandSessionPinRequiresResetBeforeRebinding(t *testing.T) {
	now := time.Now().UTC()
	first := cliv1.CliDesktopSessionFacts{SessionId: "86", PeerPid: 42, Uid: 1000, PeerUid: 1000, Type: "wayland", Active: true, Matched: true, ObservedAt: now.Format(time.RFC3339Nano)}
	second := proto.CloneOf(&first)
	second.SessionId = "87"
	pin := &waylandSessionPin{requested: "active-user", uid: 1000}
	require.NoError(t, pin.accept(&first, now))
	require.Error(t, pin.accept(second, now), "new login must not inherit the old portal grant")
	pin.reset()
	require.NoError(t, pin.accept(second, now))
}
