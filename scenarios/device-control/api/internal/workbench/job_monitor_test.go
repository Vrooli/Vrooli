package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const localCase = `{"metadata":{"name":"Anonymous check","execution_mode":"EXECUTION_MODE_OBSERVER"},"nodes":[
	{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"destination_type":"NAVIGATE_DESTINATION_TYPE_SCENARIO","scenario":"@scenario/self","scenario_path":"/activity"}}},
	{"id":"ready","action":{"type":"ACTION_TYPE_WAIT","wait":{"selector":"@selector/pages.activity","state":"WAIT_STATE_VISIBLE"}}}],
	"edges":[{"source":"open","target":"ready"}]}`

func localMonitorFixture(t *testing.T) (*jobFixture, *suiteFixture, jobSpec, string) {
	t.Helper()
	t.Setenv("VROOLI_VARIANT", "isolated")
	f := jobSetup(t)
	f.monitorOwner = func(owner string) bool { return owner == "mine" }
	f.browser = &studioFixture{jobFixture: f}
	v := &suiteFixture{t: t}
	v.attach(f)
	file := filepath.Join(f.catalog.root, "fixture", "bas", "cases", "activity.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
	require.NoError(t, os.WriteFile(file, []byte(localCase), 0600))
	var snap catalogSnapshot
	f.request(t, "GET", "catalog", nil, 200, &snap)
	require.Len(t, snap.Assets, 1)
	selection := suite{Name: "Local smoke", Scenario: "fixture", Cases: []string{snap.Assets[0].ID}}
	f.request(t, "PUT", "suites", selection, 200, &selection)
	spec := scheduledAction()
	spec.Kind, spec.Action, spec.DeviceID, spec.AssetID, spec.Version, spec.Approval, spec.ApprovalDays = "suite", "", "", selection.ID, 1, monitorMode, 7
	return f, v, spec, file
}
func (f *jobFixture) consent(t *testing.T, draft job) monitorPreview {
	t.Helper()
	var preview monitorPreview
	f.request(t, "POST", "jobs/"+draft.ID+"/monitor-review", map[string]int{"revision": draft.Revision}, 200, &preview)
	require.Equal(t, "fixture@isolated", preview.Target)
	require.Equal(t, []string{"bas/cases/activity.json"}, preview.Cases)
	require.Equal(t, []string{"/activity"}, preview.Routes)
	require.Equal(t, f.clock.Now().Add(7*24*time.Hour).UnixMilli(), preview.ExpiresAt)
	return preview
}
func (f *jobFixture) activate(t *testing.T, draft job, receipt approval) job {
	t.Helper()
	var active job
	f.request(t, "PUT", "jobs/"+draft.ID+"/active", changeJob{Revision: draft.Revision, Active: true, Confirmed: true, Approval: receipt}, 200, &active)
	require.True(t, active.Active)
	require.NotNil(t, active.Spec.Grant)
	return active
}

func TestMonitorPrivateExplicitExpiryAndRevision(t *testing.T) {
	f, owner, spec, _ := localMonitorFixture(t)
	draft := f.save(t, spec)
	path := "jobs/" + draft.ID
	request := map[string]int{"revision": draft.Revision}
	activate := changeJob{Revision: draft.Revision, Active: true, Confirmed: true}
	f.request(t, "PUT", path+"/active", activate, 428, nil)
	f.request(t, "POST", path+"/request", request, 409, nil)
	f.browser.(*studioFixture).mode = "denied"
	f.request(t, "POST", path+"/monitor-review", request, 403, nil)
	f.browser.(*studioFixture).mode = ""
	owner.mode = "offline"
	f.request(t, "POST", path+"/monitor-review", request, 503, nil)
	owner.mode = ""
	preview := f.consent(t, draft)
	activate.Approval = preview.Approval
	activate.Approval.Signature = "000000"
	f.request(t, "PUT", path+"/active", activate, 428, nil)
	activate.Approval = preview.Approval
	second := f.save(t, spec)
	f.request(t, "PUT", "jobs/"+second.ID+"/active", activate, 428, nil)
	f.clock.Advance(6 * time.Minute)
	f.request(t, "PUT", path+"/active", activate, 428, nil)
	preview = f.consent(t, draft)
	active := f.activate(t, draft, preview.Approval)
	denied := spec
	denied.Grant = active.Spec.Grant
	f.request(t, "PUT", "jobs", map[string]any{"spec": denied}, 400, nil)
	paused := f.toggle(t, active)
	require.Nil(t, paused.Spec.Grant)
	activate.Revision = paused.Revision
	activate.Approval = preview.Approval
	f.request(t, "PUT", path+"/active", activate, 428, nil)
	f.clock.Advance(24 * time.Hour)
	require.NoError(t, f.sweep(t.Context()))
	require.Empty(t, f.runs(t))
	require.Zero(t, owner.starts)
}

func TestMonitorPinnedRunsAcrossRestartConcurrentTicksAndBudget(t *testing.T) {
	f, owner, spec, _ := localMonitorFixture(t)
	draft := f.save(t, spec)
	item := f.activate(t, draft, f.consent(t, draft).Approval)
	f.clock.Advance(time.Minute)
	// A fresh scheduler callback has no challenge key or browser session
	// from enrollment. Its only authority is this exact persisted revision.
	restarted := &service{db: f.db, now: f.now, catalog: f.catalog, validation: f.validation, timers: f.timers, monitorOwner: f.monitorOwner, reviewKey: newReviewKey()}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() { errs <- restarted.sweep(t.Context()) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, 1, owner.starts)
	require.Equal(t, 1, owner.waits)
	runs := f.runs(t)
	require.Len(t, runs, 1)
	require.Equal(t, "passed", runs[0].Status)
	require.Equal(t, runs[0].Due, runs[0].Started)
	require.Equal(t, item.Spec.Digest, owner.request.GetBrowserCaseSelector().GetObserverDigest())
	require.Equal(t, "fixture@isolated", owner.request.Scenario)
	require.Equal(t, runs[0].ID, owner.request.IdempotencyKey)
	next, err := restarted.jobByID(t.Context(), "mine", item.ID, item.Revision)
	require.NoError(t, err)
	require.Equal(t, 1, next.Remaining)
	require.Equal(t, time.Date(2027, 3, 15, 6, 30, 0, 0, time.UTC).UnixMilli(), next.NextAt)
	f.clock.Advance(time.UnixMilli(next.NextAt).Sub(f.now()))
	require.NoError(t, restarted.sweep(t.Context()))
	f.clock.Advance(24 * time.Hour)
	require.NoError(t, restarted.sweep(t.Context()))
	require.Len(t, f.runs(t), 2)
	require.Equal(t, 2, owner.starts)
	require.Zero(t, f.agent.Load()+f.native.Load())
}

func TestMonitorRechecksEveryFire(t *testing.T) {
	for _, mode := range []string{"expired", "source", "namespace", "offline", "revoked", "owner_failure", "missed"} {
		t.Run(mode, func(t *testing.T) {
			f, v, spec, file := localMonitorFixture(t)
			spec.Missed = "pause"
			draft := f.save(t, spec)
			item := f.activate(t, draft, f.consent(t, draft).Approval)
			f.clock.Advance(time.Minute)
			want := "approval_ended"
			starts := 0
			switch mode {
			case "expired":
				f.clock.Advance(7 * 24 * time.Hour)
			case "source":
				require.NoError(t, os.WriteFile(file, []byte(strings.Replace(localCase, "/activity", "/other", 1)), 0600))
				want = "source_changed"
			case "revoked":
				f.monitorOwner = func(string) bool { return false }
			case "namespace":
				t.Setenv("VROOLI_VARIANT", "other")
			case "offline":
				v.mode = "offline"
				want = "workflow_health"
			case "owner_failure":
				v.mode = "failure"
				want = "suite_failed"
				starts = 1
			case "missed":
				f.clock.Advance(monitorWindow)
				want = "missed"
			}
			require.NoError(t, f.sweep(t.Context()))
			receipt := f.runs(t)
			require.Len(t, receipt, 1)
			require.Equal(t, want, receipt[0].Result.Reason)
			require.Equal(t, starts, v.starts)
			f.clock.Advance(24 * time.Hour)
			require.NoError(t, f.sweep(t.Context()))
			require.Equal(t, starts, v.starts)
			var list struct{ Jobs []job }
			f.request(t, "GET", "jobs", nil, 200, &list)
			require.Equal(t, item.ID, list.Jobs[0].ID)
			require.False(t, list.Jobs[0].Active)
			require.Nil(t, list.Jobs[0].Spec.Grant)
		})
	}
}

func TestMonitorCancelsAndDrainsOwnerWaitOnPause(t *testing.T) {
	f, v, spec, _ := localMonitorFixture(t)
	draft := f.save(t, spec)
	item := f.activate(t, draft, f.consent(t, draft).Approval)
	f.clock.Advance(time.Minute)
	v.waitStarted = make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- f.sweep(ctx) }()
	select {
	case <-v.waitStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("never waited on the owner")
	}
	require.False(t, f.toggle(t, item).Active)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("pause did not cancel the running wait")
	}
	require.Equal(t, 1, v.starts)
	require.Equal(t, 1, v.aborts)
	require.Equal(t, "unconfirmed", f.runs(t)[0].Status)
}

