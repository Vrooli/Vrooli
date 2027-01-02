package computers

import (
	"testing"

	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
)

// Bridge ends a join that was asked to install nothing further as "paired".
func TestAPairedComputerHasJoined(t *testing.T) {
	got := joinProgress(&onboardv1.OnboardingOp{State: onboardv1.OnboardingState_ONBOARDING_STATE_PAIRED, NodeId: "node"})
	if got.State != progressDone || got.NodeID != "node" {
		t.Fatalf("%+v", got)
	}
}
