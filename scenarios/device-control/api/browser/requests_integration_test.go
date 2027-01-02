package browser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/localhttp"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	flows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	writer "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/executions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/sessionprofilemocks"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/recovery"
	sessionprofile "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"google.golang.org/protobuf/proto"
)

// The browser and a synthetic blank profile store are doubles. Real Connect clients, separate authenticated
// owner connections, workflow version snapshots and SQLite admit the run.
type countedExecutor func(context.Context, executor.Request) error

func (f countedExecutor) Execute(ctx context.Context, req executor.Request) error { return f(ctx, req) }

type executionOwner struct {
	sampleArchive
	namespace  string
	mux        *http.ServeMux
	transport  http.RoundTripper
	workflows  apiconnect.WorkflowsServiceClient
	executions apiconnect.ExecutionsServiceClient
	profiles   *sessionprofile.Service
	service    *workflow.WorkflowService
	stop       func()
}

func serveExecutionOwner(t *testing.T, home string, run executor.Executor) executionOwner {
	t.Helper()
	return serveWorkflowOwner(t, home, workflow.WorkflowServiceOptions{Executor: run})
}

func serveWorkflowOwner(t *testing.T, home string, options workflow.WorkflowServiceOptions) executionOwner {
	t.Helper()
	f := openArchive(t, home)
	log := logrus.New()
	log.SetOutput(io.Discard)
	profiles := sessionprofile.NewService(sessionprofilemocks.NewMockRepository(), log)
	options.RecordingsRoot = writer.NewStaticRoot(f.root)
	options.MaxConcurrentExecutions = 24
	options.SessionProfileService = profiles
	if options.EngineFactory != nil {
		options.ArtifactRecorder = writer.NewFileWriter(f.store, nil, log, options.RecordingsRoot)
	}
	service := workflow.NewWorkflowServiceWithDeps(f.store, nil, log, options)
	index := database.Bind(f.pool, log)
	mux := http.NewServeMux()
	w := workflows.Module(workflows.Deps{Logger: log, Catalog: service, Executor: service, Validator: workflows.NewDefaultValidator(nil), Requests: index})
	e := executions.Module(executions.Deps{Logger: log, Executor: service, Requests: index})
	mux.Handle(w.Path, w.Handler)
	mux.Handle(e.Path, e.Handler)

	namespace := "dc-private-" + uuid.NewString()
	listener, err := localhttp.Listen(namespace)
	if errors.Is(err, localhttp.ErrUnsupported) {
		t.Skip(err)
	}
	require.NoError(t, err)
	server := &http.Server{Handler: mux}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(server, listener) }()
	client := &http.Client{Transport: localhttp.NewTransport(namespace, false), Timeout: 5 * time.Second}
	stop := sync.OnceFunc(func() {
		client.CloseIdleConnections()
		require.NoError(t, server.Close())
		require.ErrorIs(t, <-done, http.ErrServerClosed)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, service.Shutdown(ctx))
	})
	t.Cleanup(stop)
	return executionOwner{
		sampleArchive: f, namespace: namespace, mux: mux, transport: client.Transport, profiles: profiles, service: service,
		workflows:  apiconnect.NewWorkflowsServiceClient(client, localhttp.BaseURL),
		executions: apiconnect.NewExecutionsServiceClient(client, localhttp.BaseURL), stop: stop,
	}
}

func (f executionOwner) seedWorkflow(t *testing.T) (string, string) {
	t.Helper()
	ctx := t.Context()
	project := &database.ProjectIndex{ID: uuid.New(), Name: "Restricted workflow", FolderPath: t.TempDir()}
	require.NoError(t, f.store.CreateProject(ctx, project))
	flow := &flows.WorkflowDefinitionV2{Nodes: []*flows.WorkflowNodeV2{{Id: "navigate", Action: &actions.ActionDefinition{
		Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: "https://fixture.invalid"}},
	}}}}
	saved, err := f.service.CreateWorkflow(ctx, &api.CreateWorkflowRequest{ProjectId: project.ID.String(), Name: "Read draft", FlowDefinition: flow})
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Workflow.Version)
	profile, err := f.profiles.CreateProfile("Synthetic blank profile")
	require.NoError(t, err)
	return saved.Workflow.Id, string(profile.ID)
}

