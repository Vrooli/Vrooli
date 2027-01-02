package maclogin

import (
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"

	"github.com/vrooli/platform-go/desktopowner"
)

// Remote Management has its own Observe and Control privileges. A launch
// marker guides setup, but cannot grant either one or establish identity.
func managementEnabled(read func(string) ([]byte, error)) bool {
	for _, filename := range []string{
		"/Library/Application Support/Apple/Remote Desktop/RemoteManagement.launchd",
		"/etc/RemoteManagement.launchd",
	} {
		data, err := read(filename)
		if err == nil && bytes.Equal(bytes.TrimSpace(data), []byte("enabled")) {
			return true
		}
	}
	return false
}

// Read only the applicable preference or the service account's own direct
// privilege. Directory groups and managed profiles can also affect access.
// This is a setup hint, never the decision to accept or deny a connection.
func managementPolicy(ctx context.Context, local string) desktopowner.MacSharingPolicy {
	const preferences = "/Library/Preferences/com.apple.RemoteManagement"
	read := func(key string) string {
		out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", preferences, key).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if read("ARD_AllLocalUsers") == "1" {
		return managementPrivileges(read("ARD_AllLocalUsersPrivs"))
	}
	if local == "absent" {
		return desktopowner.MacPolicyManagedUnassigned
	}
	return managementPrivileges(local)
}

func managementPrivileges(value string) desktopowner.MacSharingPolicy {
	const screen, observeOnly = 1 << 1, 1 << 8
	rights, err := strconv.ParseInt(value, 10, 64)
	switch {
	case err != nil || rights < -1<<31 || rights > 1<<32-1:
		return desktopowner.MacPolicyManaged
	case rights&screen == 0:
		return desktopowner.MacPolicyManagedUnassigned
	case rights&observeOnly != 0:
		return desktopowner.MacPolicyManagedObserve
	default:
		return desktopowner.MacPolicyManagedControl
	}
}
