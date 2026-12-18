package control

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Every onboarding rung carries a machine-actionable action_id from the known
// vocabulary, so a UI can render a targeted fix without matching on prose. A
// new rung without a vocabulary entry fails here.
func TestEveryOnboardingRungNamesAMachineActionableStep(t *testing.T) {
	known := map[string]bool{
		ActionInstallAndroidSDK:       true,
		ActionConnectUSB:              true,
		ActionEnableUSBDebugging:      true,
		ActionEnableWirelessDebugging: true,
		ActionProvisionUnlock:         true,
		ActionJoinLANMulticast:        true,
		ActionDiscoverTV:              true,
		ActionPairAndroidTVRemote:     true,
		ActionSavePairingCertificate:  true,
		ActionBootIOSSimulator:        true,
		ActionAttachIPhone:            true,
		ActionChooseDeviceKind:        true,
	}
	for _, kind := range []string{"android", "google-tv", "ios-simulator", "ios", "unsupported-kind"} {
		rungs := (&Service{}).Onboarding(kind)
		require.NotEmpty(t, rungs, kind)
		for _, rung := range rungs {
			label := kind + "/" + rung["id"]
			require.NotEmpty(t, rung["action_id"], label)
			require.True(t, known[rung["action_id"]], "%s action_id=%q is not in the vocabulary", label, rung["action_id"])
		}
	}
}
