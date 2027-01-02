// Package serviceprincipals is the CLI's service-principal command surface.
// `service-principals sync` brings scenario-authenticator's service-principal
// configuration and issued credentials in line with what every scenario
// declares it consumes (see internal/principalsync).
package serviceprincipals

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// GroupName is the manifest group name this package owns.
const GroupName = "service-principals"

// Register builds the service-principals group from the embedded manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"sync": h.sync,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("service-principals: load from manifest: %w", err)
	}
	return group, nil
}
