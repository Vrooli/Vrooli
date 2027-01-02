//go:build e2e

package main

import "testing"

// Run the same real approval and installation, losing the link request.
func TestReleaseRecoveryBrowser(t *testing.T) {
	t.Setenv("BRAND_INTERRUPT_LINK", "1")
	t.Setenv("BRAND_VIDEO_DIR", "")
	runManualBrowser(t, "delivery.py", nil)
}
