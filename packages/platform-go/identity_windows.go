//go:build windows

package platform

import (
	"context"
	"fmt"
	"strings"
)

// Windows elevation through UAC keeps the invoking user's SID; there is no
// privileged-to-unprivileged identity split like sudo. Running directly is
// therefore running in the invoking operator's session. This lets setup's
// credential setup/doctor commands and other identity-scoped operations use
// the same seam on every supported platform instead of failing closed only on
// Windows.
func runAsInvokingUserInSession(ctx context.Context, name string, args []string, options IdentityCommandOptions) error {
	return runWindowsOperatorCommand(ctx, name, args, nil, options)
}

func runAsInvokingUserInSessionWithInput(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	return runWindowsOperatorCommand(ctx, name, args, input, options)
}

func runWindowsOperatorCommand(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("platform: identity command is empty")
	}
	return executeIdentityCommand(ctx, name, args, input, options)
}
