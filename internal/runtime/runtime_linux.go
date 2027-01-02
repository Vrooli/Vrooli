//go:build linux

package runtime

import (
	"github.com/vrooli/vrooli/internal/hostreqkit"
)

func currentHost() hostreqkit.Host {
	facts := currentPlatformFacts()
	return hostreqkit.Host{
		OS:              facts.OS,
		PackageManager:  detectPackageManager(),
		SupportsSetup:   true,
		SupportsDevelop: true,
		SupportsSysctl:  facts.SupportsSysctl,
		SupportsSystemd: facts.SupportsSystemd,
	}
}

func detectPackageManager() string {
	return hostreqkit.DetectFirstAvailable(hostreqkit.LinuxHostPackageManagers())
}
