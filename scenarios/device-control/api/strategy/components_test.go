package strategy_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestDeclaredHostComponentsMatchHostToolResolver(t *testing.T) {
	require.Equal(t, hosttools.Tools(), strategy.HostToolComponentNames())
}

func TestComponentCatalogIsCompleteAndHonest(t *testing.T) {
	components := strategy.Components()
	require.NotEmpty(t, components)
	seen := map[string]bool{}
	for _, component := range components {
		require.NotEmpty(t, component.Name)
		require.False(t, seen[component.Name], "duplicate component %q", component.Name)
		seen[component.Name] = true
		require.NotEmpty(t, component.Title)
		require.NotEmpty(t, component.Kind)
		require.NotEmpty(t, component.Reason)
		require.NotEmpty(t, component.License)
		require.NotEmpty(t, component.HealthCheck.Command)
		require.NotEmpty(t, component.HealthCheck.Description)
		require.NotEmpty(t, component.Artifacts, "component %q declares no artifacts", component.Name)
		for _, actionID := range []string{component.Actions.Install, component.Actions.Update, component.Actions.Repair, component.Actions.Verify} {
			require.NotEmpty(t, actionID)
			_, ok := strategy.Action(actionID)
			require.Truef(t, ok, "component %q names unknown action %q", component.Name, actionID)
		}
		for _, artifact := range component.Artifacts {
			require.NotEmpty(t, artifact.OS)
			require.NotEmpty(t, artifact.Arch)
			require.NotEmpty(t, artifact.Source)
			if artifact.SHA256 != "" {
				require.True(t, artifact.Pinned(), "artifact digest must be 64 hex characters")
			}
		}
	}
}

func TestADBArtifactsArePinnedAndVersioned(t *testing.T) {
	adb, ok := strategy.ComponentByName(strategy.ComponentADB)
	require.True(t, ok)
	require.NotEmpty(t, adb.Artifacts)
	for _, artifact := range adb.Artifacts {
		require.Truef(t, artifact.Pinned(), "adb %s/%s artifact must carry a pinned SHA-256", artifact.OS, artifact.Arch)
		require.NotContainsf(t, artifact.URL, "-latest-", "adb %s/%s must use a versioned URL, not a moving 'latest'", artifact.OS, artifact.Arch)
		require.Greaterf(t, artifact.SizeBytes, int64(0), "adb %s/%s artifact must record its size", artifact.OS, artifact.Arch)
	}
}

func TestComponentForHostSelectsExactThenWildcard(t *testing.T) {
	adb, ok := strategy.ComponentByName(strategy.ComponentADB)
	require.True(t, ok)
	windows := adb.ComponentForHost("windows", "amd64")
	require.NotNil(t, windows)
	require.Contains(t, windows.Files, "adb.exe")
	require.Contains(t, windows.Files, "AdbWinApi.dll")
	require.Contains(t, windows.Files, "AdbWinUsbApi.dll")
	require.Nil(t, adb.ComponentForHost("linux", "arm64"), "an undeclared platform must not receive a guessed binary")

	ffmpeg, ok := strategy.ComponentByName(strategy.ComponentFFmpeg)
	require.True(t, ok)
	require.NotNil(t, ffmpeg.ComponentForHost("linux", "arm64"))
}

func TestActionCatalogCoversEveryOnboardingAndComponentAction(t *testing.T) {
	actions := strategy.Actions()
	require.NotEmpty(t, actions)
	byID := map[string]strategy.ActionSpec{}
	for _, spec := range actions {
		require.NotEmpty(t, spec.ID)
		require.Empty(t, byID[spec.ID], "duplicate action %q", spec.ID)
		byID[spec.ID] = spec
		require.NotEmpty(t, spec.Title)
		require.NotEmpty(t, spec.Description)
		require.NotEmpty(t, spec.Owner)
		require.NotEmpty(t, spec.Kind)
		require.NotEmpty(t, spec.Instructions)
		require.NotEmpty(t, spec.Verification)
	}
	for _, id := range []string{
		strategy.ActionInstallAndroidSDK, strategy.ActionConnectUSB, strategy.ActionEnableUSBDebugging,
		strategy.ActionEnableWirelessDebugging, strategy.ActionProvisionUnlock, strategy.ActionJoinLANMulticast,
		strategy.ActionDiscoverTV, strategy.ActionPairAndroidTVRemote, strategy.ActionSavePairingCertificate,
		strategy.ActionBootIOSSimulator, strategy.ActionAttachIPhone, strategy.ActionChooseDeviceKind,
	} {
		require.Containsf(t, byID, id, "onboarding action %q has no spec", id)
	}
	for _, component := range strategy.Components() {
		for _, id := range []string{component.Actions.Install, component.Actions.Update, component.Actions.Repair, component.Actions.Verify} {
			require.Containsf(t, byID, id, "component %q action %q has no spec", component.Name, id)
		}
	}
}

func TestCapabilityAcceptsKeyUsesDeclaredKeySupport(t *testing.T) {
	legacy := strategy.Capability{Name: strategy.CapInput, Status: strategy.StatusAvailable}
	ok, _ := legacy.AcceptsKey("Tab")
	require.True(t, ok, "nil KeySupport preserves legacy adapter validation")

	any := strategy.Capability{Name: strategy.CapInput, Status: strategy.StatusAvailable, KeySupport: &strategy.KeySupport{Mode: "any"}}
	ok, _ = any.AcceptsKey("KEYCODE_TAB")
	require.True(t, ok)

	exact := strategy.Capability{Name: strategy.CapInput, Status: strategy.StatusAvailable, KeySupport: &strategy.KeySupport{Mode: "exact", Keys: []string{"DPAD_CENTER", "HOME"}, AllowsNumeric: true}}
	ok, _ = exact.AcceptsKey("KEYCODE_dpad_center")
	require.True(t, ok)
	ok, _ = exact.AcceptsKey("KEYCODE_ENTER")
	require.False(t, ok, "exact mode must refuse an unlisted key before dispatch")
	ok, _ = exact.AcceptsKey("66")
	require.True(t, ok)
	ok, reason := exact.AcceptsKey("Tab")
	require.False(t, ok)
	require.Contains(t, reason, "not accepted")
}

func TestValidateProfileChecksComponentRequirements(t *testing.T) {
	base := strategy.Profile{
		Platform:        strategy.PlatformAndroid,
		DeviceClasses:   []string{strategy.ClassPhone},
		DiscoveryScopes: []string{strategy.ScopeAndroid},
		Components:      []strategy.ComponentRequirement{{Name: strategy.ComponentADB, Required: true, Reason: "adb is the transport"}},
	}
	require.Empty(t, strategy.ValidateProfile(base))
	require.True(t, base.DeclaresComponent(strategy.ComponentADB))
	require.False(t, base.DeclaresComponent(strategy.ComponentFFmpeg))

	unknown := base
	unknown.Components = []strategy.ComponentRequirement{{Name: "nope", Required: true, Reason: "missing"}}
	require.NotEmpty(t, strategy.ValidateProfile(unknown))

	duplicate := base
	duplicate.Components = append(append([]strategy.ComponentRequirement(nil), base.Components...), base.Components[0])
	require.NotEmpty(t, strategy.ValidateProfile(duplicate))

	noReason := base
	noReason.Components = []strategy.ComponentRequirement{{Name: strategy.ComponentADB, Required: true}}
	require.NotEmpty(t, strategy.ValidateProfile(noReason))
}
