package browser

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	flows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/integration"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/sidecar"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
	"google.golang.org/protobuf/proto"
)

// The test owns an isolated supervised sidecar and browser. A running scenario,
// existing profile or live session must never be the target of this exercise.
func supervisedTestBrowser(t *testing.T) engine.Factory {
	t.Helper()
	integration.SkipShort(t, "managed browser recovery exercise")
	if integration.RequireEnv(t, "VROOLI_DEVICE_CONTROL_BROWSER_LIVE", "launch an isolated Playwright sidecar") != "1" {
		t.Skip("set VROOLI_DEVICE_CONTROL_BROWSER_LIVE=1 to launch an isolated managed browser")
	}
	dir, err := filepath.Abs("../../playwright-driver")
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(dir, "dist/server.js"))
	t.Setenv(driver.PlaywrightDriverEnv, "")
	t.Setenv(driver.PlaywrightDriverAdminSecretEnv, "")
	t.Setenv("BROWSER_EXECUTABLE_PATH", "")
	t.Setenv("PLAYWRIGHT_DRIVER_DIR", dir)
	t.Setenv("PLAYWRIGHT_DRIVER_SCRIPT", "dist/server.js")
	sink := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(sink.Close)
	t.Setenv("API_PORT", strconv.Itoa(sink.Listener.Addr().(*net.TCPAddr).Port))
	var listeners []net.Listener
	for _, name := range []string{"PLAYWRIGHT_DRIVER_PORT", "PLAYWRIGHT_DRIVER_METRICS_PORT"} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		listeners = append(listeners, listener)
		t.Setenv(name, strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
	}
	for _, listener := range listeners {
		require.NoError(t, listener.Close())
	}
	log := logrus.New()
	log.SetOutput(io.Discard)
	client, err := driver.NewClient(driver.WithLogger(log))
	require.NoError(t, err)
	deps, err := sidecar.BuildDependencies(client, websocket.NewHub(log), log, "", nil)
	require.NoError(t, err)
	require.True(t, deps.IsEnabled())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		require.NoError(t, deps.Stop(ctx))
	})
	require.NoError(t, deps.Start(ctx))
	broker := session.NewManagerWithClient(client, session.WithLogger(log))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		broker.CloseAll(ctx)
	})
	factory, err := engine.DefaultFactoryWithSessionManager(log, broker)
	require.NoError(t, err)
	return factory
}

