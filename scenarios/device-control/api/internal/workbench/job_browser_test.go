package workbench

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/workflows"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

type browserJobFixture struct {
	*studioFixture
	project *basapi.WorkflowSummary
	options workflowservice.ExecuteOptions
}

func (f *browserJobFixture) GetWorkflow(ctx context.Context, id uuid.UUID) (*basapi.WorkflowSummary, error) {
	return f.project, nil
}

func (f *browserJobFixture) ExecuteAdhocWorkflowAPIWithOptions(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflowservice.ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	f.options = *opts
	return f.studioFixture.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
}

func browserJobSetup(t *testing.T, project bool) (*browserJobFixture, jobSpec) {
	t.Helper()
	t.Setenv("VROOLI_VARIANT", "isolated")
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "fixture")
	f := &browserJobFixture{studioFixture: &studioFixture{jobFixture: jobSetup(t)}}
	f.browser, f.projects = f, f
	f.monitorOwner = func(owner string) bool { return owner == "mine" }
	def := strings.NewReplacer("@scenario/self", "fixture", "@selector/pages.activity", "#ready").Replace(localCase)
	spec := scheduledAction()
	spec.Kind, spec.Name, spec.Action, spec.DeviceID, spec.Steps, spec.Version, spec.Approval, spec.ApprovalDays = "browser", "Release check", "", "", 2, 1, monitorMode, 7
	if project {
		parsed, err := workflows.DecodeDefinitionJSON([]byte(def))
		require.NoError(t, err)
		f.project = &basapi.WorkflowSummary{Id: uuid.NewString(), Version: 1, FlowDefinition: parsed}
		spec.Source, spec.AssetID = "project", f.project.Id
	} else {
		web := program{Name: spec.Name, Kind: "browser", Definition: json.RawMessage(def)}
		f.request(t, "POST", "programs", web, 200, &web)
		spec.Source, spec.AssetID = "program", web.ID
	}
	return f, spec
}

func (f *browserJobFixture) enable(t *testing.T, spec jobSpec) job {
	t.Helper()
	draft := f.save(t, spec)
	var preview monitorPreview
	f.request(t, "POST", "jobs/"+draft.ID+"/monitor-review", map[string]int{"revision": draft.Revision}, 200, &preview)
	require.Equal(t, "fixture@isolated", preview.Target)
	require.Equal(t, []string{"/activity"}, preview.Routes)
	require.Equal(t, []string{"#ready"}, preview.Steps)
	require.Len(t, draft.Spec.Digest, 64)
	return f.activate(t, draft, preview.Approval)
}

func TestBrowserJobPinnedMonitorAcrossRestart(t *testing.T) {
	for _, project := range []bool{false, true} {
		f, spec := browserJobSetup(t, project)
		job := f.enable(t, spec)
		f.clock.Advance(time.Minute)
		restarted := &service{db: f.db, browser: f, projects: f, now: f.now, timers: f.timers, monitorOwner: f.monitorOwner, reviewKey: newReviewKey()}
		require.NoError(t, restarted.sweep(t.Context()))
		runs := f.runs(t)
		require.Len(t, runs, 1)
		run := runs[0]
		require.Equal(t, "passed", run.Status)
		require.True(t, run.Result.Verified)
		require.Equal(t, run.ID, run.Result.ExecutionID)
		require.Equal(t, job.ID, f.options.ScheduleID.String())
		require.Equal(t, run.ID, f.options.ExecutionID.String())
		require.True(t, f.options.EphemeralInputs)
		require.Nil(t, f.options.ManagedSession)
		require.Equal(t, "fixture@isolated", f.requestData.FlowDefinition.Nodes[0].Action.GetNavigate().GetScenario())
		params := f.requestData.GetParameters()
		require.Nil(t, params.GetBrowserProfile())
		require.Nil(t, params.GetInitialStore())
		require.False(t, params.ArtifactConfig.GetCollectScreenshots())
		require.True(t, params.ArtifactConfig.GetCollectAssertions())
		require.NoError(t, restarted.sweep(t.Context()))
		require.EqualValues(t, 1, f.opened.Load())
		next, err := restarted.jobByID(t.Context(), "mine", job.ID, job.Revision)
		require.NoError(t, err)
		f.clock.Advance(time.UnixMilli(next.NextAt).Sub(f.now()))
		if project {
			// Same ID/version, different file contents. The old approval cannot transfer.
			f.project.FlowDefinition.Nodes[1].Id = "other"
			f.project.FlowDefinition.Edges[0].Target = "other"
		} else {
			t.Setenv("VROOLI_VARIANT", "another")
		}
		require.NoError(t, restarted.sweep(t.Context()))
		runs = f.runs(t)
		require.Len(t, runs, 2)
		require.Equal(t, "source_changed", runs[0].Result.Reason)
		require.EqualValues(t, 1, f.opened.Load())
		require.Zero(t, f.agent.Load()+f.native.Load())
	}
}

