package maclogin

import (
	"testing"

	"github.com/vrooli/platform-go/desktopowner"
)

func TestPolicyResult(t *testing.T) {
	for _, tc := range []struct {
		result string
		block  desktopowner.MacLoginState
	}{
		{"allowed", 0}, {"locked", desktopowner.MacLoginLocked},
		{"change", desktopowner.MacLoginChangeRequired}, {"denied", desktopowner.MacLoginPolicyDenied},
		{"framework", 0}, {"directory", 0}, {"record", 0}, {"decision", 0}, {"", 0}, {"denied (private output)", 0},
	} {
		got := policyResult("owner", tc.result)
		if got.Restriction != tc.block || got.Name != "owner" || got.Recovery == "" {
			t.Error("wrong decision", tc.result)
		}
		if (got.Recovery == desktopowner.MacConsoleInactive.Recovery()) != (tc.result == "allowed") {
			t.Error("missing evidence accepted as permission", tc.result)
		}
	}
}
