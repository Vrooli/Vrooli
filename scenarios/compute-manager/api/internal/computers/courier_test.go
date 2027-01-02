package computers

import (
	"context"
	"testing"
)

// Bridge sends System Monitor finished while a rented computer joins, so what
// is left is to start it. Whether it can is a fact about this computer, the one
// rented and the Bridge that runs now.
func TestSystemMonitorGoesOnlyWhereItCanRun(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	sends := true
	courier := Sent{Installer: &installer{}, OS: "linux", Arch: "amd64", Sends: func(context.Context) bool { return sends }}
	for name, tc := range map[string]struct {
		os, arch string
		sends    bool
		can      bool
	}{
		"like this computer":   {"linux", "amd64", true, true},
		"another processor":    {"linux", "arm64", true, false},
		"another system":       {"darwin", "amd64", true, false},
		"Bridge cannot say so": {"linux", "amd64", false, false},
	} {
		sends = tc.sends
		can, why := courier.Suits(t.Context(), tc.os, tc.arch)
		if can != tc.can || !can && why == "" {
			t.Errorf("%s: %v %q", name, can, why)
		}
	}
	at := Sent{Installer: &installer{}, OS: "windows", Arch: "amd64", Sends: func(context.Context) bool { return true }}
	if can, _ := at.Suits(t.Context(), "linux", "amd64"); can {
		t.Error("a package made on Windows is for Windows")
	}
}