func TestBrowserJobManualAndAdmission(t *testing.T) {
	f, spec := browserJobSetup(t, true)
	nav := f.project.FlowDefinition.Nodes[0].Action.GetNavigate()
	nav.Scenario, nav.ScenarioPath, nav.DestinationType = nil, nil, nil
	nav.Url = "http://127.0.0.1:8059/fixture"
	f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 400, nil)
	spec.Approval, spec.ApprovalDays = "each", 0
	for _, bad := range []string{"http://127.0.0.1:8059/fixture?private=1", "http://bob@localhost/", "file:///a", "{{url}}", "https://example.invalid/password/", "https://example.invalid/opt#secret"} {
		nav.Url = bad
		f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 400, nil)
	}
	nav.Url = "http://127.0.0.1:8059/fixture"
	f.mode = "denied"
	f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 403, nil)
	f.mode = ""
	draft := f.save(t, spec)
	run := f.trigger(t, draft)
	var review struct {
		Approval      approval
		Steps, Routes []string
		Target        string
	}
	f.request(t, "POST", "job-runs/"+run.ID+"/review", nil, 200, &review)
	require.Equal(t, "http://127.0.0.1:8059", review.Target)
	require.Equal(t, []string{"/fixture"}, review.Routes)
	require.Equal(t, []string{"#ready"}, review.Steps)
	require.Zero(t, f.opened.Load())
	f.mode = "denied"
	f.jobFixture.approve(t, review.Approval, false, 403)
	f.mode = "no_proof"
	receipt := f.jobFixture.approve(t, review.Approval, false, 200)
	require.Equal(t, "failed", receipt.Status)
	require.Equal(t, "browser_incomplete", receipt.Result.Reason)
	require.EqualValues(t, 1, f.opened.Load())
	f.jobFixture.approve(t, review.Approval, false, 200)
	require.EqualValues(t, 1, f.opened.Load())
}

func TestBrowserJobRevalidatesGrantAndProof(t *testing.T) {
	for _, test := range []struct {
		mode, reason, status string
		dispatched           int
	}{
		{"capacity", "busy", "skipped", 0},
		{"unrelated", "browser_unconfirmed", "unconfirmed", 1},
		{"wrong_proof", "browser_incomplete", "failed", 1},
		{"browser_failed", "browser_failed", "failed", 1},
		{"revoked", "source_changed", "skipped", 0},
		{"invalid", "source_changed", "skipped", 0},
	} {
		t.Run(test.mode, func(t *testing.T) {
			f, spec := browserJobSetup(t, true)
			f.enable(t, spec)
			if test.mode == "revoked" {
				f.monitorOwner = func(string) bool { return false }
			}
			f.mode = test.mode
			f.clock.Advance(time.Minute)
			require.NoError(t, f.sweep(t.Context()))
			runs := f.runs(t)
			require.Len(t, runs, 1)
			require.Equal(t, test.status, runs[0].Status)
			require.Equal(t, test.reason, runs[0].Result.Reason)
			require.EqualValues(t, test.dispatched, f.opened.Load())
			if test.mode == "unrelated" {
				require.EqualValues(t, 1, f.stops.Load())
			}
		})
	}
}

func TestArchivedBrowserSchedulesAreInert(t *testing.T) {
	f, spec := browserJobSetup(t, true)
	_, err := f.db.ExecContext(t.Context(), `CREATE TABLE schedules(id TEXT,workflow_id TEXT,name TEXT,cron_expression TEXT,timezone TEXT,is_active INTEGER,parameters_json TEXT);
 INSERT INTO schedules VALUES('old',?,'Browser check','30 2 * * *','America/New_York',1,'{"private":"never-return"}')`, spec.AssetID)
	require.NoError(t, err)
	var agenda struct {
		Archived []archivedSchedule
		Jobs     []job
	}
	body := f.request(t, "GET", "jobs", nil, 200, &agenda)
	require.NotContains(t, body, "never-return")
	require.NotContains(t, body, "is_active")
	require.Empty(t, agenda.Jobs)
	require.Len(t, agenda.Archived, 1)
	require.Equal(t, spec.AssetID, agenda.Archived[0].WorkflowID)
	f.mode = "denied"
	require.NotContains(t, f.request(t, "GET", "jobs", nil, 200, nil), "archived")
	f.mode = ""
	f.owner = "someone-else"
	require.NotContains(t, f.request(t, "GET", "jobs", nil, 200, nil), "archived")
	f.owner = "mine"
	f.clock.Advance(time.Minute)
	require.NoError(t, f.sweep(t.Context()))
	require.Empty(t, f.runs(t))
	require.Zero(t, f.opened.Load())
	f.save(t, spec)
	var active int
	var raw string
	require.NoError(t, f.db.QueryRowContext(t.Context(), "SELECT is_active,parameters_json FROM schedules WHERE id='old'").Scan(&active, &raw))
	require.Equal(t, 1, active)
	require.JSONEq(t, `{"private":"never-return"}`, raw)
}

func TestBrowserJobHourlyBoundedCatchup(t *testing.T) {
	f, spec := browserJobSetup(t, false)
	spec.Expression = "30 * * * *"
	active := f.enable(t, spec)
	require.Equal(t, f.now().Add(time.Minute).UnixMilli(), active.NextAt)
	// An outage consumes one missed allowance, never a burst of page loads.
	f.clock.Advance(6*time.Hour + 15*time.Minute)
	require.NoError(t, f.sweep(t.Context()))
	runs := f.runs(t)
	require.Len(t, runs, 1)
	require.Equal(t, "missed", runs[0].Result.Reason)
	require.Zero(t, f.opened.Load())
	next, err := f.jobByID(t.Context(), "mine", active.ID, active.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, next.Remaining)
	f.clock.Advance(time.UnixMilli(next.NextAt).Sub(f.now()))
	require.NoError(t, f.sweep(t.Context()))
	f.clock.Advance(time.Hour)
	require.NoError(t, f.sweep(t.Context()))
	require.EqualValues(t, 1, f.opened.Load())
	require.Len(t, f.runs(t), 2)
}
