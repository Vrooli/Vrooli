package assistance

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	agentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	browserconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	telemetry "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
)

type taskStore struct {
	agentconnect.UnimplementedAgentManagerServiceHandler
	saved     *domain.Task
	recovered string
}

func (s *taskStore) CreateTask(_ context.Context, r *connect.Request[agent.CreateTaskRequest]) (*connect.Response[agent.CreateTaskResponse], error) {
	if s.saved == nil {
		s.saved = r.Msg.Task
	}
	return nil, errors.New("lost response")
}

func (s *taskStore) GetTask(_ context.Context, r *connect.Request[agent.GetTaskRequest]) (*connect.Response[agent.GetTaskResponse], error) {
	s.recovered = r.Msg.TaskId
	return connect.NewResponse(&agent.GetTaskResponse{Task: s.saved}), nil
}

func TestTaskRetryRejectsDifferentContent(t *testing.T) {
	store := &taskStore{}
	_, handler := agentconnect.NewAgentManagerServiceHandler(store)
	server := httptest.NewServer(handler)
	defer server.Close()
	svc := service{tasks: agentconnect.NewAgentManagerServiceClient(server.Client(), server.URL)}
	in := taskRequest{Kind: "reply", Post: "We are open", Comment: "When?"}
	id, err := svc.task(t.Context(), in)
	require.Empty(t, err)
	require.Equal(t, map[string]string{"id": store.recovered}, id)
	require.Equal(t, "scenarios/channel-manager", store.saved.ScopePath)
	require.Contains(t, store.saved.Description, "When?")
	again, err := svc.task(t.Context(), in)
	require.Empty(t, err)
	require.Equal(t, id, again)
	in.Comment = "Where?"
	_, err = svc.task(t.Context(), in)
	require.NotEmpty(t, err)
}

func TestAuthorityBeforePeerAccess(t *testing.T) {
	r := mux.NewRouter()
	service{}.mount(r)
	admin := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator})
	for _, entry := range []struct {
		ctx  context.Context
		want int
	}{
		{t.Context(), 403}, {database.WithTestMode(admin), 403}, {admin, 400},
	} {
		for _, path := range []string{taskPath, readingPath} {
			req := httptest.NewRequestWithContext(entry.ctx, http.MethodPost, path, strings.NewReader(`{"run":true}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, entry.want, w.Code)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
}

type executionStore struct {
	browserconnect.UnimplementedExecutionsServiceHandler
	run *timeline.ExecutionTimeline
}

func (e executionStore) GetExecutionTimeline(context.Context, *connect.Request[browser.GetExecutionTimelineRequest]) (*connect.Response[timeline.ExecutionTimeline], error) {
	return connect.NewResponse(e.run), nil
}

func TestReadingRequiresExactSuccessfulRunAndBoundedPublicFields(t *testing.T) {
	req := readingRequest{ID: "b0a169c7-9771-4042-aac8-71fe75b154b7", Receipt: "https://social.example/post/2"}
	data := &common.JsonValue_StringValue{StringValue: `channel_manager_v1:{"views":0,"comments":[{"name":"Reader","text":"Where?","url":"https://social.example/reply/3"}]}`}
	preview := &common.JsonValue{Kind: &common.JsonValue_ObjectValue{ObjectValue: &common.JsonObject{Fields: map[string]*common.JsonValue{
		"result":  {Kind: data},
		"session": {Kind: &common.JsonValue_StringValue{StringValue: "must stay private"}},
	}}}}
	entry := &timeline.TimelineEntry{Telemetry: &telemetry.ActionTelemetry{Url: req.Receipt}, Aggregates: &timeline.TimelineEntryAggregates{Status: base.StepStatus_STEP_STATUS_COMPLETED, ExtractedDataPreview: preview}}
	run := &timeline.ExecutionTimeline{ExecutionId: req.ID, Status: base.ExecutionStatus_EXECUTION_STATUS_COMPLETED, Entries: []*timeline.TimelineEntry{entry}}
	_, handler := browserconnect.NewExecutionsServiceHandler(executionStore{run: run})
	server := httptest.NewServer(handler)
	defer server.Close()
	svc := service{runs: browserconnect.NewExecutionsServiceClient(server.Client(), server.URL)}
	result, err := svc.reading(t.Context(), req)
	require.Empty(t, err)
	require.Equal(t, reading{Views: proto.Int64(0), Comments: []comment{{Name: "Reader", Text: "Where?", URL: "https://social.example/reply/3"}}}, result)
	for _, mutate := range []func(){
		func() { run.Entries = append(run.Entries, entry) },
		func() { run.Entries = run.Entries[:1]; run.Status = base.ExecutionStatus_EXECUTION_STATUS_RUNNING },
		func() { run.Status = base.ExecutionStatus_EXECUTION_STATUS_COMPLETED; run.ExecutionId = "wrong" },
		func() { run.ExecutionId = req.ID; entry.Telemetry.Url = req.Receipt + "/different" },
		func() {
			entry.Telemetry.Url = req.Receipt
			entry.Aggregates.Status = base.StepStatus_STEP_STATUS_FAILED
		},
		func() {
			entry.Aggregates.Status = base.StepStatus_STEP_STATUS_COMPLETED
			data.StringValue = `channel_manager_v1:{"views":-1}`
		},
		func() { data.StringValue = `channel_manager_v1:{"views":1,"token":"private"}` },
		func() {
			data.StringValue = `channel_manager_v1:{"comments":[{"name":"Someone","text":"Hello","url":"https://user:password@social.example/3"}]}`
		},
	} {
		mutate()
		result, err = svc.reading(t.Context(), req)
		require.NotEmpty(t, err)
		require.Nil(t, result)
	}
}
