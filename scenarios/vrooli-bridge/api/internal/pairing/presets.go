package pairing

import (
	"slices"

	"github.com/vrooli/api-core/scopecatalog"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
)

type Preset string

const (
	PresetInventory Preset = nodejoin.InventoryPreset
	PresetReadOnly  Preset = "read-only"
	PresetOperate   Preset = "operate"
	PresetFull      Preset = "full-control"
)

type PermissionPreset struct {
	Name        Preset
	Description string
	Scopes      []string
	Withholds   []string
}

// JoinScopes is full control, retained for explicit full grants and the
// pre-authorized code and SSH paths. Word-based requests start at inventory.
func JoinScopes() []string { return []string{"*"} }

// PermissionPresets starts with inspection of the host and its transport.
// The broader presets also cover apps that are added later.
func PermissionPresets() []PermissionPreset {
	return []PermissionPreset{
		{Name: PresetInventory, Description: "Read Vrooli and Bridge information, including status and hardware", Scopes: nodejoin.InventoryScopes(), Withholds: []string{"app reads", "write", "destructive"}},
		{Name: PresetReadOnly, Description: "Read status and telemetry", Scopes: []string{"*:read"}, Withholds: []string{"write", "destructive"}},
		{Name: PresetOperate, Description: "Read and operate governed commands", Scopes: []string{"*:read", "*:write"}, Withholds: []string{"destructive"}},
		{Name: PresetFull, Description: "Full control, the same as on this computer", Scopes: JoinScopes()},
	}
}

// Holds says whether these scopes include everything in a level.
func Holds(scopes []string, level Preset) bool {
	for _, preset := range PermissionPresets() {
		if preset.Name == level {
			return len(preset.Scopes) != 0 && !slices.ContainsFunc(preset.Scopes, func(scope string) bool {
				if scopecatalog.IsWildcard(scope) {
					return !slices.Contains(scopes, "*") && !slices.Contains(scopes, scope)
				}
				return !scopecatalog.Resolve(scopes, scope)
			})
		}
	}
	return false
}
