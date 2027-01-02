package pairing

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scopecatalog"
	"vrooli-bridge/internal/session"
)

func TestEveryEnforcedTransportCapabilityIsPresetReachable(t *testing.T) {
	for _, enforced := range []string{session.TransportScope} {
		reachable := false
		for _, preset := range PermissionPresets() {
			reachable = reachable || scopecatalog.Resolve(preset.Scopes, enforced)
		}
		require.Truef(t, reachable, "enforced transport capability %q is unreachable from every permission preset", enforced)
	}
}
