package workbench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/workflows"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

// Keep the generated clients, request codec and full HTTP method routing.
// No network connection, live scenario or external provider participates.
type inMemoryOwner struct{ handler http.Handler }

func (c inMemoryOwner) Do(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	c.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

type suiteFixture struct {
	rpc.UnimplementedDurableValidationRunServiceHandler
	t                     *testing.T
	request               *validation.StartValidationRunRequest
	mode                  string
	waitStarted           chan struct{}
	starts, waits, aborts int
}

func (f *suiteFixture) requestRun() *validation.ValidationRun {
	return &validation.ValidationRun{RunId: "owner-1", Scenario: f.request.Scenario, Path: f.request.Path, IdempotencyKey: f.request.IdempotencyKey,
		State: validation.ValidationRunState_VALIDATION_RUN_STATE_RUNNING, BrowserCaseSelector: f.request.BrowserCaseSelector}
}

func (f *suiteFixture) StartSelectedValidationRun(_ context.Context, req *connect.Request[validation.StartValidationRunRequest]) (*connect.Response[validation.StartValidationRunResponse], error) {
	f.request = req.Msg
	f.starts++
	run := f.requestRun()
	if f.mode == "wrong-source" {
		run.BrowserCaseSelector.ObserverDigest = "unrecognized"
	}
	return connect.NewResponse(&validation.StartValidationRunResponse{Run: run}), nil
}

func (f *suiteFixture) WaitValidationRun(ctx context.Context, req *connect.Request[validation.WaitValidationRunRequest]) (*connect.Response[validation.WaitValidationRunResponse], error) {
	f.waits++
	require.Equal(f.t, "owner-1", req.Msg.RunId)
	if f.waitStarted != nil {
		close(f.waitStarted)
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeCanceled, ctx.Err())
	}
	if f.mode == "timeout" {
		return nil, connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	}
	run := f.requestRun()
	run.State = validation.ValidationRunState_VALIDATION_RUN_STATE_SUCCEEDED
	run.TerminalResult = &validation.ValidateScenarioResponse{Scenario: "fixture", Status: validation.ValidationStatus_VALIDATION_STATUS_PASSED}
	switch f.mode {
	case "no-proof":
		run.TerminalResult = nil
	case "failure":
		run.TerminalResult.Status = validation.ValidationStatus_VALIDATION_STATUS_FAILED
	case "other":
		run.RunId = "not-ours"
	}
	return connect.NewResponse(&validation.WaitValidationRunResponse{Run: run}), nil
}
func (f *suiteFixture) AbortValidationRun(_ context.Context, req *connect.Request[validation.AbortValidationRunRequest]) (*connect.Response[validation.AbortValidationRunResponse], error) {
	f.aborts++
	require.Equal(f.t, "owner-1", req.Msg.RunId)
	run := f.requestRun()
	run.CancellationRequested = true
	return connect.NewResponse(&validation.AbortValidationRunResponse{Run: run}), nil
}

func (owner *suiteFixture) attach(f *jobFixture) {
	router := http.NewServeMux()
	router.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if owner.mode == "offline" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	router.Handle(rpc.NewDurableValidationRunServiceHandler(owner))
	router.Handle(rpc.NewSelectedValidationRunServiceHandler(owner))
	f.validation = selectedValidation(inMemoryOwner{router})
}

func TestScheduledSuiteUsesPinnedSelectionAndVerifiedVerdict(t *testing.T) { // [REQ:DVC-P0-028]
	for _, tc := range []struct {
		mode, status          string
		starts, waits, aborts int
	}{
		{"passed", "passed", 1, 1, 0}, {"failure", "failed", 1, 1, 0}, {"changed", "skipped", 0, 0, 0},
		{"offline", "skipped", 0, 0, 0}, {"wrong-source", "unconfirmed", 1, 0, 0}, {"other", "unconfirmed", 1, 1, 0}, {"no-proof", "failed", 1, 1, 0}, {"timeout", "unconfirmed", 1, 1, 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("VROOLI_VARIANT", "isolated")
			f := jobSetup(t)
			owner := &suiteFixture{t: t, mode: tc.mode}
			owner.attach(f)
			dir := filepath.Join(f.catalog.root, "fixture", "bas", "cases")
			require.NoError(t, os.MkdirAll(dir, 0700))
			doc := []byte(`{"metadata":{"name":"Read","execution_mode":"EXECUTION_MODE_OBSERVER"},"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":5}}}]}`)
			for _, name := range []string{"alpha", "beta", "zulu"} {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), doc, 0600))
			}
			var snap catalogSnapshot
			f.request(t, "GET", "catalog", nil, 200, &snap)
			require.Len(t, snap.Assets, 3)
			item := suite{Name: "Two observers", Scenario: "fixture", Cases: []string{snap.Assets[1].ID, snap.Assets[0].ID}}
			f.request(t, "PUT", "suites", item, 200, &item)
			spec := scheduledAction()
			spec.Kind, spec.Action, spec.DeviceID, spec.AssetID, spec.Version, spec.Steps = "suite", "", "", item.ID, item.Version, 2
			job := f.toggle(t, f.save(t, spec))
			f.clock.Advance(time.Minute)
			require.NoError(t, f.sweep(context.Background()))
			require.Zero(t, owner.starts)
			run := f.runs(t)[0]
			if tc.mode == "offline" {
				var denied struct {
					Reason   string
					Approval *approval
				}
				f.request(t, "POST", "job-runs/"+run.ID+"/review", nil, 200, &denied)
				require.Equal(t, "workflow_health", denied.Reason)
				require.Nil(t, denied.Approval)
				owner.mode = "passed"
			}
			a := f.reviewJob(t, run)
			owner.mode = tc.mode
			if tc.mode == "changed" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "alpha.json"), append(doc, ' '), 0600))
			}
			result := f.approve(t, a, false, 200)
			require.Equal(t, tc.status, result.Status)
			require.Equal(t, tc.starts, owner.starts)
			require.Equal(t, tc.waits, owner.waits)
			require.Equal(t, tc.aborts, owner.aborts)
			require.Equal(t, tc.mode == "passed", result.Result.Verified)
			require.Zero(t, f.native.Load())
			require.Zero(t, f.agent.Load())
			if owner.starts > 0 {
				req := owner.request
				require.Equal(t, localhttp.ScenarioNamespace("fixture"), req.Scenario)
				require.Equal(t, filepath.Join(f.catalog.root, "fixture"), req.Path)
				require.Nil(t, req.DesktopBinding)
				require.Equal(t, run.ID, req.IdempotencyKey)
				require.Equal(t, []string{workflows.ObserverCapability}, req.CapabilitySubset)
				require.Equal(t, []string{"bas/cases/alpha.json", "bas/cases/beta.json"}, req.GetBrowserCaseSelector().CasePaths)
				if tc.mode != "wrong-source" {
					require.Equal(t, job.Spec.Digest, req.GetBrowserCaseSelector().ObserverDigest)
				}
			}
		})
	}
}
