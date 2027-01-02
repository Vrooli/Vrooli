package workbench

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	workflow "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	workflowowner "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/workflow/validator"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type programValidationFixture struct {
	BrowserRunner
	owner workflowowner.Validator
}

func (f programValidationFixture) ValidateDefinition(ctx context.Context, def *workflow.WorkflowDefinitionV2) *basapi.WorkflowValidationResult {
	return f.owner.ValidateDefinition(ctx, def)
}

func TestAgentProgramSQLiteScopesRepairAndRestart(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "revision.db")
	f := setupStorage(t, dsn)
	f.browser = programValidationFixture{owner: workflowowner.NewDefaultValidator(&validator.Validator{})}
	a := agentPrograms{workspace: f.service}
	ctx := t.Context()
	run, id := uuid.New(), uuid.New()
	var first workflow.WorkflowDefinitionV2
	require.NoError(t, protojson.Unmarshal([]byte(`{
		"metadata":{"name":"Private trace","executionMode":"EXECUTION_MODE_MUTATING","labels":{"source":"agent-browser-trace","trace_id":"test","trace_permission":"broker-accepted"}},
		"settings":{},
		"nodes":[
			{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"{{@params/navigation_1}}"}}},
			{"id":"ready","action":{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#page","mode":"ASSERTION_MODE_VISIBLE"}}},
			{"id":"press","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#old"}}},
			{"id":"result","action":{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#done","mode":"ASSERTION_MODE_VISIBLE"}}}
		],
		"edges":[{"id":"a","source":"open","target":"ready"},{"id":"b","source":"ready","target":"press"},{"id":"c","source":"press","target":"result"}]
	}`), &first))
	require.NoError(t, a.CheckRunProgram(ctx, nil, &first))
	version, err := a.SaveRunProgram(ctx, run, id, 0, &first)
	require.NoError(t, err)
	require.Equal(t, int32(1), version)
	_, err = a.ReadRunProgram(ctx, uuid.New(), id, 1)
	require.Error(t, err)
	items, err := f.revisions(ctx, "mine", "")
	require.NoError(t, err)
	require.Empty(t, items)
	_, err = f.revision(ctx, "mine", id.String(), 1)
	require.Error(t, err)
	next := proto.Clone(&first).(*workflow.WorkflowDefinitionV2)
	next.Nodes[2].Action.GetClick().Selector = "#fixed"
	require.NoError(t, a.CheckRunProgram(ctx, &first, next))
	version, err = a.SaveRunProgram(ctx, run, id, 1, next)
	require.NoError(t, err)
	require.Equal(t, int32(2), version)
	again, err := a.SaveRunProgram(ctx, run, id, 1, next)
	require.NoError(t, err)
	require.Equal(t, version, again)
	again, err = a.SaveRunProgram(ctx, run, id, 0, &first)
	require.NoError(t, err)
	require.Equal(t, int32(1), again)
	conflict := proto.Clone(next).(*workflow.WorkflowDefinitionV2)
	conflict.Nodes[2].Action.GetClick().Selector = "#competing"
	_, err = a.SaveRunProgram(ctx, run, id, 1, conflict)
	require.Error(t, err)
	conflict.Nodes[3].Action.GetAssert().Selector = "#page"
	require.Error(t, a.CheckRunProgram(ctx, next, conflict))
	reopened := agentPrograms{workspace: setupStorage(t, dsn).service}
	for i, original := range []*workflow.WorkflowDefinitionV2{&first, next} {
		loaded, err := reopened.ReadRunProgram(ctx, run, id, int32(i+1))
		require.NoError(t, err)
		require.True(t, proto.Equal(loaded, original))
	}
}
