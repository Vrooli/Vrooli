package nodejoin

import (
	"slices"

	"github.com/vrooli/api-core/scopecatalog"
)

// InventoryPreset names the Bridge permission for inspecting a computer before
// choosing any workloads. It excludes reads from unrelated apps.
const InventoryPreset = "inventory"

// InventoryScopes is the root CLI read permission and its Bridge transport.
// It covers other governed reads in those namespaces, not just host inventory.
func InventoryScopes() []string {
	host := scopecatalog.ProjectManifestIdentity + ":" + string(scopecatalog.EffectRead)
	transport, ok := scopecatalog.TransportScope(host)
	if !ok {
		return nil
	}
	return []string{host, transport}
}

// IsInventory checks the actual grant, including unexpected extra permissions.
// A wildcard can authorize inventory without being safe to offer as inventory.
func IsInventory(scopes []string) bool {
	want := InventoryScopes()
	return len(want) != 0 && len(scopes) == len(want) && !slices.ContainsFunc(want, func(scope string) bool {
		return !slices.Contains(scopes, scope)
	})
}
