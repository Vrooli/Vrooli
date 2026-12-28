package hosttools_test

import (
	"path/filepath"
	"slices"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
)

// The package builds these paths by hand, for the helper binaries that have no
// contract to read. They must stay the contract's own.
func TestHandBuiltPathsAgreeWithTheContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, key := range []string{hosttools.EnvToolDir, hosttools.EnvComponentDir, "ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		t.Setenv(key, "")
	}
	root, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hosttools.ComponentRoot(), filepath.Join(root, "device-control", "components"); got != want {
		t.Fatalf("component root = %q, want %q", got, want)
	}
	roots := hosttools.ToolRoots()
	for _, want := range []string{filepath.Join(root, "resources", "android-sdk", "platform-tools"), bin} {
		if !slices.Contains(roots, want) {
			t.Fatalf("tool roots %v lack %q", roots, want)
		}
	}
}
