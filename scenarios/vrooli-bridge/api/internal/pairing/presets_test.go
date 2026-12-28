package pairing

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scopecatalog"
)

func TestEachLevelCoversWhatItSaysAlsoForAppsThatComeLater(t *testing.T) {
	allowed := map[Preset][]string{
		PresetReadOnly: {"later:read"},
		PresetOperate:  {"later:read", "later:write"},
		PresetFull:     {"later:read", "later:write", "later:destructive"},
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
