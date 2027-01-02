package control

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/framegraph"
)

func TestLiveAgentGraphComponentsDeclareConfigFields(t *testing.T) {
	seenTypes := map[string]bool{}
	for _, component := range LiveAgentGraphComponents() {
		require.NotEmpty(t, component.Type)
		require.NotEmpty(t, component.Family)
		require.NotEmpty(t, component.Description)
		require.False(t, seenTypes[component.Type], "duplicate live component %s", component.Type)
		seenTypes[component.Type] = true
		seenFields := map[string]bool{}
		for _, field := range component.Fields {
			require.False(t, seenFields[field.Name], "%s repeats field %s", component.Type, field.Name)
			seenFields[field.Name] = true
			require.NoError(t, framegraph.ValidateFieldInfo(field, true), component.Type)
		}
	}
	byType := map[string]LiveAgentGraphComponentInfo{}
	for _, component := range LiveAgentGraphComponents() {
		byType[component.Type] = component
	}
	require.NotEmpty(t, byType[LiveGraphDetectorVisual].Fields)
	require.NotEmpty(t, byType[LiveGraphPolicyRules].Fields)
	require.NotEmpty(t, byType[LiveGraphBridgePlan].Fields)
	require.NotEmpty(t, byType[framegraph.ObserverOCR].Fields)
}
