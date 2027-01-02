package deviceTypes

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"google.golang.org/protobuf/types/known/structpb"
	_ "modernc.org/sqlite"

	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/setups"
)

type fakeManager struct{}

func (fakeManager) VerifyDeclaration(context.Context, *http.Request) (string, error) {
	return "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", nil
}
func (fakeManager) Start(context.Context, *http.Request, *structpb.Value, *domain.WorkflowEngagementGrant, string, string, string) (string, error) {
	return "0f6c2bb9-1d1c-4bb2-9bfd-6f7c1f9a3c11", nil
}
func (fakeManager) Execution(_ context.Context, _ *http.Request, id string) (*domain.WorkflowExecution, error) {
	return &domain.WorkflowExecution{Id: id, Owner: internal.WorkflowOwner, WorkflowKey: internal.WorkflowKey, Status: domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING}, nil
}
func (fakeManager) Result(context.Context, *http.Request, string) (*structpb.Value, error) {
	return nil, nil
}
func (fakeManager) Cancel(context.Context, *http.Request, string, string) error { return nil }

func authorized(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
	}
	return req.WithContext(identity.WithPrincipal(req.Context(), principal))
}

func TestDeviceTypesModuleCreatesListsAndStopsSetupTasks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(internal.Schema())
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(internal.New(db, fakeManager{})).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/device-types/setup", nil))
	require.Equal(t, http.StatusForbidden, response.Code)

	body := `{"name":"Pixel speaker","maker":"Divoom","model":"MiniToo","transports":["Bluetooth"],"goals":["Play audio"],"unknown_feature":"ignored","grants":{"investigation":true,"draft_tools":true,"network_read":true,"physical_policy":"ask","sign_in_handoff":true,"max_minutes":30,"max_turns":20}}`
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/device-types/setup", body))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var created struct {
		Task internal.Task `json:"task"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	require.Equal(t, "running", created.Task.Status)
	require.NotEmpty(t, created.Task.ID)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/device-types/setup", ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), created.Task.ID)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/device-types/setup/"+created.Task.ID, ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"status":"running"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodDelete, "/api/v1/device-types/setup/"+created.Task.ID, ""))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"cancelled"`)

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/device-types/setup", `{"name":"","maker":""}`))
	require.Equal(t, http.StatusBadRequest, response.Code)
}
