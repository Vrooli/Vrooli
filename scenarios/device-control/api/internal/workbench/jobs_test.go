package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

// The same SQLite schema, HTTP handlers, clock contract, native bounds and
// receipt checks as Studio. Only hardware and the cron wake-up are controlled.
type jobFixture struct {
	*fixture
	clock             *schedule.Fake
	ready, busy, fail bool
	native, agent     atomic.Int32
}

func (f *jobFixture) RegisterReviewSweep(func(context.Context) error) error { return nil }
func (f *jobFixture) IsRunning() bool                                       { return f.ready }

func jobSetup(t *testing.T) *jobFixture {
	fixture := setupStorage(t, ":memory:")
	f := &jobFixture{fixture: fixture, ready: true, clock: schedule.NewFake(time.Date(2027, 3, 13, 7, 29, 0, 0, time.UTC))}
	f.now = f.clock.Now
	f.timers = f
	f.device = func(owner, id string) (DeviceRunner, bool) { return f, owner == "mine" && id == "phone" }
	return f
}
func (f *jobFixture) NativeSurface(ctx context.Context, id, owner string) (control.NativeSurface, error) {
	live := control.NativeSurface{Android: true, DeviceTarget: control.DeviceTarget{ID: id, Availability: "ready", Driver: "idle", CanControl: true, CanObserve: true}}
	if f.busy {
		live.Driver = "agent"
	}
	return live, nil
}
func (f *jobFixture) RunWithLeaseConfirmed(ctx context.Context, flow execution.Flow, id, actor, token string, confirmed bool) (execution.RunResult, error) {
	f.native.Add(1)
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 15*time.Second || id != "phone" || actor != "workbench:mine" || token != "" || !confirmed ||
		!flow.RedactSensitiveContent || flow.AllowUnredactedCapture || flow.MaxDurationMS > 15000 || len(flow.Steps) != 1 ||
		flow.Steps[0].Kind != "key" || flow.Steps[0].Target != "KEYCODE_HOME" {
		return execution.RunResult{}, context.Canceled
	}
	status := "passed"
	if f.fail {
		status = "failed"
	}
	return execution.RunResult{RunID: "effect", Binding: execution.RunBinding{DeviceID: id}, Disposition: status, Chapters: []execution.Chapter{{
		ID: flow.Steps[0].ID, Disposition: status, Message: "private diagnostic",
	}}}, nil
}
func (f *jobFixture) StartAgentWithPlanningMode(ctx context.Context, goal, id, actor string, skill, dry bool, policy flows.AgentPolicy, confirmed bool,
	assertion control.AgentOutcomeAssertions, mode control.AgentPlanningMode) (control.AgentRun, error) {
	f.agent.Add(1)
	if _, ok := ctx.Deadline(); !ok || goal != "return_home" || id != "phone" || actor != "workbench:mine" || !skill || dry || confirmed ||
		policy.MaxIterations != 2 || policy.MaxDurationMS != 15000 || policy.ObservationPreference != flows.ObservationSemanticOnly ||
		policy.AllowCredentialOperations || policy.AllowExternalEffects || policy.AllowPermissionChanges || policy.AllowIrreversibleActions || policy.AllowDestructiveActions ||
		assertion.ForegroundPackage != "com.android.launcher3" || mode != control.AgentPlanningDirect {
		return control.AgentRun{}, context.Canceled
	}
	return control.AgentRun{ID: "direct", Actor: actor, Goal: goal, PlanningMode: mode, DeviceID: id, State: "completed", ActionAttempts: 1, GoalVerified: !f.fail,
		ExpectedForegroundPackage: assertion.ForegroundPackage, Result: execution.RunResult{RunID: "local", Disposition: "passed"}}, nil
}

