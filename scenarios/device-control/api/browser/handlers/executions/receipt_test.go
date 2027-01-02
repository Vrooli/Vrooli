package executions

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

type receiptCatalog struct {
	database.Repository
	record database.ExecutionIndex
	reads  atomic.Int32
}

func (r *receiptCatalog) GetExecution(_ context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if id != r.record.ID {
		return nil, database.ErrNotFound
	}
	r.reads.Add(1)
	return &r.record, nil
}

func (r *receiptCatalog) ListExecutions(context.Context, database.ExecutionQuery) ([]*database.ExecutionIndex, int, error) {
	return []*database.ExecutionIndex{&r.record}, 1, nil
}

func TestExecutionWireReadsHistoricalReceiptWithoutReturningInputs(t *testing.T) {
	root := t.TempDir()
	id, workflow := uuid.New(), uuid.New()
	now := time.Now().UTC()
	index := &receiptCatalog{record: database.ExecutionIndex{ID: id, WorkflowID: workflow, Status: database.ExecutionStatusCompleted, CompletedAt: &now}}
	const marker = "fixture-owner-only"
	path := filepath.Join(root, id.String(), "execution.proto.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	old := []byte(`{"execution_id":"` + id.String() + `","workflow_id":"` + workflow.String() + `","workflow_version":7,"error":"fixture-owner-only","result":{"error":"fixture-owner-only","final_url":"fixture-owner-only"},
		"parameters":{"variables":{"login":"fixture-owner-only"},"browser_profile":{"extra_headers":{"Cookie":"fixture-owner-only"}},
		"initial_store":{"k":{"string_value":"fixture-owner-only"}},"artifact_config":{"collect_screenshots":false}}}`)
	require.NoError(t, os.WriteFile(path, old, 0600))
	service := workflowservice.NewWorkflowServiceWithDeps(index, nil, logrus.New(), workflowservice.WorkflowServiceOptions{
		RecordingsRoot: executionwriter.NewStaticRoot(root),
	})
	client, stop := newTestService(t, service, nil)
	defer stop()
	get, err := client.GetExecution(t.Context(), connect.NewRequest(&basapi.GetExecutionRequest{ExecutionId: id.String()}))
	require.NoError(t, err)
	list, err := client.ListExecutions(t.Context(), connect.NewRequest(&basapi.ListExecutionsRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Executions, 1)
	wait, err := client.WaitForExecution(t.Context(), connect.NewRequest(&basapi.WaitForExecutionRequest{ExecutionId: id.String(), TimeoutMs: 1000}))
	require.NoError(t, err)
	for _, run := range []*basexecution.Execution{get.Msg.Execution, list.Msg.Executions[0], wait.Msg.Execution} {
		require.Equal(t, id.String(), run.GetExecutionId())
		require.EqualValues(t, 7, run.GetWorkflowVersion())
		require.NotNil(t, run.GetParameters().GetArtifactConfig().CollectScreenshots)
		require.False(t, run.GetParameters().GetArtifactConfig().GetCollectScreenshots())
		require.NotContains(t, run.String(), marker)
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, old, raw)
	require.EqualValues(t, 2, index.reads.Load(), "one index lookup per terminal get and wait, none for a populated list")
}
