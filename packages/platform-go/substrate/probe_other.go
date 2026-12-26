//go:build !linux && !windows

package substrate

import (
	"os/exec"
	"runtime"
	"strings"
)

func appendPlatform(observations []Observation) []Observation {
	if runtime.GOOS != "darwin" {
		return observations
	}
	// The macOS toolchain host is inevitable; Hypervisor.framework is a fact
	// the kernel reports, so it is probed rather than assumed.
	observations = append(observations, Observation{string(MacOSHost), "macOS toolchain host", true})
	output, err := exec.Command("sysctl", "-n", "kern.hv_support").Output()
	present := err == nil && strings.TrimSpace(string(output)) == "1"
	return append(observations, Observation{string(MacOSHVF), "macOS Hypervisor.framework guest", present})
}
