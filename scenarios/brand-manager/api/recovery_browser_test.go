//go:build e2e

package main

import "testing"

func TestWorkspaceRecoveryBrowser(t *testing.T) {
	runManualBrowser(t, "recovery.py", nil)
}
