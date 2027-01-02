package onboard_test

import (
	"context"
	"testing"

	onboardhandler "vrooli-bridge/handlers/onboard"
	"vrooli-bridge/internal/auth"
	internalmachines "vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/onboard"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
)

type capturedStart struct {
	onboard.Service
	input onboard.StartInput
}

func (c *capturedStart) StartMachineEnrollment(_ context.Context, _ string, in onboard.StartInput) (onboard.MachineEnrollmentDecision, error) {
	c.input = in
	return onboard.MachineEnrollmentDecision{Decision: onboard.Decision{OpID: "op"}}, nil
}

// A join-only setup installs the agent and no tool that could apply a selection
// over there, so applying the Machine's usual one would fail every such join.
func TestAJoinOnlySetupAppliesNoSelectionNobodyAskedFor(t *testing.T) {
	for preset, applies := range map[string]bool{"presence": false, "rental": false, "development": true} {
		policy, err := onboard.MachinePolicyForSetupPreset(preset)
		require.NoError(t, err)
		service := &capturedStart{}
		h := onboardhandler.NewConnectHandler(onboardhandler.Deps{Service: service, Machines: selectedMachineReader{machine: internalmachines.Machine{
			ID: "m", Lifecycle: internalmachines.LifecycleActive, DesiredProfileID: policy, DesiredProfileVersion: "v1",
			Locators: []internalmachines.Locator{{Kind: "hostname", Value: "web-01.example.com"}},
		}}})
		_, err = h.StartOnboarding(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}), connect.NewRequest(&onboardv1.StartOnboardingRequest{MachineId: "m", Host: "web-01.example.com", SetupPreset: preset}))
		require.NoError(t, err)
		require.Equal(t, applies, service.input.Selection != nil && service.input.Selection.Apply, preset)
	}
}
