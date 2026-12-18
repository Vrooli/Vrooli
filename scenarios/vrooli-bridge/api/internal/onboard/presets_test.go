package onboard

import (
	"testing"

	"github.com/stretchr/testify/require"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

func TestSetupPresetsResolveThroughSharedProfileRegistry(t *testing.T) {
	// Every canonical profile name and shared alias is an accepted Bridge
	// preset and resolves to the canonical profile without a duplicate table.
	names := append(append([]string(nil), setupcontract.Names()...), setupcontract.AliasNames()...)
	for _, name := range names {
		profile, ok := profileForSetupPreset(name)
		require.True(t, ok, "shared setup profile name %q must be an accepted preset", name)
		resolved, err := setupcontract.Resolve(name)
		require.NoError(t, err)
		require.Equal(t, resolved.Name, profile)
		policy, err := MachinePolicyForSetupPreset(name)
		require.NoError(t, err)
		require.NotEmpty(t, policy)
		require.True(t, knownSetupPreset(name))
	}
	// Policy-only presets remain accepted because they are Bridge machine
	// policies; each names a canonical setup profile rather than a raw literal.
	for name := range policyOnlyPresets {
		profile, ok := profileForSetupPreset(name)
		require.True(t, ok, "policy-only preset %q must resolve", name)
		require.Contains(t, setupcontract.Names(), profile)
	}
	_, ok := profileForSetupPreset("staging")
	require.False(t, ok)
}
