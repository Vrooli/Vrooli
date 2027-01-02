package strategy_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The topology vocabulary is closed and stable, so a caller can enumerate it
// instead of re-listing constants.
func TestProfileVocabularyIsClosed(t *testing.T) {
	require.NotEmpty(t, strategy.DeviceClasses())
	require.NotEmpty(t, strategy.DiscoveryScopes())
	require.NotEmpty(t, strategy.Platforms())
	require.NotEmpty(t, strategy.TransportKinds())
	require.NotEmpty(t, strategy.TransportRoles())
	// ScopeAll is a scan request, never something an adapter declares.
	require.NotContains(t, strategy.DiscoveryScopes(), strategy.ScopeAll)
	require.False(t, strategy.IsDiscoveryScope(strategy.ScopeAll))
}

func TestValidateProfileAcceptsCanonicalTopology(t *testing.T) {
	valid := strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassPhone, strategy.ClassTablet},
		DiscoveryScopes: []string{strategy.ScopeAndroid},
		TransportKind:   strategy.TransportKindADB,
		TransportRoles:  []string{strategy.TransportRoleDisplay, strategy.TransportRoleInput},
	}
	require.Empty(t, strategy.ValidateProfile(valid))
	require.False(t, valid.Zero())
	require.True(t, valid.DeclaresClass(strategy.ClassPhone))
	require.True(t, valid.DeclaresScope(strategy.ScopeAndroid))
	require.True(t, valid.DeclaresRole(strategy.TransportRoleDisplay))
}

func TestValidateProfileAcceptsAndValidatesGuidance(t *testing.T) {
	base := strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassPhone},
		DiscoveryScopes: []string{strategy.ScopeAndroid},
	}
	valid := base
	valid.Guidance = []strategy.GuidanceRef{{Title: "Connect a device", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide}}
	require.Empty(t, strategy.ValidateProfile(valid))
	require.NotEmpty(t, strategy.GuidanceKinds())
	require.True(t, strategy.IsGuidanceKind(strategy.GuidanceGuide))
	require.False(t, strategy.IsGuidanceKind("tweet"))

	for name, reference := range map[string]strategy.GuidanceRef{
		"missing title": {Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
		"unknown kind":  {Title: "Guide", Path: "docs/guides/connecting-a-device.md", Kind: "tweet"},
		"absolute path": {Title: "Guide", Path: "/etc/passwd", Kind: strategy.GuidanceGuide},
		"escaping path": {Title: "Guide", Path: "../secret.md", Kind: strategy.GuidanceGuide},
		"unclean path":  {Title: "Guide", Path: "docs/../guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
	} {
		t.Run(name, func(t *testing.T) {
			profile := base
			profile.Guidance = []strategy.GuidanceRef{reference}
			require.NotEmpty(t, strategy.ValidateProfile(profile))
		})
	}
	duplicate := base
	duplicate.Guidance = []strategy.GuidanceRef{
		{Title: "First", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
		{Title: "Second", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceReference},
	}
	require.NotEmpty(t, strategy.ValidateProfile(duplicate))
}

func TestValidateProfileRejectsIncompleteOrUnknownTopology(t *testing.T) {
	// An adapter that asserts a topology must declare both a class and a scope.
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{Platform: strategy.PlatformAndroid}))
	// Unknown platform, class or scope are declaration errors.
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{Platform: "plan9", DeviceClasses: []string{strategy.ClassPhone}, DiscoveryScopes: []string{strategy.ScopeAndroid}}))
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{DeviceClasses: []string{"toaster"}, DiscoveryScopes: []string{strategy.ScopeAndroid}}))
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{DeviceClasses: []string{strategy.ClassPhone}, DiscoveryScopes: []string{"nope"}}))
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{DeviceClasses: []string{strategy.ClassPhone}, DiscoveryScopes: []string{strategy.ScopeAndroid}, TransportKind: "carrier-pigeon"}))
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{DeviceClasses: []string{strategy.ClassPhone}, DiscoveryScopes: []string{strategy.ScopeAndroid}, TransportRoles: []string{"telepathy"}}))
	require.NotEmpty(t, strategy.ValidateProfile(strategy.Profile{DeviceClasses: []string{strategy.ClassPhone}, DiscoveryScopes: []string{strategy.ScopeAndroid}, TransportRoles: []string{strategy.TransportRoleInput, strategy.TransportRoleInput}}))
	// A zero profile is "nothing declared", which is valid but empty.
	require.True(t, strategy.Profile{}.Zero())
}
