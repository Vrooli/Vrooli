// Package access is the CLI's access-domain command surface. `access audit`,
// `access history` and `access status` only read; `access repair` closes what
// is open to everyone; `access restore` and `access declare-public` can open an
// address, so the API takes them from a person only. The /public switch itself
// lives on `config public-exposure`.
package access

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// GroupName is the manifest group name this package owns.
const GroupName = "access"

// Register builds the access subcommand group from the embedded manifest and
// wires Connect-RPC bindings to handlers in handlers.go, audit.go and repair.go.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]cliapp.PrimitiveHandler{
		"AccessService.RepairAccess":     cliapp.ProtoMutation(h.repairCall, h.repairReport),
		"AccessService.RestoreAccess":    cliapp.ProtoMutation(h.restoreCall, h.restoreReport),
		"AccessService.DeclarePublic":    cliapp.ProtoMutation(h.declareCall, h.declareReport),
		"AccessService.GetAccessHistory": cliapp.ProtoList(h.historyCall, h.historyReport),
		"AccessService.AuditAccess":      cliapp.ProtoList(h.auditCall, h.auditReport),
		"ConfigService.GetAccessStatus":  cliapp.ProtoList(h.statusCall, h.statusReport),
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("access: load from manifest: %w", err)
	}
	return group, nil
}
