package cliutil

import (
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
)

// DiscoveryHint applies to public research only. Connected providers have
// their own authorization and error contracts.
const DiscoveryHint = "Keep the original source and date limits. For permitted public sources, check this harness's authorized browser tools or run prompt-manager skill read browser-agent-access. Respect access denials and retry windows. Record the final URL, visible passage and retrieval time separately."

func ResearchError(op string, err error) error {
	wrapped := cliapp.WrapAPIError(op, err, nil)
	if connect.CodeOf(err) == connect.CodeUnavailable {
		return fmt.Errorf("%w. %s", wrapped, DiscoveryHint)
	}
	return wrapped
}