func TestMonitorRejectsUnreviewedTargetsAndActions(t *testing.T) {
	f, v, spec, file := localMonitorFixture(t)
	for _, edit := range [][2]string{
		{"/activity", "/account?session=value"}, {"/activity", "//outside.invalid/"}, {"/activity", "/../settings"}, {"/activity", "/{{route}}"},
		{"@scenario/self", "other"}, {"@selector/pages.activity", "{{input}}"}, {"WAIT_STATE_VISIBLE", "WAIT_STATE_HIDDEN"},
		{`"id":"ready"`, `"id":"ready","execution_settings":{"continue_on_error":true}`},
		{`"edges":`, `"settings":{"browser_profile":{"locale":"en"}},"edges":`},
	} {
		require.NoError(t, os.WriteFile(file, []byte(strings.Replace(localCase, edit[0], edit[1], 1)), 0600))
		_, err := f.suitePlan(t.Context(), "mine", spec)
		require.Error(t, err, "accepted %s", edit[1])
	}
	for _, kind := range []string{"goal", "device", "action"} {
		spec.Kind = kind
		f.request(t, "PUT", "jobs", map[string]any{"spec": spec}, 400, nil)
	}
	require.Zero(t, v.starts)
}

func TestMonitorProcessesReadyBacklogInOneWake(t *testing.T) {
	f, v, spec, _ := localMonitorFixture(t)
	for range 6 {
		draft := f.save(t, spec)
		f.activate(t, draft, f.consent(t, draft).Approval)
	}
	// Even when the owner is offline, all affected receipts should be
	// visible at this wake. No later check should be marked missed merely
	// because two earlier requests were still checking availability.
	v.mode = "offline"
	f.clock.Advance(time.Minute)
	require.NoError(t, f.sweep(t.Context()))
	receipts := f.runs(t)
	require.Len(t, receipts, 6)
	for _, run := range receipts {
		require.Equal(t, "workflow_health", run.Result.Reason)
	}
	require.Zero(t, v.starts)
}
