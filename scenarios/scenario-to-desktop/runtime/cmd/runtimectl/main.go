// Command runtimectl controls a supervisor at an explicit endpoint.
package main

import (
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/internal/controlcli"
	"os"
)

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "scenario-to-desktop"}) {
		return
	}
	controlcli.RunStandalone(os.Args[1:])
}
