package companion

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/platform-go/nodestate"
	"google.golang.org/protobuf/types/known/timestamppb"

	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"

	"vrooli-bridge/internal/presence"
)

func TestManagedInventoryInspectReportsSetupWithoutPushAndRecoversAfterReplacement(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	hub := presence.NewHub(scheduletest.New(now))
	conn := hub.Connect("laptop")
	hub.Heartbeat("laptop", presence.HealthSnapshot{
		OwnLimit:     nodestate.LevelLook,
		ReadingsOnly: true,
		Details:      map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile},
	})
	pusher := &fakeCommandPusher{}
	manager := NewManager(hub.IsOnline, pusher)
	manager.SetCapabilityReader(CapabilityReaderFromHub(hub))
	ctx := context.Background()

	denied, err := manager.Do(ctx, Request{Node: "laptop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, companionv1.CompanionState_COMPANION_STATE_FAILED, denied.GetState())
	require.Equal(t, ReasonManagedInventoryOnly, denied.GetReasonCode())
	require.Equal(t, RecoveryEnableDesktopCompanion, denied.GetRecovery())
	require.NotEmpty(t, denied.GetObservedAt())
	require.Empty(t, pusher.commands, "managed inventory agent must not receive an inspect push")
	require.True(t, hub.IsOnline("laptop"), "setup required must not report the connected agent offline")

	// Repeated reads of the Device Control tab stay a capability answer, not a
	// stream of new probes.
	again, err := manager.Do(ctx, Request{Node: "laptop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, ReasonManagedInventoryOnly, again.GetReasonCode())
	require.Empty(t, pusher.commands)

	// Ordinary supported lifecycle: the managed connection is replaced by a
	// fresh agent heartbeat with look-only viewing permission and no managed
	// inventory restriction.
	conn.Close()
	require.False(t, hub.IsOnline("laptop"))
	conn = hub.Connect("laptop")
	hub.Heartbeat("laptop", presence.HealthSnapshot{
		ToolchainPresent: true,
		OwnLimit:         nodestate.LevelLook,
		Details:          map[string]string{"desktop": "opted-in"},
	})
	defer conn.Close()
	require.True(t, hub.IsOnline("laptop"))

	fresh, err := manager.Do(ctx, Request{Node: "laptop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, companionv1.CompanionState_COMPANION_STATE_INSTALLING, fresh.GetState())
	require.Equal(t, "probe_pending", fresh.GetReasonCode())
	require.NotEqual(t, denied.GetOperationId(), fresh.GetOperationId())
	require.Len(t, pusher.commands, 1, "fresh desktop-capable replacement must be inspected normally")
	require.Equal(t, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT, pusher.commands[0].GetKind())
	require.Equal(t, "laptop", pusher.commands[0].GetNodeId())

	response := &companionv1.CompanionResponse{
		OperationId: fresh.GetOperationId(),
		NodeId:      "laptop",
		State:       companionv1.CompanionState_COMPANION_STATE_READY,
		ReasonCode:  "ready",
		ObservedAt:  timestamppb.New(now),
	}
	require.True(t, manager.Deliver(response))
	ready, err := manager.Do(ctx, Request{Node: "laptop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, companionv1.CompanionState_COMPANION_STATE_READY, ready.GetState())
	require.Equal(t, fresh.GetOperationId(), ready.GetOperationId())
	require.Len(t, pusher.commands, 1, "a fresh readback must not start another probe")
}

func TestManagedInventoryInspectDoesNotTrustStaleStatus(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	clock := scheduletest.New(now)
	hub := presence.NewHub(clock)
	conn := hub.Connect("laptop")
	defer conn.Close()
	hub.Heartbeat("laptop", presence.HealthSnapshot{
		Details: map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile},
	})
	reader := CapabilityReaderFromHub(hub)
	require.Equal(t, CapabilityManagedInventoryOnly, reader("laptop"))

	clock.Advance(presence.DefaultHeartbeatStaleAfter + time.Second)
	require.Equal(t, CapabilityUnknown, reader("laptop"), "stale profile is not current")

	pusher := &fakeCommandPusher{}
	manager := NewManager(hub.IsOnline, pusher)
	manager.SetCapabilityReader(reader)
	_, err := manager.Do(context.Background(), Request{Node: "laptop", Kind: inspect})
	require.True(t, errors.Is(err, ErrTargetUnavailable), "stale status stays unavailable rather than setup required")
	require.Empty(t, pusher.commands)
}

func TestCapabilityMappingPreservesOptedInAvailabilityAndAlternateTargets(t *testing.T) {
	cases := []struct {
		name     string
		snapshot presence.HealthSnapshot
		current  bool
		want     Capability
	}{
		{
			name:     "managed inventory is explicit denial",
			snapshot: presence.HealthSnapshot{Details: map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile}},
			current:  true,
			want:     CapabilityManagedInventoryOnly,
		},
		{
			name:     "trimmed managed inventory remains explicit",
			snapshot: presence.HealthSnapshot{Details: map[string]string{jobcase.ManagedProfile: " inventory "}},
			current:  true,
			want:     CapabilityManagedInventoryOnly,
		},
		{
			name: "look-only readings-only agent stays available",
			snapshot: presence.HealthSnapshot{
				OwnLimit: nodestate.LevelLook, ReadingsOnly: true,
			},
			current: true,
			want:    CapabilityAvailable,
		},
		{
			name:     "other managed profile stays compatible",
			snapshot: presence.HealthSnapshot{Details: map[string]string{jobcase.ManagedProfile: "future-profile"}},
			current:  true,
			want:     CapabilityAvailable,
		},
		{
			name:     "stale or absent current heartbeat is unknown",
			snapshot: presence.HealthSnapshot{Details: map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile}},
			current:  false,
			want:     CapabilityUnknown,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, CapabilityFromHealthSnapshot(tc.snapshot, tc.current))
		})
	}
}

func TestManagedInventoryCapabilityDoesNotAffectAlternateNode(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	hub := presence.NewHub(scheduletest.New(now))
	laptop := hub.Connect("laptop")
	defer laptop.Close()
	hub.Heartbeat("laptop", presence.HealthSnapshot{
		Details: map[string]string{jobcase.ManagedProfile: jobcase.InventoryProfile},
	})
	desktop := hub.Connect("desktop")
	defer desktop.Close()
	hub.Heartbeat("desktop", presence.HealthSnapshot{ToolchainPresent: true})

	pusher := &fakeCommandPusher{}
	manager := NewManager(hub.IsOnline, pusher)
	manager.SetCapabilityReader(CapabilityReaderFromHub(hub))
	ctx := context.Background()

	denied, err := manager.Do(ctx, Request{Node: "laptop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, ReasonManagedInventoryOnly, denied.GetReasonCode())
	allowed, err := manager.Do(ctx, Request{Node: "desktop", Kind: inspect})
	require.NoError(t, err)
	require.Equal(t, "probe_pending", allowed.GetReasonCode())
	require.Len(t, pusher.commands, 1)
	require.Equal(t, "desktop", pusher.commands[0].GetNodeId())
}
