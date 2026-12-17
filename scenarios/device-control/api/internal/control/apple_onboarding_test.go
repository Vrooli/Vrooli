package control

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type appleProbe struct{ strategy.Declaration }

func (p *appleProbe) ID() string { return p.StrategyID }
func (p *appleProbe) Describe(context.Context) (strategy.Declaration, error) {
	return p.Declaration, nil
}

func TestAppleOnboardingProbesOnlyTheSelectedTarget(t *testing.T) {
	p := &appleProbe{strategy.Declaration{StrategyID: "ios-simctl", Status: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{strategy.CapInput: {Status: strategy.StatusAvailable}}}}
	service := &Service{registry: registry.New(p)}
	ctx := context.Background()
	probe := func(kind string) map[string]string {
		result := service.OnboardingLive(ctx, kind)
		require.Len(t, result, 1)
		return result[0]
	}
	require.Equal(t, strategy.StatusUnavailable, probe("ios-simulator")["status"])
	p.Capabilities[strategy.CapScreenshot] = strategy.Capability{Status: strategy.StatusAvailable}
	require.Equal(t, strategy.StatusAvailable, probe(" IOS-SIMULATOR ")["status"])
	phone := probe("ios")
	require.Equal(t, "ios-xcuitest", phone["id"])
	require.Equal(t, strategy.StatusUnavailable, phone["status"])
	require.NotContains(t, phone["next_action"], "simulator")
	p.Status = strategy.StatusUnsupported
	require.Equal(t, strategy.StatusUnsupported, probe("ios-simulator")["status"])
	p.Status = strategy.StatusUnavailable
	p.NextActions = []string{"Boot the selected simulator."}
	require.Equal(t, p.NextActions[0], probe("ios-simulator")["next_action"])
}
