package setups

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"
	_ "modernc.org/sqlite"

	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type fakeManager struct {
	started   int
	input     *structpb.Value
	status    domain.WorkflowExecutionStatus
	output    *structpb.Value
	cancelled bool
}

func (f *fakeManager) VerifyDeclaration(context.Context, *http.Request) (string, error) {
	return "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", nil
}

func (f *fakeManager) Start(_ context.Context, _ *http.Request, input *structpb.Value, _ *domain.WorkflowEngagementGrant, _, _, _ string) (string, error) {
	f.started++
	f.input = input
	f.status = domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING
	return "0f6c2bb9-1d1c-4bb2-9bfd-6f7c1f9a3c11", nil
}

func (f *fakeManager) Execution(_ context.Context, _ *http.Request, executionID string) (*domain.WorkflowExecution, error) {
	return &domain.WorkflowExecution{Id: executionID, Owner: WorkflowOwner, WorkflowKey: WorkflowKey, Status: f.status}, nil
}

func (f *fakeManager) Result(context.Context, *http.Request, string) (*structpb.Value, error) {
	return f.output, nil
}

func (f *fakeManager) Cancel(context.Context, *http.Request, string, string) error {
	f.cancelled = true
	f.status = domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED
	return nil
}

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func validRequest() Request {
	return Request{Name: "Pixel speaker", Maker: "Divoom", Model: "MiniToo", Transports: []string{"Bluetooth"},
		Goals: []string{"Play audio", "Send pixel art"}, Notes: "also animations",
		Grants: Grants{Investigation: true, DraftTools: true, NetworkRead: true, PhysicalPolicy: "ask", SignInHandoff: true, MaxMinutes: 30, MaxTurns: 20}}
}

func TestValidateAcceptsReviewedGrantAndRejectsBadLimits(t *testing.T) {
	require.Empty(t, Validate(validRequest()))
	bad := validRequest()
	bad.Name = ""
	bad.Grants.PhysicalPolicy = "anything"
	bad.Grants.MaxMinutes = 0
	bad.Grants.MaxTurns = 100
	bad.Grants.Investigation = false
	require.Len(t, Validate(bad), 5)
}

func TestCreateRefreshReadyAndCancel(t *testing.T) {
	db := testDB(t)
	manager := &fakeManager{}
	service := New(db, manager)
	request := httptest.NewRequest("POST", "/api/v1/device-types/setup", nil)

	task, err := service.Create(t.Context(), "owner", request, validRequest())
	require.NoError(t, err)
	require.Equal(t, "running", task.Status)
	require.NotEmpty(t, task.ExecutionID)
	require.Equal(t, 1, manager.started)
	input := manager.input.GetStructValue().GetFields()
	require.Contains(t, input["device_description"].GetStringValue(), "Divoom")
	require.Equal(t, "ask", input["grants"].GetStructValue().GetFields()["physical_policy"].GetStringValue())

	// Running task refreshes to running.
	got, err := service.Get(t.Context(), "owner", request, task.ID)
	require.NoError(t, err)
	require.Equal(t, "running", got.Status)

	// A terminal succeeded execution exposes the verified pack result.
	output, err := structpb.NewValue(map[string]any{"result": map[string]any{
		"pack_id": "divoom-pixel", "status": "verified", "capabilities": []any{"device.power"},
		"fixtures_replayed": 2, "remaining_unknowns": []any{"battery"}, "note": "ready to review",
	}})
	require.NoError(t, err)
	manager.status = domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED
	manager.output = output
	got, err = service.Get(t.Context(), "owner", request, task.ID)
	require.NoError(t, err)
	require.Equal(t, "ready", got.Status)
	require.NotNil(t, got.Result)
	require.Equal(t, "divoom-pixel", got.Result.PackID)
	require.Equal(t, 2, got.Result.FixturesReplayed)
	require.Len(t, got.Phases, 5)
	for _, phase := range got.Phases {
		require.Equal(t, "done", phase.Status)
	}

	// A second task can be cancelled and Agent Manager receives the cancel.
	manager.status = domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING
	second, err := service.Create(t.Context(), "owner", request, validRequest())
	require.NoError(t, err)
	require.NoError(t, service.Cancel(t.Context(), "owner", request, second.ID))
	require.True(t, manager.cancelled)
	got, err = service.Get(t.Context(), "owner", request, second.ID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", got.Status)

	tasks, err := service.List(t.Context(), "owner")
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	_, err = service.Get(t.Context(), "other-owner", request, task.ID)
	require.ErrorIs(t, err, ErrNotFound)
}
