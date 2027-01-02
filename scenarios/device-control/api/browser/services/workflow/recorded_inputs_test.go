package workflow

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	e "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	w "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"google.golang.org/protobuf/proto"
)

func recordedField(value string) *w.WorkflowNodeV2 {
	return &w.WorkflowNodeV2{Action: &a.ActionDefinition{Type: a.ActionType_ACTION_TYPE_INPUT, Params: &a.ActionDefinition_Input{Input: &a.InputParams{Selector: "#memo", Value: value, ClearFirst: proto.Bool(true)}}}}
}

func TestRecordedInputNamesAreSingleUseAndNonPersonal(t *testing.T) {
	for _, value := range []string{"{{value_3}}", "{{password}}", "{{api_key}}", "{{value_0}}", "{{value_2}} trailing", "private text"} {
		flow := &w.WorkflowDefinitionV2{Nodes: []*w.WorkflowNodeV2{recordedField("{{value_3}}"), recordedField(value)}}
		actions.MarkRecordedInputs(flow)
		_, err := actions.RecordedInputs(flow)
		require.ErrorIs(t, err, actions.ErrRecordedInputs)
		require.NotContains(t, err.Error(), value)
	}
	flow := &w.WorkflowDefinitionV2{Nodes: []*w.WorkflowNodeV2{recordedField("{{value_3}}"), recordedField(""), recordedField("{{value_8}}")}}
	actions.MarkRecordedInputs(flow)
	keys, err := actions.RecordedInputs(flow)
	require.NoError(t, err)
	require.Equal(t, []string{"value_3", "value_8"}, keys)
	flow.Nodes[0].Action.GetInput().Selector = "#password"
	_, err = actions.RecordedInputs(flow)
	require.ErrorIs(t, err, actions.ErrRecordedInputs)
	flow.Nodes[0].Action.GetInput().Selector = "#memo"
	flow.Nodes[0].Action.GetInput().IsSensitive = proto.Bool(true)
	_, err = actions.RecordedInputs(flow)
	require.ErrorIs(t, err, actions.ErrRecordedInputs)
}

func TestRecordedInputReplayRequiresFreshTypedValues(t *testing.T) {
	flow := &w.WorkflowDefinitionV2{Nodes: []*w.WorkflowNodeV2{recordedField("{{value_3}}")}}
	value := func(v string) *c.JsonValue { return &c.JsonValue{Kind: &c.JsonValue_StringValue{StringValue: v}} }
	p := &e.ExecutionParameters{InitialStore: map[string]*c.JsonValue{"value_3": value("9007199254740993")}}
	original := proto.CloneOf(p)
	ordinary := &ExecuteOptions{}
	params, opts, err := recordingPlayback(flow, p, ordinary)
	require.NoError(t, err)
	require.Same(t, p, params)
	require.Same(t, ordinary, opts)

	actions.MarkRecordedInputs(flow)
	params, opts, err = recordingPlayback(flow, p, ordinary)
	require.NoError(t, err)
	require.True(t, opts.EphemeralInputs)
	require.False(t, ordinary.EphemeralInputs)
	require.Equal(t, config.ProfileNone, params.ArtifactConfig.GetProfile())
	require.Empty(t, admissionParameters(params, opts).InitialStore)
	require.Equal(t, "9007199254740993", params.InitialStore["value_3"].GetStringValue())
	require.True(t, proto.Equal(original, p))

	zero := proto.CloneOf(p)
	zero.InitialStore["value_3"] = value("")
	_, _, err = recordingPlayback(flow, zero, nil)
	require.NoError(t, err, "an explicitly reviewed clear is distinct from a missing string")
	for name, edit := range map[string]func(*e.ExecutionParameters){
		"missing": func(p *e.ExecutionParameters) { p.InitialStore = nil },
		"unknown": func(p *e.ExecutionParameters) { p.InitialStore["other"] = value("not requested") },
		"nested": func(p *e.ExecutionParameters) {
			p.InitialStore["value_3"] = &c.JsonValue{Kind: &c.JsonValue_ObjectValue{ObjectValue: &c.JsonObject{}}}
		},
		"long":        func(p *e.ExecutionParameters) { p.InitialStore["value_3"] = value(strings.Repeat("x", 4097)) },
		"nil":         func(p *e.ExecutionParameters) { p.InitialStore["value_3"] = nil },
		"shadow":      func(p *e.ExecutionParameters) { p.Variables = map[string]string{"value_3": "not requested"} },
		"env":         func(p *e.ExecutionParameters) { p.Env = map[string]*c.JsonValue{"value_3": value("not requested")} },
		"profile":     func(p *e.ExecutionParameters) { p.SessionProfileId = proto.String(uuid.NewString()) },
		"save":        func(p *e.ExecutionParameters) { p.SaveSessionProfileId = proto.String(uuid.NewString()) },
		"destination": func(p *e.ExecutionParameters) { p.StartUrl = proto.String("https://other.invalid/") },
	} {
		t.Run(name, func(t *testing.T) {
			bad := proto.CloneOf(p)
			edit(bad)
			_, _, err := recordingPlayback(flow, bad, nil)
			require.ErrorIs(t, err, actions.ErrRecordedInputs)
		})
	}
	for _, o := range []*ExecuteOptions{{ResumeAfterStep: new(int)}, {ResumedFromID: &uuid.Nil}} {
		_, _, err := recordingPlayback(flow, p, o)
		require.ErrorIs(t, err, ErrExecutionNotResumable)
	}
	for _, o := range []*ExecuteOptions{{EnableFrameStreaming: true}, {RequiresVideo: true}, {RequiresHAR: true}, {RequiresAccessibility: true}, {RequiresTrace: true}, {RequiresPerfTrace: true}} {
		_, _, err := recordingPlayback(flow, p, o)
		require.ErrorIs(t, err, actions.ErrRecordedInputs)
	}
}
