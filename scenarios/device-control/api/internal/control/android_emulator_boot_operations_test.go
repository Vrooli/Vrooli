package control

import (
	"context"
	"testing"
	"time"

	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestAndroidEmulatorBootOperationSurvivesRequestAndDeduplicates(t *testing.T) {
	service := New(strategyregistry.New())
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 2)
	failBoot := make(chan struct{})
	start := func(ctx context.Context, profile string) (AndroidEmulatorBoot, error) {
		started <- struct{}{}
		select {
		case <-failBoot:
			return AndroidEmulatorBoot{}, ErrAndroidEmulatorUnavailable
		case <-ctx.Done():
			return AndroidEmulatorBoot{}, ctx.Err()
		}
	}

	first, err := service.BeginAndroidEmulatorBoot(request, "owner", "profile", start)
	require.NoError(t, err)
	require.Equal(t, "starting", first.State)
	cancel()
	require.Eventually(t, func() bool { return len(started) == 1 }, time.Second, time.Millisecond)
	second, err := service.BeginAndroidEmulatorBoot(t.Context(), "owner", "profile", start)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Len(t, started, 1)
	_, exists := service.AndroidEmulatorBootStatus("another-owner", "profile")
	require.False(t, exists)
	_, blockers, complete := service.LifecycleInventory(t.Context())
	require.True(t, complete)
	require.Len(t, blockers, 1)

	close(failBoot)
	require.Eventually(t, func() bool {
		status, found := service.AndroidEmulatorBootStatus("owner", "profile")
		return found && status.State == "failed" && status.Code == "emulator_unavailable"
	}, time.Second, time.Millisecond)
	_, blockers, _ = service.LifecycleInventory(t.Context())
	require.Empty(t, blockers)

	retried, err := service.BeginAndroidEmulatorBoot(t.Context(), "owner", "profile", start)
	require.NoError(t, err)
	require.Equal(t, "starting", retried.State)
	require.Eventually(t, func() bool { return len(started) == 2 }, time.Second, time.Millisecond)
	require.Eventually(t, func() bool { return service.androidEmulatorBoots.active() == 0 }, time.Second, time.Millisecond)
}
