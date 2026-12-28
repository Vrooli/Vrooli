package pairing

import "slices"

type Preset string

const (
	PresetReadOnly Preset = "read-only"
	PresetOperate  Preset = "operate"
	PresetFull     Preset = "full-control"
)

type PermissionPreset struct {
	Name        Preset
	Description string
	Scopes      []string
	Withholds   []string
}

// JoinScopes is what a computer gets when it joins and nobody chose less. Joining
// is the one yes: the first computer runs the others.
func JoinScopes() []string { return []string{"*"} }

// PermissionPresets are the levels a person chooses from. They name effects and
// not single commands, so an app that comes later is covered as well.
func PermissionPresets() []PermissionPreset {
	return []PermissionPreset{
		{Name: PresetReadOnly, Description: "Read status and telemetry", Scopes: []string{"*:read"}, Withholds: []string{"write", "destructive"}},
		{Name: PresetOperate, Description: "Read and operate governed commands", Scopes: []string{"*:read", "*:write"}, Withholds: []string{"destructive"}},
		{Name: PresetFull, Description: "Full control, the same as on this computer", Scopes: JoinScopes()},
	}
}

// Holds says whether these scopes include everything in a level.
func Holds(scopes []string, level Preset) bool {
	if slices.Contains(scopes, "*") {
		return true
	}
	for _, preset := range PermissionPresets() {
		if preset.Name == level {
			return !slices.ContainsFunc(preset.Scopes, func(scope string) bool { return !slices.Contains(scopes, scope) })
		}
	}
	return false
}