// The destination lies in opposite directions. Device Control must never
// promote either a successful browser step or a failure to delivery proof.
func TestKeyedExecutionManagedBrowser(t *testing.T) {
	engines := supervisedTestBrowser(t)
	for _, tc := range []struct {
		name    string
		objects int
		status  base.ExecutionStatus
	}{
		{"workflow_failed_after_write", 1, base.ExecutionStatus_EXECUTION_STATUS_FAILED},
		{"workflow_completed_without_write", 0, base.ExecutionStatus_EXECUTION_STATUS_COMPLETED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			home := syntheticArchiveHome(t)
			var submits atomic.Int32
			// One file per request, deliberately no de-duplication downstream.
			objects := t.TempDir()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /draft", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `<!doctype html><form method="post" action="/save"><input id="ref" name="ref"><button id="save" name="action" value="save">Save</button></form>`)
			})
			mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
				if r.FormValue("action") != "save" || r.FormValue("ref") != privateMarker {
					http.Error(w, "missing action or wrong reference", 400)
					return
				}
				number := submits.Add(1)
				if tc.objects > 0 {
					if err := os.WriteFile(filepath.Join(objects, strconv.Itoa(int(number))), []byte("draft"), 0600); err != nil {
						t.Error(err)
					}
					fmt.Fprint(w, `<!doctype html><p>Confirmation unavailable</p>`)
				} else {
					fmt.Fprint(w, `<!doctype html><p id="saved">Saved</p>`)
				}
			})
			destination := httptest.NewServer(mux)
			t.Cleanup(destination.Close)
			opts := workflow.WorkflowServiceOptions{EngineFactory: engines}
			owner := serveWorkflowOwner(t, home, opts)
			project := &database.ProjectIndex{ID: uuid.New(), Name: "Local destination", FolderPath: t.TempDir()}
			require.NoError(t, owner.store.CreateProject(ctx, project))
			flow := &flows.WorkflowDefinitionV2{
				Nodes: []*flows.WorkflowNodeV2{
					{Id: "open", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: destination.URL + "/draft"}}}},
					{Id: "enter", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_INPUT, Params: &actions.ActionDefinition_Input{Input: &actions.InputParams{Selector: "#ref", Value: "${@params/ACTION_ID}"}}}},
					{Id: "save", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_CLICK, Params: &actions.ActionDefinition_Click{Click: &actions.ClickParams{Selector: "#save"}}}},
					{Id: "read", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_ASSERT, Params: &actions.ActionDefinition_Assert{Assert: &actions.AssertParams{Mode: base.AssertionMode_ASSERTION_MODE_VISIBLE, Selector: "#saved", TimeoutMs: proto.Int32(2500)}}}},
				},
				Edges: []*flows.WorkflowEdgeV2{{Id: "first", Source: "open", Target: "enter"}, {Id: "fill", Source: "enter", Target: "save"}, {Id: "last", Source: "save", Target: "read"}},
			}
			created, err := owner.service.CreateWorkflow(ctx, &api.CreateWorkflowRequest{ProjectId: project.ID.String(), Name: "Save local draft", FlowDefinition: flow})
			require.NoError(t, err)
			id := created.Workflow.Id
			key := "draft/" + uuid.NewString()
			lost := apiconnect.NewWorkflowsServiceClient(&http.Client{Transport: loseOwnerReply{owner.transport}, Timeout: 10 * time.Second}, localhttp.BaseURL)
			_, err = lost.ExecuteWorkflow(ctx, executionDispatch(id, "", key))
			require.ErrorContains(t, err, "simulated reply loss")
			var original string
			var last base.ExecutionStatus
			require.Eventually(t, func() bool {
				read, err := owner.executions.GetExecution(ctx, executionLookup(key))
				if err != nil {
					return false
				}
				original = read.Msg.GetExecution().GetExecutionId()
				last = read.Msg.GetExecution().GetStatus()
				return last == base.ExecutionStatus_EXECUTION_STATUS_FAILED || last == base.ExecutionStatus_EXECUTION_STATUS_COMPLETED
			}, 50*time.Second, 50*time.Millisecond)
			require.NotEmpty(t, original)
			require.Equal(t, tc.status, last)
			owner.stop()
			require.NoError(t, owner.pool.Close())
			recovered := serveWorkflowOwner(t, home, opts)
			read, err := recovered.executions.GetExecution(ctx, executionLookup(key))
			require.NoError(t, err)
			require.Equal(t, "unverified", read.Header().Get("X-Vrooli-Browser-Effect"))
			require.Equal(t, original, read.Msg.GetExecution().GetExecutionId())
			replay, err := recovered.workflows.ExecuteWorkflow(ctx, executionDispatch(id, "", key))
			require.NoError(t, err)
			require.Equal(t, "true", replay.Header().Get("Idempotency-Replayed"))
			require.Equal(t, original, replay.Msg.GetExecutionId())
			recovered.stop()
			// Scan the real receipt, timeline, step artifacts and SQLite files.
			// The test application must receive the initial parameter, the
			// generic browser execution archive must not store its value.
			require.NoError(t, filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				raw, err := os.ReadFile(path)
				if err == nil && (bytes.Contains(raw, []byte(privateMarker)) || bytes.Contains(raw, []byte(key))) {
					return fmt.Errorf("unredacted operation data in %s", filepath.Base(path))
				}
				return err
			}))
			actual, err := os.ReadDir(objects)
			require.NoError(t, err)
			require.EqualValues(t, 1, submits.Load())
			require.Len(t, actual, tc.objects)
			t.Logf("lost reply, owner reopened, same execution, status %s, submissions %d, destination objects %d, effect unverified", last, submits.Load(), len(actual))
		})
	}
}