func scheduledAction() jobSpec {
	return jobSpec{Kind: "action", Action: "home", Name: "Open Home", DeviceID: "phone", Expression: "30 2 * * *", Timezone: "America/New_York",
		Limit: 2, Steps: 1, Seconds: 15, Failure: "pause", Missed: "skip", Approval: "each"}
}
func (f *jobFixture) save(t *testing.T, spec jobSpec) job {
	t.Helper()
	var saved job
	f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 200, &saved)
	require.False(t, saved.Active)
	require.Equal(t, spec.Limit, saved.Remaining)
	return saved
}
func (f *jobFixture) toggle(t *testing.T, item job) job {
	t.Helper()
	var updated job
	f.request(t, "PUT", "jobs/"+item.ID+"/active", changeJob{Revision: item.Revision, Active: !item.Active, Confirmed: true}, 200, &updated)
	return updated
}
func (f *jobFixture) trigger(t *testing.T, item job) jobRun {
	t.Helper()
	var run jobRun
	f.request(t, "POST", "jobs/"+item.ID+"/request", map[string]any{"revision": item.Revision}, 200, &run)
	require.Equal(t, "pending", run.Status)
	return run
}
func (f *jobFixture) runs(t *testing.T) []jobRun {
	t.Helper()
	var result struct{ Runs []jobRun }
	f.request(t, "GET", "job-runs", nil, 200, &result)
	return result.Runs
}
func (f *jobFixture) reviewJob(t *testing.T, run jobRun) approval {
	t.Helper()
	var result struct{ Approval approval }
	f.request(t, "POST", "job-runs/"+run.ID+"/review", nil, 200, &result)
	require.Equal(t, run.ID, result.Approval.ID)
	return result.Approval
}
func (f *jobFixture) approve(t *testing.T, a approval, skill bool, want int) jobRun {
	t.Helper()
	var result jobRun
	body := f.request(t, "POST", "job-runs/"+a.ID+"/decide", map[string]any{"decision": "approve", "approval": a, "skill_available": skill}, want, &result)
	require.NotContains(t, body, "private diagnostic")
	return result
}

func TestScheduledActionRequiresFreshOwnerAndOneClaim(t *testing.T) { // [REQ:DVC-P0-028]
	f := jobSetup(t)
	ctx := context.Background()
	draft := f.save(t, scheduledAction())
	change := "jobs/" + draft.ID + "/active"
	f.ready = false
	f.request(t, "PUT", change, changeJob{Revision: 1, Active: true, Confirmed: true}, 503, nil)
	f.ready = true
	f.request(t, "PUT", change, changeJob{Revision: 1, Active: true, Confirmed: false}, 400, nil)
	item := f.toggle(t, draft)
	require.Equal(t, f.now().Add(time.Minute).UnixMilli(), item.NextAt)
	var overview struct {
		Jobs []job `json:"jobs"`
	}
	f.request(t, "GET", "jobs", nil, 200, &overview)
	require.Len(t, overview.Jobs, 1)
	require.Equal(t, []int64{item.NextAt, time.Date(2027, 3, 15, 6, 30, 0, 0, time.UTC).UnixMilli()}, overview.Jobs[0].Upcoming)
	f.request(t, "PUT", change, changeJob{Revision: 1, Active: false, Confirmed: false}, 409, nil)
	require.NoError(t, f.sweep(ctx))
	require.Empty(t, f.runs(t))
	f.clock.Advance(time.Minute)
	var concurrent sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		concurrent.Go(func() { errs <- f.sweep(ctx) })
	}
	concurrent.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	entries := f.runs(t)
	require.Len(t, entries, 1)
	require.Zero(t, f.native.Load(), "timer cannot dispatch even with an active schedule")
	run := entries[0]
	require.Equal(t, "pending", run.Status)
	current, err := f.jobByID(ctx, f.owner, item.ID, item.Revision)
	require.NoError(t, err)
	// Sunday 02:30 does not exist during the New York spring transition.
	require.Equal(t, time.Date(2027, 3, 15, 6, 30, 0, 0, time.UTC).UnixMilli(), current.NextAt)
	require.Equal(t, 1, current.Remaining)
	a := f.reviewJob(t, run)
	f.owner = "other"
	require.Empty(t, f.runs(t))
	f.approve(t, a, false, 404)
	f.owner = "mine"
	f.reviewKey = newReviewKey() // A server restart retires old approvals.
	f.approve(t, a, false, 428)
	a = f.reviewJob(t, run)
	f.clock.Advance(6 * time.Minute)
	f.approve(t, a, false, 428)
	a = f.reviewJob(t, run)
	wire, err := json.Marshal(map[string]any{"decision": "approve", "approval": a})
	require.NoError(t, err)
	status := make(chan int, 8)
	for range 8 {
		concurrent.Go(func() {
			req := httptest.NewRequest("POST", "/api/v1/workbench/job-runs/"+run.ID+"/decide", bytes.NewReader(wire))
			w := httptest.NewRecorder()
			f.handler.ServeHTTP(w, req)
			status <- w.Code
		})
	}
	concurrent.Wait()
	close(status)
	for code := range status {
		require.Equal(t, 200, code)
	}
	require.EqualValues(t, 1, f.native.Load())
	require.Equal(t, "passed", f.runs(t)[0].Status)
	f.clock.Advance(time.UnixMilli(current.NextAt).Sub(f.now()))
	require.NoError(t, f.sweep(ctx))
	a = f.reviewJob(t, f.runs(t)[0])
	require.False(t, f.toggle(t, current).Active)
	require.Equal(t, "skipped", f.approve(t, a, false, 200).Status)
	require.EqualValues(t, 1, f.native.Load())
}

