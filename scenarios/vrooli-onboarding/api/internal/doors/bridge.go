package doors

import (
	"cmp"
	"os"
	"strings"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"
)

// Bridge gives onboarding the same owner-session fallback used by
// other local apps such as System Monitor. Without the provider, an enrolled
// desktop has no Authorization header for the Bridge call, and every other
// computer looks as if it were not there.
func Bridge() nodereach.Config {
	return nodereach.Config{
		Token:         cmp.Or(strings.TrimSpace(os.Getenv("VROOLI_BRIDGE_API_TOKEN")), strings.TrimSpace(os.Getenv("VROOLI_API_TOKEN"))),
		TokenProvider: operatorsession.LocalOwnerTokenProvider(),
	}
}
