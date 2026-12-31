//go:build e2e

package main

import "testing"

func TestEditorRecoveryBrowser(t *testing.T) {
	runManualBrowser(t, "editor_recovery.py", nil)
}
