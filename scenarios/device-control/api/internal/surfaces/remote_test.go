package surfaces

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
)

type remoteOnlyTV struct {
	*fakes.Strategy
	media      []strategy.MediaCommand
	properties []strategy.PropertySet
}

func (v *remoteOnlyTV) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "remote-only", Model: "Fixture TV", Serial: "fixture-tv", StrategyID: v.ID(), Transport: "remote", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC()}}, nil
}
func (v *remoteOnlyTV) ControlMedia(_ context.Context, c strategy.MediaCommand) error {
	v.media = append(v.media, c)
	return nil
}
func (v *remoteOnlyTV) GetProperty(context.Context, string) (any, error) { return nil, nil }
func (v *remoteOnlyTV) SetProperty(_ context.Context, c strategy.PropertySet) error {
	v.properties = append(v.properties, c)
	return nil
}

func TestRemoteOnlyTVUsesTheObservedActionsAndSameLease(t *testing.T) { // [REQ:DVC-P0-023]
	remote := &remoteOnlyTV{Strategy: fakes.New("android-tv-remote", strategy.StatusAvailable, strategy.CapInput, strategy.CapMedia, strategy.CapProperty)}
	remote.Declaration.Capabilities[strategy.CapMedia] = strategy.Capability{Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing}
	remote.Declaration.Operations = []string{"play", "pause"}
	remote.Declaration.Properties = []strategy.PropertyDescriptor{{Name: "volume", ValueType: "number", Writable: true}}
	f := newAdapterFixture(t, remote)
	p := "/remote-only"
	tv := decodeResponse[Surface](t, f.call("alice", p, "", "", 200))
	require.Equal(t, "tv", tv.Kind)
	require.Equal(t, map[string][]string{"input": {"remote"}, "media": {"remote"}, "property": {"remote"}}, tv.Transports)
	require.False(t, tv.CanObserve)
	require.True(t, tv.CanControl)
	require.ElementsMatch(t, []string{"input", "record", "key", "text", "media", "property"}, tv.Capabilities)
	claim := decodeResponse[Surface](t, f.call("alice", p+"/claim", "", "{}", 200))
	require.NotEmpty(t, claim.LeaseID)
	const key = `{"type":"key","key":"KEYCODE_DPAD_CENTER"}`
	f.call("bob", p+"/input", claim.LeaseID, key, 409)
	f.call("alice", p+"/input", claim.LeaseID, `{"type":"key","key":"KEYCODE_DPAD_CENTER","transport":"android-tv-remote"}`, 400)
	f.call("alice", p+"/input", claim.LeaseID, `{"type":"key","key":"KEYCODE_DPAD_CENTER","transport":"remote"}`, 200)
	f.call("alice", p+"/input", claim.LeaseID, `{"type":"media","media":"stop"}`, 503)
	f.call("alice", p+"/input", claim.LeaseID, `{"type":"media","media":"play"}`, 200)
	f.call("alice", p+"/input", claim.LeaseID, `{"type":"property","property":"volume","value":0.2}`, 200)
	f.call("alice", p+"/release", claim.LeaseID, "{}", 204)
	f.call("alice", p+"/input", claim.LeaseID, key, 409)
	require.Len(t, remote.Calls(), 1)
	require.Equal(t, "KEYCODE_DPAD_CENTER", remote.Calls()[0].Key.Key)
	require.Len(t, remote.media, 1)
	require.Equal(t, "play", remote.media[0].Action)
	require.Len(t, remote.properties, 1)
	require.Equal(t, "volume", remote.properties[0].Name)
	require.Equal(t, 0.2, remote.properties[0].Value)
}
