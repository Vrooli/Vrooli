package execution

import (
	"slices"
	"testing"
)

func TestOfflinePNPMInstallUsesFrozenLockAndReadOnlyStoreWithoutNetwork(t *testing.T) {
	args := offlinePNPMInstallArgs("/private/source", "sample-provider", "/service/pnpm-store", "/usr/bin/pnpm")
	for _, required := range []string{"--unshare-net", "--bind", "/private/source", "--ro-bind", "/service/pnpm-store", "/dev/shm/tg-source/scenarios/sample-provider/ui", "--offline", "--frozen-lockfile", "--package-import-method=copy"} {
		if !slices.Contains(args, required) {
			t.Errorf("offline pnpm sandbox args omit %q: %v", required, args)
		}
	}
	if slices.Contains(args, "--network") || slices.Contains(args, "--prefer-online") {
		t.Fatalf("offline pnpm sandbox enables network fallback: %v", args)
	}
	separator := slices.Index(args, "--")
	if separator < 0 || len(args)-separator < 4 || args[separator+1] != "/usr/bin/pnpm" || args[separator+2] != "install" {
		t.Fatalf("pnpm install is not a pinned sandbox command: %v", args)
	}
}
