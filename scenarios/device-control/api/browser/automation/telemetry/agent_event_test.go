package telemetry

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/surfaceactivity"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

func TestAgentEventSuppressesPrivateInput(t *testing.T) {
	sensitive := true
	params := &actions.InputParams{Selector: "#unpublished", Value: "private value", IsSensitive: &sensitive}
	act := &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: params}}
	result := contracts.StepOutcome{Success: true, ClickPosition: &contracts.Point{X: 1, Y: 4}}
	event, ok := AgentEvent(act, result)
	require.False(t, ok)
	require.Zero(t, event)
	sensitive = false
	event, ok = AgentEvent(act, result)
	require.True(t, ok)
	require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Typing}, event)
}

func TestAgentEventOnlyAnimatesCredibleGeometry(t *testing.T) {
	act := &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK}
	result := contracts.StepOutcome{
		ElementBoundingBox: &contracts.BoundingBox{X: 20, Y: 40, Width: 25, Height: 14},
		ClickPosition:      &contracts.Point{X: 40.75, Y: 41.5},
	}
	_, ok := AgentEvent(act, result)
	require.False(t, ok, "unconfirmed action")
	result.Success = true
	check := func(at *surfaceactivity.Point) {
		t.Helper()
		event, ok := AgentEvent(act, result)
		require.True(t, ok && event.Valid())
		require.Equal(t, surfaceactivity.Event{Kind: surfaceactivity.Click, At: at}, event)
	}
	check(&surfaceactivity.Point{X: 40, Y: 41})
	for _, x := range []float64{-0.5, math.Inf(1), math.NaN(), 65536} {
		result.ClickPosition.X = x
		check(nil)
	}
	result.ClickPosition = nil
	check(&surfaceactivity.Point{X: 32, Y: 47})
	result.SelectorMatchCount = 2
	check(nil)
	result.SelectorMatchCount = 1
	result.ElementBoundingBox.Width = 0
	check(nil)
}

func TestContactIntentComesFromViewer(t *testing.T) {
	request := map[string]string{"observe_contact": "true", "authorization_receipt": "approved"}
	for _, tc := range []struct{ watch, click, want bool }{{true, true, true}, {true, false, false}, {false, true, false}} {
		in := contracts.CompiledInstruction{Metadata: request}
		if tc.click {
			in.Action = &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "button"}}}
		}
		ObserveContact(&in, tc.watch)
		require.Equal(t, tc.want, in.Metadata["observe_contact"] == "true")
		require.Equal(t, "approved", in.Metadata["authorization_receipt"])
		require.Equal(t, "true", request["observe_contact"])
	}
}
