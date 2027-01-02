package registry

import (
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

func TestPrivateADBHomeStaysInTheRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	got := androidADBConfig(environment.MapReader{}).ADBUserHome
	if want := filepath.Join(home, ".vrooli", "device-control", "adb"); got != want {
		t.Fatalf("adb home = %q, want %q", got, want)
	}
}
