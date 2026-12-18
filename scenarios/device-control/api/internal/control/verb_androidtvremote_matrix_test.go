package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/conformance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// tvRemoteFaultClient models a command that reaches the TV but loses its
// acknowledgement. It keeps acceptance uncertainty explicit and lets the
// service prove it never retries a one-shot key action.
type tvRemoteFaultClient struct {
	keys []string
}

func (c *tvRemoteFaultClient) Key(_ context.Context, key string) error {
	c.keys = append(c.keys, key)
	return errors.New("connection closed after key dispatch")
}

func (*tvRemoteFaultClient) Media(context.Context, strategy.MediaCommand) error { return nil }

type castNoActuationClient struct{ launches int }

func (*castNoActuationClient) Status(context.Context) (googlecast.ReceiverStatus, error) {
	return googlecast.ReceiverStatus{}, nil
}
func (*castNoActuationClient) SetVolume(context.Context, float64) error           { return nil }
func (*castNoActuationClient) SetMuted(context.Context, bool) error               { return nil }
func (c *castNoActuationClient) Launch(context.Context, string) error             { c.launches++; return nil }
func (*castNoActuationClient) Media(context.Context, string) error                { return nil }
func (*castNoActuationClient) Observe(context.Context, googlecast.Observer) error { return nil }
func (*castNoActuationClient) Close() error                                       { return nil }

func TestAndroidTVRemoteFlowFaultIsOneShotAndAndroidVerbGapsStayClosed(t *testing.T) {
	client := &tvRemoteFaultClient{}
	remote := androidtvremote.New(androidtvremote.WithClient(client))
	service := New(strategyregistry.New(remote))
	service.devices.Upsert(devices.Record{ID: "tv-remote", Kind: "physical", StrategyID: remote.ID(), Transport: "remote", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), Capabilities: []strategy.Capability{{Name: strategy.CapInput, Status: strategy.StatusAvailable}}})

	lease, err := service.Acquire("tv-remote", "fixture", time.Minute)
	require.NoError(t, err)
	_, err = service.ActuateDevice(context.Background(), "tv-remote", "fixture", lease.LeaseToken, DirectActuation{Transport: "remote", Key: "HOME"})
	require.ErrorContains(t, err, "connection closed after key dispatch")
	require.Equal(t, []string{"HOME"}, client.keys, "direct uncertain input must not replay")
	_, err = service.ReleaseContext(context.Background(), lease.ID)
	require.NoError(t, err)

	flow := Flow{ID: "remote-home-key", RetryBudget: 3, Steps: []Step{{ID: "home-key", Kind: "key", Target: "HOME", RequiredCapabilities: []string{strategy.CapInput}}}}
	result, err := service.Run(context.Background(), flow, "tv-remote", "fixture")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition)
	require.Equal(t, []string{"HOME", "HOME"}, client.keys, "acknowledgement loss must not replay the TV Remote key")

	// Android TV Remote is a complementary key transport. It cannot establish
	// the typed power, app lifecycle, or screen-capture postconditions required
	// by those Android verbs, so the direct operation must fail before sending.
	launch, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "tv-remote", App: "com.example.app"})
	require.NoError(t, err)
	require.NotEqual(t, "foreground_verified", launch.Status)
	require.Equal(t, []string{"HOME", "HOME"}, client.keys, "unsupported Android launch must not issue remote input")
	require.False(t, service.Validate(context.Background(), flowFromVerbRoute(conformance.AndroidVerbRoutes()[4]), remote.ID()).Runnable,
		"Android TV Remote cannot provide the typed package-lifecycle flow")
	declaration, err := remote.Describe(context.Background())
	require.NoError(t, err)
	for _, capability := range []string{strategy.CapAppLifecycle, strategy.CapScreenControl, strategy.CapScreenshot} {
		require.NotEqual(t, strategy.StatusAvailable, declaration.Capabilities[capability].Status)
	}
	for _, route := range conformance.AndroidVerbRoutes() {
		unsupported := false
		for _, capability := range route.DirectCapabilities {
			unsupported = unsupported || declaration.Capabilities[capability].Status != strategy.StatusAvailable
		}
		require.True(t, unsupported, "Android TV Remote must not qualify for Android %s", route.Verb)
	}
}

func TestGoogleCastCannotSatisfyAndroidVerbRoutes(t *testing.T) {
	client := &castNoActuationClient{}
	cast := googlecast.New(googlecast.WithClient(client))
	service := New(strategyregistry.New(cast))
	service.devices.Upsert(devices.Record{ID: "cast", Kind: "physical", StrategyID: cast.ID(), Transport: "cast", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	launch, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "cast", App: "com.example.app"})
	require.NoError(t, err)
	require.NotEqual(t, "foreground_verified", launch.Status)
	flow := flowFromVerbRoute(conformance.AndroidVerbRoutes()[4]) // launch
	require.False(t, service.Validate(context.Background(), flow, cast.ID()).Runnable)
	require.Zero(t, client.launches, "Cast receiver app launch must not be substituted for Android package lifecycle")

	declaration, err := cast.Describe(context.Background())
	require.NoError(t, err)
	for _, route := range conformance.AndroidVerbRoutes() {
		unsupported := false
		for _, capability := range route.DirectCapabilities {
			unsupported = unsupported || declaration.Capabilities[capability].Status != strategy.StatusAvailable
		}
		require.True(t, unsupported, "Cast must not qualify for Android %s", route.Verb)
	}
}