func TestScheduledBoundsAndUnsupportedModes(t *testing.T) {
	f := jobSetup(t)
	for _, change := range []func(*jobSpec){
		func(p *jobSpec) { p.Approval = "never" }, func(p *jobSpec) { p.Action = "shell" }, func(p *jobSpec) { p.SpendMicros = 1 },
		func(p *jobSpec) { p.Seconds = 91 }, func(p *jobSpec) { p.Steps = 9 }, func(p *jobSpec) { p.Limit = 0 }, func(p *jobSpec) { p.Limit = 91 },
		func(p *jobSpec) { p.Expression = "* * * * *" }, func(p *jobSpec) { p.Timezone = "Local" }, func(p *jobSpec) { p.Timezone = "Bad/Zone" },
		func(p *jobSpec) { p.Failure = "retry" }, func(p *jobSpec) { p.Missed = "catch_up" }, func(p *jobSpec) { p.Goal = "unexpected" },
		func(p *jobSpec) { p.Digest = "caller" }, func(p *jobSpec) { p.Kind = "goal"; p.Action = ""; p.Goal = "enter credentials" },
	} {
		spec := scheduledAction()
		change(&spec)
		f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 400, nil)
	}
	require.Zero(t, f.native.Load())
	require.Zero(t, f.agent.Load())
	require.False(t, f.scheduleReady(coredb.WithTestMode(context.Background())))
}
func TestScheduledFailureExpiryOfflineAndFinalAllowance(t *testing.T) { // [REQ:DVC-P0-028]
	for _, mode := range []string{"busy", "offline", "missing", "expired", "failed", "continue", "interrupted", "complete"} {
		t.Run(mode, func(t *testing.T) {
			f := jobSetup(t)
			spec := scheduledAction()
			spec.Missed = "pause"
			if mode == "complete" {
				spec.Limit = 1
			}
			if mode == "continue" {
				spec.Failure = "continue"
			}
			item := f.toggle(t, f.save(t, spec))
			ctx := context.Background()
			f.clock.Advance(time.Minute)
			if mode == "missing" {
				f.clock.Advance(time.Hour)
			}
			require.NoError(t, f.sweep(ctx))
			run := f.runs(t)[0]
			switch mode {
			case "missing":
				require.Equal(t, "missed", run.Result.Reason)
			case "expired":
				f.clock.Advance(reviewWindow)
				require.NoError(t, f.sweep(ctx))
			case "interrupted":
				_, err := f.db.ExecContext(ctx, "UPDATE workbench_job_runs SET status='running' WHERE id=?", run.ID)
				require.NoError(t, err)
				f.clock.Advance(reviewWindow)
				require.NoError(t, f.sweep(ctx))
				require.Equal(t, "unconfirmed", f.runs(t)[0].Status)
			default:
				a := f.reviewJob(t, run)
				switch mode {
				case "busy":
					f.busy = true
				case "offline":
					f.device = func(string, string) (DeviceRunner, bool) { return nil, false }
				case "failed", "continue":
					f.fail = true
				}
				result := f.approve(t, a, false, 200)
				switch mode {
				case "busy", "offline":
					require.Equal(t, mode, result.Result.Reason)
				case "failed", "continue":
					require.Equal(t, "failed", result.Status)
				default:
					require.Equal(t, "passed", result.Status)
				}
			}
			if mode != "failed" && mode != "continue" && mode != "complete" {
				require.Zero(t, f.native.Load())
			}
			var jobs struct{ Jobs []job }
			f.request(t, "GET", "jobs", nil, 200, &jobs)
			require.Len(t, jobs.Jobs, 1)
			require.Equal(t, item.ID, jobs.Jobs[0].ID)
			require.Equal(t, mode == "continue", jobs.Jobs[0].Active)
		})
	}
}
func TestScheduledGoalRequiresIndependentObservedOutcome(t *testing.T) { // [REQ:DVC-P0-028]
	for _, verified := range []bool{false, true} {
		f := jobSetup(t)
		spec := scheduledAction()
		spec.Kind, spec.Action, spec.Goal, spec.Expected, spec.Steps = "goal", "", "return_home", "com.android.launcher3", 2
		item := f.save(t, spec)
		run := f.trigger(t, item)
		a := f.reviewJob(t, run)
		f.approve(t, a, false, 428)
		require.Zero(t, f.agent.Load())
		f.fail = !verified
		result := f.approve(t, a, true, 200)
		require.Equal(t, verified, result.Status == "passed")
		require.Equal(t, verified, result.Result.Verified)
		require.EqualValues(t, 1, f.agent.Load())
		require.Zero(t, f.native.Load())
	}
}
func TestScheduledDeviceProgramKeepsPinnedRevision(t *testing.T) {
	f := jobSetup(t)
	doc := program{Kind: "device", Name: "Press Home", Definition: json.RawMessage(`{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]}`)}
	f.request(t, "POST", "programs", doc, 200, &doc)
	spec := scheduledAction()
	spec.Kind, spec.AssetID, spec.Version, spec.Action = "device", doc.ID, doc.Version, ""
	item := f.save(t, spec)
	doc.Definition = json.RawMessage(`{"steps":[{"id":"tap","kind":"tap","arguments":{"x":0.5,"y":0.5}}]}`)
	f.request(t, "POST", "programs", doc, 200, &doc)
	spec.Version = doc.Version
	f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 409, nil)
	a := f.reviewJob(t, f.trigger(t, item))
	require.Equal(t, "passed", f.approve(t, a, false, 200).Status)
	require.EqualValues(t, 1, f.native.Load())
}

