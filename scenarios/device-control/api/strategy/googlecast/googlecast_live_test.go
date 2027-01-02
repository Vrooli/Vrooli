package googlecast

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// A receiver check must never start playback or change volume. Require
// the exact Cast ID; a friendly name or model cannot choose a target.
func TestLiveGoogleCastReceiver(t *testing.T) {
	if os.Getenv("GOOGLECAST_LIVE_CHECK") != "1" {
		t.Skip("requires an explicitly selected local Cast receiver")
	}
	id := strings.TrimSpace(os.Getenv("DEVICE_CONTROL_GOOGLE_CAST_IDENTITY"))
	require.NotEmpty(t, id)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	adapter := New()
	found, err := adapter.ForReceiver(Device{IdentityKey: id}).Enumerate(ctx)
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, strategy.StatusAvailable, found[0].Health)
	d := Device{IdentityKey: id, Endpoint: found[0].Endpoint, PeerSHA256: found[0].Transports[0].CastPeerSHA256}
	require.NotEmpty(t, d.PeerSHA256)
	state, err := adapter.ForReceiver(d).ReadState(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, state.Properties)
}
