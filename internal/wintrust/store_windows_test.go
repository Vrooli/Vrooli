//go:build windows

package wintrust

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVerifyStoreSandboxPackageNativeOptIn runs the production Store
// verification path against the installed CLI on a native Windows host. It is
// opt-in so ordinary builds and the release worker never start it.
func TestVerifyStoreSandboxPackageNativeOptIn(t *testing.T) {
	if strings.TrimSpace(os.Getenv("VROOLI_WINTRUST_NATIVE_TEST")) != "1" {
		t.Skip("set VROOLI_WINTRUST_NATIVE_TEST=1 on a native Windows host with the Store Windows Sandbox package installed")
	}
	ctx := context.Background()
	path := strings.TrimSpace(os.Getenv("VROOLI_WINTRUST_STORE_CLI"))
	if path == "" {
		observation, err := inspectStoreSandboxPackages(ctx, WindowsSandboxStoreIdentity)
		if err != nil {
			t.Fatalf("native Store package observation failed: %v", err)
		}
		if len(observation.Packages) != 1 {
			t.Fatalf("native Store package observation returned %d matching packages", len(observation.Packages))
		}
		path = filepath.Join(observation.Packages[0].InstalledLocation, "wsb.exe")
	}
	file, err := OpenSandboxLauncher(ctx, path)
	if err != nil {
		t.Fatalf("native Store CLI verification failed: %v", err)
	}
	defer file.Close()
	if file.Name() != path {
		t.Fatal("launcher file name changed")
	}
}
