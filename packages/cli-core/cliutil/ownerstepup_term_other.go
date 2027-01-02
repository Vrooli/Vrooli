//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package cliutil

import "errors"

// isTerminalFD is false on platforms without a no-echo terminal reader, so the
// step-up refuses rather than reading a password with echo.
func isTerminalFD(int) bool { return false }

// readSecretFromTerminal refuses: without a no-echo reader the operator's
// password would be displayed, which must never happen.
func readSecretFromTerminal(int) ([]byte, error) {
	return nil, errors.New("password entry is not supported on this platform; sign in with `scenario-authenticator auth login`")
}
