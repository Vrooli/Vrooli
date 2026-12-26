//go:build windows

package runtime

import (
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func currentHost() hostreqkit.Host {
	facts := currentPlatformFacts()
	return hostreqkit.Host{
		OS:              facts.OS,
		PackageManager:  detectWindowsPackageManager(),
		SupportsSetup:   true,
		SupportsDevelop: true,
		SupportsSysctl:  facts.SupportsSysctl,
		SupportsSystemd: facts.SupportsSystemd,
		Notes:           []string{"Windows uses native process, lock, and Task Scheduler S4U service lifecycle backends; host-tool availability remains capability-driven."},
	}
}

func detectWindowsPackageManager() string {
	return hostreqkit.DetectFirstAvailable(hostreqkit.WindowsHostPackageManagers())
}
