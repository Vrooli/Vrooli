package framegraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseActionCanonicalizesFramePolicyActions(t *testing.T) {
	click, err := ParseAction(map[string]any{"action": "click", "x": 400.0, "y": 300.0})
	require.NoError(t, err)
	require.Equal(t, "click", click.Kind)
	require.Equal(t, 400.0, click.X)
	require.Equal(t, 300.0, click.Y)

	key, err := ParseAction(map[string]any{"action": "key", "key": "down"})
	require.NoError(t, err)
	require.Equal(t, "ArrowDown", key.Key)

	text, err := ParseAction(map[string]any{"action": "text", "text": " hello ", "focus": []any{400.0, 300.0}})
	require.NoError(t, err)
	require.Equal(t, " hello ", text.Text)
	require.NotNil(t, text.Focus)
	require.Equal(t, 400.0, text.Focus.X)

	wait, err := ParseAction(map[string]any{"action": "wait", "found": false, "reason": "not_found"})
	require.NoError(t, err)
	require.Equal(t, "wait", wait.Kind)
	require.False(t, wait.Found)
	require.Equal(t, "not_found", wait.Reason)

	for _, invalid := range []map[string]any{
		{"action": "click", "x": 900.0, "y": 300.0},
		{"action": "key"},
		{"action": "text", "text": " "},
		{"action": "swipe"},
	} {
		_, err := ParseAction(invalid)
		require.Error(t, err)
	}
}

func TestComponentsDeclareCoherentConfigFields(t *testing.T) {
	for _, component := range Components() {
		require.NotEmpty(t, component.Type)
		require.NotEmpty(t, component.Family)
		require.NotEmpty(t, component.Description)
		seen := map[string]bool{}
		for _, field := range component.Fields {
			require.False(t, seen[field.Name], "%s repeats field %s", component.Type, field.Name)
			seen[field.Name] = true
			require.NoError(t, ValidateFieldInfo(field, true), component.Type)
		}
	}
}
