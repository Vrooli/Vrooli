package pairing

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scopecatalog"
)

func TestEachLevelCoversWhatItSaysAlsoForAppsThatComeLater(t *testing.T) {
	allowed := map[Preset][]string{
		PresetInventory: nil,
		PresetReadOnly:  {"later:read"},
		PresetOperate:   {"later:read", "later:write"},
		PresetFull:      {"later:read", "later:write", "later:destructive"},
	}
	presets := PermissionPresets()
	require.Len(t, presets, len(allowed))
	for _, preset := range presets {
		var got []string
		for _, scope := range allowed[PresetFull] {
			if scopecatalog.Resolve(preset.Scopes, scope) {
				got = append(got, scope)
			}
		}
		require.Equal(t, allowed[preset.Name], got, preset.Name)
	}
}

func TestInventoryIsLimitedToHostAndBridgeReads(t *testing.T) {
	preset := PermissionPresets()[0]
	require.Equal(t, PresetInventory, preset.Name)
	require.ElementsMatch(t, []string{"vrooli:read", "vrooli-bridge:read"}, preset.Scopes)
	require.True(t, Holds(preset.Scopes, PresetInventory))
	require.True(t, Holds([]string{"*:read"}, PresetInventory))
	require.False(t, Holds([]string{"vrooli:read"}, PresetInventory))
	require.False(t, Holds(preset.Scopes, PresetReadOnly))
}

func TestHolds(t *testing.T) {
	for _, c := range []struct {
		scopes                []string
		look, operate, anyWay bool
	}{
		{nil, false, false, false},
		{[]string{"demo:read", "demo:write"}, false, false, false},
		{[]string{"*:read"}, true, false, false},
		{[]string{"*:write", "*:read"}, true, true, false},
		{JoinScopes(), true, true, true},
	} {
		require.Equal(t, []bool{c.look, c.operate, c.anyWay}, []bool{Holds(c.scopes, PresetReadOnly), Holds(c.scopes, PresetOperate), Holds(c.scopes, PresetFull)}, c.scopes)
	}
	require.False(t, Holds([]string{"*:read"}, "unknown"))
}
