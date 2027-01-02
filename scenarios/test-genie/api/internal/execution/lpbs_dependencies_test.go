package execution

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestOfflinePNPMInstallUsesFrozenLockAndReadOnlyStoreWithoutNetwork(t *testing.T) {
	t.Setenv("COREPACK_HOME", "/readonly/corepack")
	args := offlinePNPMInstallArgs("/private/source", "sample-provider", "/service/pnpm-store/v10", "/usr/bin/pnpm")
	for _, required := range []string{"--unshare-net", "--bind", "/private/source", "--ro-bind", "/service/pnpm-store/v10", "/dev/shm/tg-pnpm-store/v10", "/dev/shm/tg-pnpm-store/v10/projects", "COREPACK_ENABLE_NETWORK", "COREPACK_HOME", "/dev/shm/tg-source/scenarios/sample-provider/ui", "--offline", "--frozen-lockfile", "--package-import-method=copy"} {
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

func TestOfflineSharedPackagesBuildFromAdmittedSource(t *testing.T) {
	args := offlinePackageBuildArgs("/verified/source", "/service/pnpm-store/v10", "ui-selectors", []string{"node", "scripts/build.mjs"})
	index := slices.Index(args, "--")
	if index < 0 || !slices.Equal(args[index+1:], []string{"node", "scripts/build.mjs"}) {
		t.Fatalf("unexpected package build command %v", args)
	}
	for _, required := range []string{"--unshare-net", "--ro-bind", "npm_config_offline", "VROOLI_ROOT", "VROOLI_SOURCE_ROOT", "VROOLI_RCL_ARTIFACT_ROOT", sourceMount + "/.vrooli/artifacts/react-component-library", "/verified/source", sourceMount + "/packages/ui-selectors"} {
		if !slices.Contains(args, required) {
			t.Errorf("shared build omits %s", required)
		}
	}
}

func TestOfflineBuildDiagnosticsKeepRemediationAndDropPrivatePaths(t *testing.T) {
	for code, want := range map[string]string{
		"ERR_PNPM_NO_OFFLINE_TARBALL": "local cache",
		"ERR_PNPM_OUTDATED_LOCKFILE":  "matching lockfile",
		"EROFS":                       "private workspace",
	} {
		err := offlineBuildFailure(errors.New("exit status 1"), code+" https://private.invalid/source.tgz")
		if !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "private.invalid") {
			t.Errorf("%s -> %v", code, err)
		}
	}
}
