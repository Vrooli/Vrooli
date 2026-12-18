package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type outcomeStateReadFixture struct {
	*fakes.Strategy
	agentState strategy.DeviceState
	fullState  strategy.DeviceState
	agentReads int
	fullReads  int
}

func (f *outcomeStateReadFixture) ReadAgentState(context.Context) (strategy.DeviceState, error) {
	f.agentReads++
	return f.agentState, nil
}

func (f *outcomeStateReadFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	f.fullReads++
	return f.fullState, nil
}

func TestReadAgentOutcomeStateUsesBoundedStateUnlessTypedFieldIsMissing(t *testing.T) {
	t.Run("no typed terminal field required", func(t *testing.T) {
		fixture := &outcomeStateReadFixture{
			Strategy:   fakes.New("bounded-outcome-state", strategy.StatusAvailable),
			agentState: strategy.DeviceState{ScreenState: "on", LockState: "unlocked"},
		}
		svc := New(strategyregistry.New(fixture))
		svc.devices.Upsert(devicedomain.Record{ID: "bounded-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		state, err := svc.readAgentOutcomeState(context.Background(), "bounded-device", "usb", "", "")
		require.NoError(t, err)
		require.Equal(t, "on", state.ScreenState)
		require.Equal(t, 1, fixture.agentReads)
		require.Zero(t, fixture.fullReads, "ordinary turns should not pay for full diagnostics")
	})

	t.Run("required foreground field absent from bounded state", func(t *testing.T) {
		fixture := &outcomeStateReadFixture{
			Strategy:   fakes.New("bounded-outcome-fallback", strategy.StatusAvailable),
			agentState: strategy.DeviceState{ScreenState: "on", LockState: "unlocked"},
			fullState:  strategy.DeviceState{ScreenState: "on", LockState: "unlocked", ForegroundPackage: "com.example.app"},
		}
		svc := New(strategyregistry.New(fixture))
		svc.devices.Upsert(devicedomain.Record{ID: "fallback-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		state, err := svc.readAgentOutcomeState(context.Background(), "fallback-device", "usb", "com.example.app", "")
		require.NoError(t, err)
		require.Equal(t, "com.example.app", state.ForegroundPackage)
		require.Equal(t, 1, fixture.agentReads)
		require.Equal(t, 1, fixture.fullReads, "typed assertions retain the existing full-state fallback when the bounded snapshot omits their field")
	})
	t.Run("foreground marked stale uses exact transport freshness fallback", func(t *testing.T) {
		observedAt := time.Now().UTC()
		fixture := &outcomeStateReadFixture{
			Strategy: fakes.New("bounded-outcome-stale", strategy.StatusAvailable),
			agentState: strategy.DeviceState{
				ForegroundPackage: "com.example.old",
				Unavailable:       map[string]string{"foreground_package": "cached foreground observation is stale"},
			},
			fullState: strategy.DeviceState{
				ForegroundPackage: "com.example.fresh",
				Properties: map[string]strategy.PropertyValue{
					"volume": {Value: 0.4, Status: strategy.StatusAvailable, Transport: "usb", SourceTransport: "usb", StateDomain: "physical_output", ObservedAt: strategy.TimePtr(observedAt), Confidence: 1},
				},
			},
		}
		svc := New(strategyregistry.New(fixture))
		svc.devices.Upsert(devicedomain.Record{ID: "stale-fast-device", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
		state, err := svc.readAgentOutcomeState(context.Background(), "stale-fast-device", "usb", "com.example.fresh", "")
		require.NoError(t, err)
		require.Equal(t, "com.example.fresh", state.ForegroundPackage)
		require.Equal(t, 1, fixture.agentReads)
		require.Equal(t, 1, fixture.fullReads)
		volume := state.Properties["volume"]
		require.Equal(t, "usb", volume.SourceTransport, "fallback keeps the local transport label")
		require.Equal(t, strategy.TimePtr(observedAt), volume.ObservedAt, "fallback keeps source observation freshness")
	})

}

type stateUnavailableTransport struct{ id string }

func (s stateUnavailableTransport) ID() string { return s.id }
func (s stateUnavailableTransport) Describe(context.Context) (strategy.Declaration, error) {
	return strategy.Declaration{StrategyID: s.id, Status: strategy.StatusAvailable}, nil
}

type countedStateTransport struct {
	*fakes.Strategy
	state strategy.DeviceState
	reads int
}

func (s *countedStateTransport) ReadState(context.Context) (strategy.DeviceState, error) {
	s.reads++
	return s.state, nil
}

func TestReadDeviceStateOnTransportDoesNotQuerySecondaryTransport(t *testing.T) {
	observedAt := time.Now().UTC()
	primary := stateUnavailableTransport{id: "fast-route-without-state"}
	cast := &countedStateTransport{
		Strategy: fakes.New("google-cast", strategy.StatusAvailable, strategy.CapProperty),
		state: strategy.DeviceState{Properties: map[string]strategy.PropertyValue{
			"volume": {Value: 0.42, Status: strategy.StatusAvailable, Transport: "cast", SourceTransport: "google-cast", StateDomain: "receiver_volume", ObservedAt: strategy.TimePtr(observedAt), Confidence: 0.75},
		}},
	}
	svc := New(strategyregistry.New(primary, cast))
	const deviceID = "composed-device-state-fallback"
	svc.devices.Upsert(devicedomain.Record{
		ID: deviceID, StrategyID: primary.id, Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		Transports: []strategy.DeviceTransport{
			{Name: "usb", StrategyID: primary.id, Health: strategy.StatusAvailable},
			{Name: "cast", StrategyID: cast.ID(), Health: strategy.StatusAvailable},
		},
	})

	_, err := svc.ReadDeviceStateOnTransport(context.Background(), deviceID, "usb")
	require.ErrorContains(t, err, "selected transport \"usb\" does not expose a state reader")
	require.Zero(t, cast.reads, "the latency-sensitive exact-route read must not wait on an unrelated Cast transport")

	// Broad diagnostics retain their explicit cross-transport fallback path.
	state, err := svc.ReadDeviceState(context.Background(), deviceID)
	require.NoError(t, err)
	require.Equal(t, 1, cast.reads)
	volume := state.Properties["volume"]
	require.Equal(t, "google-cast", volume.SourceTransport, "device-wide fallback retains the source transport")
	require.Equal(t, strategy.TimePtr(observedAt), volume.ObservedAt, "device-wide fallback retains observation freshness")
}

func TestAgentOutcomeStateNeverFallsBackToSlowSecondaryTransport(t *testing.T) {
	primary := &outcomeStateReadFixture{
		Strategy: fakes.New("fast-usb", strategy.StatusAvailable),
		agentState: strategy.DeviceState{Unavailable: map[string]string{
			strategy.AgentStateFieldForegroundPackage: "selected USB probe unavailable",
		}},
		fullState: strategy.DeviceState{Unavailable: map[string]string{
			strategy.AgentStateFieldForegroundPackage: "selected USB readback unavailable",
		}},
	}
	cast := &countedStateTransport{
		Strategy: fakes.New("slow-cast", strategy.StatusAvailable, strategy.CapProperty),
		state: strategy.DeviceState{Properties: map[string]strategy.PropertyValue{
			"volume": {Value: 0.5, Status: strategy.StatusAvailable, Transport: "cast", SourceTransport: "google-cast"},
		}},
	}
	svc := New(strategyregistry.New(primary, cast))
	svc.devices.Upsert(devicedomain.Record{
		ID: "agent-pinned-usb", StrategyID: primary.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		Transports: []strategy.DeviceTransport{
			{Name: "usb", StrategyID: primary.ID(), Health: strategy.StatusAvailable},
			{Name: "cast", StrategyID: cast.ID(), Health: strategy.StatusAvailable},
		},
	})
	_, err := svc.readAgentOutcomeState(context.Background(), "agent-pinned-usb", "usb", "com.example.reader", "")
	require.ErrorContains(t, err, `selected transport "usb" returned no usable state observation`)
	require.Equal(t, 1, primary.agentReads)
	require.Equal(t, 1, primary.fullReads, "only the exact selected route may receive a more complete readback")
	require.Zero(t, cast.reads, "AgentRun must not block on a slow Cast observation after its selected USB route failed")
}