const privateMarker = "synthetic-private-action-401"

func executionDispatch(id, profile, key string) *connect.Request[api.ExecuteWorkflowRequest] {
	data := &execution.ExecutionParameters{InitialParams: map[string]*common.JsonValue{
		"ACTION_ID": {Kind: &common.JsonValue_StringValue{StringValue: privateMarker}},
		"REVISION":  {Kind: &common.JsonValue_StringValue{StringValue: "1"}},
	}}
	if profile != "" {
		data.SessionProfileId = &profile
	}
	req := connect.NewRequest(&api.ExecuteWorkflowRequest{WorkflowId: id, WorkflowVersion: proto.Int32(1), Parameters: data})
	req.Header().Set("Idempotency-Key", key)
	return req
}
func executionLookup(key string) *connect.Request[api.GetExecutionRequest] {
	req := connect.NewRequest(&api.GetExecutionRequest{})
	req.Header().Set("Idempotency-Key", key)
	return req
}

type loseOwnerReply struct{ http.RoundTripper }

func (transport loseOwnerReply) RoundTrip(req *http.Request) (*http.Response, error) {
	r, err := transport.RoundTripper.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, r.Body)
	_ = r.Body.Close()
	return nil, errors.New("simulated reply loss after acceptance")
}

func TestKeyedExecutionLostResponseAndRestart(t *testing.T) {
	ctx := t.Context()
	home := syntheticArchiveHome(t)
	var calls atomic.Int32
	run := countedExecutor(func(ctx context.Context, req executor.Request) error {
		calls.Add(1)
		expected := config.DefaultArtifactSettingsForProfile(config.ProfileNone)
		if !req.EphemeralInputs || !req.DisableCheckpoints || req.ReuseMode != engine.ReuseModeFresh ||
			req.SaveStorageStateCallback != nil || req.InitialParams["ACTION_ID"] != privateMarker ||
			req.ArtifactConfig == nil || !reflect.DeepEqual(*req.ArtifactConfig, expected) {
			t.Error("private input, evidence or profile isolation lost")
		}
		return errors.New("simulated failure after submit with " + privateMarker)
	})
	f := serveExecutionOwner(t, home, run)
	id, profile := f.seedWorkflow(t)
	key := "channel-manager/" + uuid.NewString()
	_, err := f.executions.GetExecution(ctx, executionLookup(key))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "%v", err)
	var missing *connect.Error
	require.ErrorAs(t, err, &missing)
	require.Equal(t, "unverified", missing.Meta().Get("X-Vrooli-Browser-Effect"))
	lost := apiconnect.NewWorkflowsServiceClient(&http.Client{Transport: loseOwnerReply{f.transport}}, localhttp.BaseURL)
	_, err = lost.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.ErrorContains(t, err, "simulated reply loss")
	original, err := f.executions.GetExecution(ctx, executionLookup(key))
	require.NoError(t, err)
	require.Equal(t, "unverified", original.Header().Get("X-Vrooli-Browser-Effect"))
	executionID := original.Msg.GetExecution().GetExecutionId()
	require.NotEmpty(t, executionID)
	require.Equal(t, id, original.Msg.GetExecution().GetWorkflowId())
	require.EqualValues(t, 1, original.Msg.GetExecution().GetWorkflowVersion())
	require.NotContains(t, original.Msg.String(), privateMarker)
	require.Eventually(t, func() bool {
		read, err := f.executions.GetExecution(ctx, executionLookup(key))
		return err == nil && read.Msg.Execution.GetStatus() == base.ExecutionStatus_EXECUTION_STATUS_FAILED
	}, 5*time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, calls.Load())
	f.stop()
	require.NoError(t, f.pool.Close())
	data, err := os.ReadFile(filepath.Join(f.root, executionID, "execution.proto.json"))
	require.NoError(t, err)
	require.NotContains(t, string(data), privateMarker)
	require.NotContains(t, string(data), profile)
	require.NotContains(t, string(data), key)

	g := serveExecutionOwner(t, home, run)
	read, err := g.executions.GetExecution(ctx, executionLookup(key))
	require.NoError(t, err)
	require.Equal(t, executionID, read.Msg.GetExecution().GetExecutionId())
	require.NotContains(t, read.Msg.String(), privateMarker)
	durable, err := g.store.GetExecution(ctx, uuid.MustParse(executionID))
	require.NoError(t, err)
	require.NotContains(t, durable.ErrorMessage, privateMarker)
	replay, err := g.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.NoError(t, err)
	require.Equal(t, "true", replay.Header().Get("Idempotency-Replayed"))
	require.Equal(t, executionID, replay.Msg.ExecutionId)
	require.Equal(t, base.ExecutionStatus_EXECUTION_STATUS_FAILED, replay.Msg.Status)
	for _, changed := range []func(*api.ExecuteWorkflowRequest){
		func(r *api.ExecuteWorkflowRequest) { r.WorkflowVersion = proto.Int32(2) },
		func(r *api.ExecuteWorkflowRequest) { r.WorkflowId = uuid.NewString() },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.SessionProfileId = proto.String(uuid.NewString()) },
		func(r *api.ExecuteWorkflowRequest) { delete(r.Parameters.InitialParams, "REVISION") },
	} {
		request := executionDispatch(id, profile, key)
		changed(request.Msg)
		_, err = g.workflows.ExecuteWorkflow(ctx, request)
		require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err), "%v", err)
	}
	require.NoError(t, g.store.DeleteExecution(ctx, uuid.MustParse(executionID)))
	_, err = g.executions.GetExecution(ctx, executionLookup(key))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	_, err = g.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.EqualValues(t, 1, calls.Load())
}

