package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/events"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"google.golang.org/protobuf/proto"
)

type managedCaller struct{}

func (managedCaller) BrowserCallerID(ctx context.Context) (string, error) {
	if !agentaccess.HasBrowserAgentCredentials(ctx) {
		return "", errors.New("runner lost delegated identity")
	}
	return "run:fixture", nil
}
func (managedCaller) AuthorizeOpen(_ context.Context, r sessionpermission.OpenRequest) error {
	if r.InitialURL != "https://fixture.invalid" || r.CallerID != "run:fixture" || r.ProfileID != "managed-default" || r.Backend != sessionpermission.BackendManaged {
		return errors.New("wrong managed browser admission")
	}
	return nil
}

func TestDelegatedExecutionUsesManagedBrowser(t *testing.T) {
	for _, mode := range []string{"saved", "adhoc"} {
		t.Run(mode, func(t *testing.T) {
			var ran, closed, metered atomic.Int32
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/health":
					_, _ = w.Write([]byte(`{"status":"ok"}`))
				case "/session/start":
					var req driver.CreateSessionRequest
					if json.NewDecoder(r.Body).Decode(&req) != nil || req.Options.ReuseMode != "fresh" || req.Options.PermissionProfile == nil || req.Options.PermissionProfile.MaxBytes != 256<<20 {
						t.Error("workflow opened a non-metered session")
					}
					_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "fixture", LeaseID: "lease", ActivePageID: "page-1"})
				case "/session/fixture/status":
					metered.Add(1)
					_, _ = w.Write([]byte(`{"transfer_bytes":32,"transfer_errors":0}`))
				case "/session/fixture/run":
					ran.Add(1)
					drivertest.Reply(w, r, &contracts.ProtoStepOutcome{Success: true, FinalUrl: proto.String("https://fixture.invalid")})
				case "/session/fixture/close":
					closed.Add(1)
					_, _ = w.Write([]byte(`{"success":true}`))
				default:
					t.Errorf("unexpected driver call %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer backend.Close()
			client, err := driver.NewClientWithURL(backend.URL)
			require.NoError(t, err)
			eng, err := engine.NewPlaywrightEngineWithSessionManager(session.NewManagerWithClient(client), nil)
			require.NoError(t, err)
			svc, repo, _ := newCompletionFixture(t, mode, executor.NewSimpleExecutor(nil).Execute)
			svc.engineFactory = engine.NewStaticFactory(eng)
			svc.artifactRecorder = executionwriter.NewFileWriter(nil, storage.NewMemoryStorage(), nil, svc.recordings)
			svc.eventSinkFactory = func() events.Sink { return events.NewMemorySink(config.Load().Events) }
			ctx := agentaccess.WithBrowserAgentCredentials(t.Context(), "run-token", "run-grant")
			profile := sessionpermission.Profile{ID: "managed-default", ProfileID: "managed-default", ProfileMode: "fresh", View: true, Control: true, Approval: sessionpermission.ApprovalNone, Effect: sessionpermission.EffectAct, URLAllow: []string{"http://*/*", "https://*/*"}, MaxActions: 1000, MaxDuration: 60 * time.Minute, MaxBytes: 256 << 20}
			policy, err := sessionpermission.New(profile, nil)
			require.NoError(t, err)
			policy.SetByteBudgetVerifier(agentaccess.DriverTransferBudget{Client: client})
			opts := &ExecuteOptions{ManagedSession: &sessionpermission.ManagedSession{
				Profile: profile, Authorizer: policy, Caller: managedCaller{}, OpenAuthorizer: managedCaller{},
				Open: sessionpermission.OpenRequest{Backend: sessionpermission.BackendManaged, InitialURL: "https://fixture.invalid"},
			}}
			saved, err := svc.GetWorkflowAPI(ctx, &basapi.GetWorkflowRequest{WorkflowId: repo.workflow.ID.String()})
			require.NoError(t, err)
			if mode == "saved" {
				req := &basapi.ExecuteWorkflowRequest{WorkflowId: repo.workflow.ID.String(), WaitForCompletion: true}
				opts.ReviewedWorkflow = proto.Clone(saved.Workflow).(*basapi.WorkflowSummary)
				opts.ReviewedWorkflow.ProjectId = uuid.NewString()
				_, err = svc.ExecuteWorkflowAPIWithOptions(ctx, req, opts)
				require.ErrorContains(t, err, "workflow changed")
				opts.ReviewedWorkflow = saved.Workflow
				result, err := svc.ExecuteWorkflowAPIWithOptions(ctx, req, opts)
				require.NoError(t, err)
				require.Equal(t, basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, result.GetStatus(), result.GetError())
			} else {
				req := &basexecution.ExecuteAdhocRequest{ProjectId: proto.String(repo.project.ID.String()), FlowDefinition: saved.Workflow.FlowDefinition, WaitForCompletion: true}
				result, err := svc.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
				require.NoError(t, err)
				require.Equal(t, basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, result.GetStatus(), result.GetError())
				require.Equal(t, &repo.project.ID, repo.index.AdhocProjectID)
			}
			require.EqualValues(t, 1, metered.Load())
			require.EqualValues(t, 1, ran.Load())
			require.EqualValues(t, 1, closed.Load())
		})
	}
}
