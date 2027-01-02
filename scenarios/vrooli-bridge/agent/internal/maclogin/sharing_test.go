package maclogin

import (
	"os"
	"testing"

	"github.com/vrooli/platform-go/desktopowner"
)

func TestRemoteManagement(t *testing.T) {
	for _, tc := range []struct {
		current, legacy string
		enabled         bool
	}{
		{"enabled\n", "", true},
		{"", "enabled", true},
		{"", "", false},
		{"disabled", "disabled", false},
		{"is enabled?", "", false},
	} {
		got := managementEnabled(func(path string) ([]byte, error) {
			var data string
			switch path {
			case "/Library/Application Support/Apple/Remote Desktop/RemoteManagement.launchd":
				data = tc.current
			case "/etc/RemoteManagement.launchd":
				data = tc.legacy
			default:
				t.Fatalf("unexpected path %q", path)
			}
			if data == "" {
				return nil, os.ErrNotExist
			}
			return []byte(data), nil
		})
		if got != tc.enabled {
			t.Errorf("markers %q and %q gave %v", tc.current, tc.legacy, got)
		}
	}
}

func TestManagementPrivileges(t *testing.T) {
	for value, expected := range map[string]desktopowner.MacSharingPolicy{
		"-2147483646": desktopowner.MacPolicyManagedControl,
		"-2147483393": desktopowner.MacPolicyManagedControl,
		"2":           desktopowner.MacPolicyManagedControl,
		"-2147483390": desktopowner.MacPolicyManagedObserve,
		"258":         desktopowner.MacPolicyManagedObserve,
		"0":           desktopowner.MacPolicyManagedUnassigned,
		"-2147483648": desktopowner.MacPolicyManagedUnassigned,
		"16":          desktopowner.MacPolicyManagedUnassigned,
		"4294967298":  desktopowner.MacPolicyManaged,
		"":            desktopowner.MacPolicyManaged,
		"2 258":       desktopowner.MacPolicyManaged,
	} {
		if got := managementPrivileges(value); got != expected {
			t.Errorf("mask %q gave %v, expected %v", value, got, expected)
		}
	}
}