func TestScheduledManualReservationInvalidatesStaleTabs(t *testing.T) {
	f := jobSetup(t)
	saved := f.save(t, scheduledAction())
	first := f.trigger(t, saved)
	var run jobRun
	f.request(t, "POST", "job-runs/"+first.ID+"/decide", map[string]string{"decision": "decline"}, 200, &run)
	require.Equal(t, "skipped", run.Status)
	f.request(t, "POST", "jobs/"+saved.ID+"/request", map[string]int{"revision": saved.Revision}, 409, nil)
	latest, err := f.jobByID(context.Background(), f.owner, saved.ID, first.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, latest.Remaining)
	require.Equal(t, &lastReview{ID: first.ID, Status: "skipped", Due: first.Due}, latest.Latest)
	second := f.trigger(t, latest)
	require.NotEqual(t, first.ID, second.ID)
	latest, err = f.jobByID(context.Background(), f.owner, saved.ID, second.Revision)
	require.NoError(t, err)
	require.Equal(t, &lastReview{ID: second.ID, Status: "pending", Due: second.Due}, latest.Latest)
	require.Zero(t, f.native.Load())
}

type captureFixture struct {
	*jobFixture
	mode string
}

func (f *captureFixture) RunWithLeaseConfirmed(_ context.Context, flow execution.Flow, id, actor, token string, confirmed bool) (execution.RunResult, error) {
	f.native.Add(1)
	if !confirmed || !flow.RedactSensitiveContent || flow.AllowUnredactedCapture || len(flow.Steps) != 1 || flow.Steps[0].Kind != "observe" ||
		flow.Steps[0].Target != "" || id != "phone" || actor != "workbench:mine" || token != "" {
		return execution.RunResult{}, context.Canceled
	}
	out := execution.RunResult{RunID: "owner-evidence", Disposition: "passed", Binding: execution.RunBinding{DeviceID: id},
		Chapters: []execution.Chapter{{ID: flow.Steps[0].ID, Disposition: "passed", EvidenceIDs: []string{"frame"}}},
		Evidence: []evidence.Reference{{ID: "frame", Kind: "image", RedactionVerified: true}},
	}
	switch f.mode {
	case "unrelated":
		out.Chapters[0].EvidenceIDs = []string{"other"}
	case "unverified":
		out.Evidence[0].RedactionVerified = false
	case "opted_out":
		out.Evidence[0].OptedOut = true
	case "foreign":
		out.Binding.DeviceID = "other"
	case "lost":
		out.Incomplete = true
	}
	return out, nil
}

func TestScheduledCaptureRequiresItsOwnVerifiedEvidence(t *testing.T) {
	for _, tc := range []struct{ mode, status string }{
		{"complete", "passed"}, {"unrelated", "failed"}, {"unverified", "failed"}, {"opted_out", "failed"}, {"foreign", "unconfirmed"}, {"lost", "unconfirmed"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			f := jobSetup(t)
			f.device = func(owner, id string) (DeviceRunner, bool) {
				return &captureFixture{f, tc.mode}, owner == "mine" && id == "phone"
			}
			spec := scheduledAction()
			spec.Action = "screenshot"
			run := f.trigger(t, f.save(t, spec))
			result := f.approve(t, f.reviewJob(t, run), false, 200)
			require.Equal(t, tc.status, result.Status)
			require.EqualValues(t, 1, f.native.Load())
			if result.Status == "passed" {
				require.Equal(t, []evidenceSummary{{ID: "frame", Kind: "image", Redacted: true}}, result.Result.Summary.Evidence)
			} else {
				require.Nil(t, result.Result.Summary)
			}
		})
	}
}
