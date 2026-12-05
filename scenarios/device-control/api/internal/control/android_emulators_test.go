package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReadyAndroidEmulatorRequiresMatchingProfileAndEndpoint(t *testing.T) {
	service, _ := newNativeWorkspaceFixture(t)
	for _, boot := range []AndroidEmulatorBoot{
		{Profile: "another-profile", Serial: "emulator-1234"},
		{Profile: "Fixture phone", Serial: "emulator-5678"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		_, err := service.readyAndroidEmulator(ctx, "owner", boot)
		cancel()
		require.ErrorIs(t, err, ErrAndroidEmulatorUnavailable)
	}

	target, err := service.readyAndroidEmulator(t.Context(), "owner", AndroidEmulatorBoot{Profile: "Fixture phone", Serial: "emulator-1234"})
	require.NoError(t, err)
	require.Equal(t, deviceTargetTestID, target.ID)
	require.Equal(t, "ready", target.Availability)
	require.Equal(t, "idle", target.Driver)
	require.NotEmpty(t, target.ControlID)
	require.Empty(t, service.ListLiveSessions())
}
