package lifecycle

import (
	"github.com/vrooli/vrooli/internal/scenario"
)

func lookupPhase(manifest scenario.ServiceManifest, phaseName string) (scenario.Phase, bool) {
	switch phaseName {
	case phasesSetup:
		return manifest.Lifecycle.Setup, true
	case phasesDevelop:
		return manifest.Lifecycle.Develop, true
	case "build":
		return manifest.Lifecycle.Build, true
	case "deploy":
		return manifest.Lifecycle.Deploy, true
	case "clean":
		return manifest.Lifecycle.Clean, true
	case "backup":
		return manifest.Lifecycle.Backup, true
	case "restore":
		return manifest.Lifecycle.Restore, true
	case runtimeEnvironmentProduction:
		return manifest.Lifecycle.Production, true
	case "stop":
		return manifest.Lifecycle.Stop, true
	default:
		return scenario.Phase{}, false
	}
}
