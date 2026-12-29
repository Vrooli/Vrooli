//go:build !linux

package sourcebuild

import "testing"

func startIsolatedWorkspaceSandbox(t *testing.T) string {
	t.Helper()
	t.Skip("isolated workspace-sandbox harness requires Linux user namespaces and bubblewrap")
	return ""
}