func TestKeyedExecutionRejectsForeignTransportAndUnsafeInputs(t *testing.T) {
	ctx := t.Context()
	owner := serveExecutionOwner(t, syntheticArchiveHome(t), countedExecutor(func(context.Context, executor.Request) error {
		t.Error("invalid admission started a worker")
		return nil
	}))
	id, profile := owner.seedWorkflow(t)
	key := "private/" + uuid.NewString()
	untrusted := httptest.NewServer(owner.mux)
	defer untrusted.Close()
	for baseURL, client := range map[string]*http.Client{
		untrusted.URL:     untrusted.Client(),
		localhttp.BaseURL: {Transport: localhttp.NewScenarioBrowserTransport(owner.namespace)},
	} {
		dispatch := executionDispatch(id, profile, key)
		dispatch.Header().Set("X-Surface-Client", "studio")
		_, err := apiconnect.NewWorkflowsServiceClient(client, baseURL).ExecuteWorkflow(ctx, dispatch)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)
		_, err = apiconnect.NewExecutionsServiceClient(client, baseURL).GetExecution(ctx, executionLookup(key))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "%v", err)
		client.CloseIdleConnections()
	}
	for _, invalid := range []string{"", "internal spaces", strings.Repeat("a", 193), "δ"} {
		_, err := owner.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, invalid))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%q: %v", invalid, err)
	}
	// The local transport strips identity tokens on the owner hop. Reject
	// the browser grant even when its accompanying identity is absent.
	foreign := executionDispatch(id, profile, key)
	lookup := executionLookup(key)
	for _, headers := range []http.Header{foreign.Header(), lookup.Header()} {
		headers.Set("X-Agent-Identity-Token", "synthetic")
		headers.Set("X-Vrooli-Browser-Grant-Receipt", "synthetic")
	}
	_, err := owner.workflows.ExecuteWorkflow(ctx, foreign)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = owner.executions.GetExecution(ctx, lookup)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	dual := executionLookup(key)
	dual.Msg.ExecutionId = uuid.NewString()
	_, err = owner.executions.GetExecution(ctx, dual)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	for _, unsafe := range []func(*api.ExecuteWorkflowRequest){
		func(r *api.ExecuteWorkflowRequest) { r.WorkflowVersion = nil },
		func(r *api.ExecuteWorkflowRequest) { r.WaitForCompletion = true },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.SaveSessionProfileId = &profile },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.SessionProfileId = proto.String("") },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.Variables = map[string]string{"mutable": "x"} },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.StartUrl = proto.String("https://invalid.example") },
		func(r *api.ExecuteWorkflowRequest) { r.Parameters.RestoreTabs = proto.Bool(true) },
	} {
		request := executionDispatch(id, profile, key)
		unsafe(request.Msg)
		_, err := owner.workflows.ExecuteWorkflow(ctx, request)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%v", err)
	}
	_, err = owner.workflows.ExecuteWorkflow(ctx, executionDispatch(id, uuid.NewString(), key))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Pinning a parent revision alone does not freeze the child it resolves.
	child, err := owner.store.GetWorkflow(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	def := &flows.WorkflowDefinitionV2{Nodes: []*flows.WorkflowNodeV2{{Id: "child", Action: &actions.ActionDefinition{
		Type:   actions.ActionType_ACTION_TYPE_SUBFLOW,
		Params: &actions.ActionDefinition_Subflow{Subflow: &actions.SubflowParams{Target: &actions.SubflowParams_WorkflowId{WorkflowId: id}}},
	}}}}
	parent, err := owner.service.CreateWorkflow(ctx, &api.CreateWorkflowRequest{
		ProjectId: child.ProjectID.String(), Name: "Parent with mutable child", FlowDefinition: def,
	})
	require.NoError(t, err)
	_, err = owner.workflows.ExecuteWorkflow(ctx, executionDispatch(parent.Workflow.Id, profile, key))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = owner.executions.GetExecution(ctx, executionLookup(key))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestKeyedExecutionRoutedAdmission(t *testing.T) {
	home := syntheticArchiveHome(t)
	f := openArchive(t, home)
	ctx := t.Context()
	require.NoError(t, f.pool.InstallTestPool(ctx, filepath.Join(home, "test.db"), "lease", 0))
	shadow := coredb.WithTestMode(ctx)
	index := database.Bind(f.pool, logrus.New())
	key := database.ExecutionKey{Owner: strings.Repeat("a", 64), OperationDigest: strings.Repeat("b", 64)}
	flow := &database.WorkflowIndex{ID: uuid.New(), Name: "Lease workflow", FolderPath: "/read"}
	require.NoError(t, f.store.CreateWorkflow(shadow, flow))
	run := &database.ExecutionIndex{ID: uuid.New(), WorkflowID: flow.ID, Status: database.ExecutionStatusPending, StartedAt: time.Now(), Request: &database.ExecutionRequest{ExecutionKey: key, RequestDigest: strings.Repeat("c", 64)}}
	require.NoError(t, f.store.CreateExecution(shadow, run))
	binding, err := index.LookupExecutionRequest(shadow, key)
	require.NoError(t, err)
	require.Equal(t, run.ID, binding.ExecutionID)
	_, err = index.LookupExecutionRequest(ctx, key)
	require.ErrorIs(t, err, database.ErrNotFound)
	_, err = f.store.GetExecution(ctx, run.ID)
	require.ErrorIs(t, err, database.ErrNotFound)
}

func TestKeyedExecutionConcurrentOwnerAndStopAfterSubmit(t *testing.T) {
	ctx := t.Context()
	var actions atomic.Int32
	submitted := make(chan struct{}, 12)
	owner := serveExecutionOwner(t, syntheticArchiveHome(t), countedExecutor(func(ctx context.Context, _ executor.Request) error {
		actions.Add(1)
		submitted <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}))
	id, profile := owner.seedWorkflow(t)
	key := "owner/" + uuid.NewString()
	type reply struct {
		id  string
		err error
	}
	results := make(chan reply, 12)
	start := make(chan struct{})
	for range cap(results) {
		go func() {
			<-start
			accepted, err := owner.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
			if err != nil {
				results <- reply{err: err}
				return
			}
			results <- reply{id: accepted.Msg.ExecutionId}
		}()
	}
	close(start)
	var original string
	for range cap(results) {
		got := <-results
		require.NoError(t, got.err)
		if original == "" {
			original = got.id
		}
		require.Equal(t, original, got.id)
	}
	select {
	case <-submitted:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not reach simulated submission")
	}
	_, err := owner.executions.StopExecution(ctx, connect.NewRequest(&api.StopExecutionRequest{ExecutionId: original}))
	require.NoError(t, err)
	observation, err := owner.executions.GetExecution(ctx, executionLookup(key))
	require.NoError(t, err)
	require.Equal(t, "unverified", observation.Header().Get("X-Vrooli-Browser-Effect"))
	require.Equal(t, base.ExecutionStatus_EXECUTION_STATUS_CANCELLED, observation.Msg.GetExecution().GetStatus())
	replay, err := owner.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.NoError(t, err)
	require.Equal(t, original, replay.Msg.ExecutionId)
	require.Equal(t, base.ExecutionStatus_EXECUTION_STATUS_CANCELLED, replay.Msg.Status)
	owner.stop()
	require.EqualValues(t, 1, actions.Load())
	var indexes, claims int
	require.NoError(t, owner.pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM executions").Scan(&indexes))
	require.NoError(t, owner.pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM workflow_execution_requests").Scan(&claims))
	require.Equal(t, 1, indexes)
	require.Equal(t, 1, claims)
	paths, err := filepath.Glob(filepath.Join(owner.root, "*", "execution.proto.json"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
}

// The browser finished but the owner lost its terminal write. The restart
// reconciler may report interruption, never send this action a second time.
func TestKeyedExecutionMissingTerminalReceipt(t *testing.T) {
	ctx := t.Context()
	home := syntheticArchiveHome(t)
	var count atomic.Int32
	submitted := make(chan struct{}, 2)
	run := countedExecutor(func(context.Context, executor.Request) error {
		count.Add(1)
		submitted <- struct{}{}
		return nil
	})
	f := serveExecutionOwner(t, home, run)
	id, profile := f.seedWorkflow(t)
	key := "private/" + uuid.NewString()
	_, err := f.pool.ExecContext(ctx, `CREATE TRIGGER fail_terminal BEFORE UPDATE OF status ON executions
		WHEN NEW.status IN ('completed', 'failed', 'cancelled')
		BEGIN SELECT RAISE(ABORT,'lost terminal receipt'); END`)
	require.NoError(t, err)
	accepted, err := f.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.NoError(t, err)
	select {
	case <-submitted:
	case <-time.After(5 * time.Second):
		t.Fatal("browser did not reach simulated submission")
	}
	f.stop()
	row, err := f.store.GetExecution(ctx, uuid.MustParse(accepted.Msg.ExecutionId))
	require.NoError(t, err)
	require.Equal(t, database.ExecutionStatusRunning, row.Status)
	_, err = f.pool.ExecContext(ctx, "DROP TRIGGER fail_terminal")
	require.NoError(t, err)
	require.NoError(t, f.pool.Close())

	g := serveExecutionOwner(t, home, run)
	before, err := g.executions.GetExecution(ctx, executionLookup(key))
	require.NoError(t, err)
	require.Equal(t, accepted.Msg.ExecutionId, before.Msg.Execution.GetExecutionId())
	require.Equal(t, "unverified", before.Header().Get("X-Vrooli-Browser-Effect"))
	_, err = g.executions.StopExecution(ctx, connect.NewRequest(&api.StopExecutionRequest{ExecutionId: accepted.Msg.ExecutionId}))
	require.Error(t, err, "a process without the original runner must not acknowledge its stop")
	report, err := recovery.NewService(g.store, logrus.New(), g.root).RecoverInterruptedExecutions(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, report.Recovered)
	replay, err := g.workflows.ExecuteWorkflow(ctx, executionDispatch(id, profile, key))
	require.NoError(t, err)
	require.Equal(t, accepted.Msg.ExecutionId, replay.Msg.ExecutionId)
	require.Equal(t, "unverified", replay.Header().Get("X-Vrooli-Browser-Effect"))
	require.Equal(t, base.ExecutionStatus_EXECUTION_STATUS_FAILED, replay.Msg.Status)
	require.EqualValues(t, 1, count.Load())
}
