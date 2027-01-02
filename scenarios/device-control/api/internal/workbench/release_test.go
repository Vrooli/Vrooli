package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
)

type releaseFixture struct {
	*studioFixture
	check              releaseCheck
	req                releaseRequest
	identity, turn     string
	physical           bool
	active, revoked    atomic.Bool
	leaseCount, closed atomic.Int32
	order              []string
	waiting            chan struct{}
	continueRun        chan struct{}
}

func releaseSetup(t *testing.T, deviceFirst bool) *releaseFixture {
	t.Helper()
	f, p, req := studioSetup(t)
	_, err := f.db.ExecContext(t.Context(), "PRAGMA foreign_keys=ON")
	require.NoError(t, err)
	g := &releaseFixture{studioFixture: f, identity: "test-attachment", turn: "idle", req: releaseRequest{Version: 1, DeviceID: "phone", Temporary: true}}
	f.guest = func(owner, id string) (guestRunner, bool) {
		return g, owner == "mine" && id == "phone" && g.mode != "gone"
	}
	f.device = func(owner, id string) (DeviceRunner, bool) { return g, g.physical && owner == "mine" && id == "phone" }
	f.browser = g
	g.check = releaseCheck{Name: "Release", Browser: revisionRef{p.ID, 1}, Device: revisionRef{req.Browser.After.ProgramID, 1}, DeviceFirst: deviceFirst}
	g.saveCheck(t)
	return g
}

func (g *releaseFixture) saveCheck(t *testing.T) {
	t.Helper()
	g.request(t, "PUT", "releases", g.check, 200, &g.check)
	g.req.Version = g.check.Version
}
func (g *releaseFixture) reviewPair(t *testing.T) releaseConfirmation {
	t.Helper()
	var reply struct {
		Scope    string
		Approval approval
	}
	g.request(t, "POST", "releases/"+g.check.ID+"/review", g.req, 200, &reply)
	require.NotEmpty(t, reply.Scope)
	return releaseConfirmation{releaseSubject: releaseSubject{g.req, reply.Scope}, Approval: reply.Approval, Confirmed: true, PhoneConfirmed: g.physical}
}
func (g *releaseFixture) runPair(t *testing.T, c releaseConfirmation, want int) releaseRun {
	t.Helper()
	var result releaseRun
	g.request(t, "POST", "releases/"+g.check.ID+"/run", c, want, &result)
	return result
}
func (g *releaseFixture) NativeSurface(ctx context.Context, id, owner string) (control.NativeSurface, error) {
	live, err := g.jobFixture.NativeSurface(ctx, id, owner)
	live.Device = control.Device{ID: id, Kind: "emulator", Transport: "usb", IdentityKey: g.identity, StrategyID: "android-adb"}
	if g.physical {
		live.Device.Kind = "physical"
	}
	live.ControlID = g.turn
	if g.active.Load() {
		live.Driver = "human"
		live.ControlID = ""
	}
	return live, err
}
func (g *releaseFixture) AcquireReviewLease(ctx context.Context, id, owner, turn string, ttl time.Duration) (control.Session, error) {
	g.leaseCount.Add(1)
	if g.mode == "competing" || id != "phone" || owner != "mine" || turn != g.turn || ttl > releaseBudget || ttl <= 0 || !g.active.CompareAndSwap(false, true) {
		return control.Session{}, errors.New("unavailable")
	}
	return control.Session{ID: "held", DeviceID: id, Actor: "workbench:" + owner, State: "held", LeaseToken: "private-capability", ExpiresAt: g.now().Add(ttl)}, nil
}
func (g *releaseFixture) ValidateLease(ctx context.Context, id, token string) error {
	if !g.active.Load() || g.revoked.Load() || id != "phone" || token != "private-capability" {
		return errors.New("revoked")
	}
	return ctx.Err()
}
func (g *releaseFixture) ReleaseContext(ctx context.Context, id string) (control.Session, error) {
	if id != "held" || !g.active.CompareAndSwap(true, false) || ctx.Err() != nil {
		return control.Session{}, errors.New("wrong lease")
	}
	g.closed.Add(1)
	return control.Session{}, nil
}
func (g *releaseFixture) ExecuteAdhocWorkflowAPIWithOptions(ctx context.Context, req *basexecution.ExecuteAdhocRequest, opts *workflowservice.ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error) {
	if !g.active.Load() || opts.EphemeralInputs != (len(g.req.BrowserInputs)+len(g.req.DeviceInputs) > 0) {
		return nil, errors.New("incorrect browser lease or inputs")
	}
	g.order = append(g.order, "web")
	return g.studioFixture.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
}
func (g *releaseFixture) WaitForExecution(ctx context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if g.mode == "revoke" {
		g.revoked.Store(true)
	}
	if g.waiting != nil {
		close(g.waiting)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-g.continueRun:
		}
	}
	return g.studioFixture.WaitForExecution(ctx, id)
}
func (g *releaseFixture) RunReviewedWithLease(ctx context.Context, flow execution.Flow, id, owner, token string) (execution.RunResult, error) {
	g.native.Add(1)
	g.order = append(g.order, "phone")
	if id != "phone" || owner != "mine" || token != "private-capability" || !g.active.Load() || g.physical && !flow.RequireUnlocked ||
		flow.Transport != "usb" || flow.RetryBudget != 0 || flow.MaxDurationMS <= 0 {
		return execution.RunResult{}, errors.New("wrong lease, unlocked policy or scope")
	}
	result := execution.RunResult{RunID: "private-native-receipt", Disposition: "passed", Binding: execution.RunBinding{DeviceID: id, Transport: "usb", LeaseID: "held"}}
	for _, s := range flow.Steps {
		result.Chapters = append(result.Chapters, execution.Chapter{ID: s.ID, Disposition: "passed", Attempts: 1, Message: "private provider detail " + s.Target})
	}
	switch g.mode {
	case "lost":
		return execution.RunResult{}, errors.New("private provider detail")
	case "failed":
		result.Disposition = "failed"
		result.Chapters[0].Disposition = "failed"
	case "incomplete":
		result.Chapters = nil
	case "misbound":
		result.Binding.DeviceID = "other"
	case "wrong_lease":
		result.Binding.LeaseID = "other"
	case "reordered":
		result.Chapters[0].ID = "unrelated"
	case "duplicate":
		result.Chapters[0].Attempts++
	}
	return result, ctx.Err()
}

func TestReleaseOrderPinnedAndOwnerBound(t *testing.T) { // [REQ:DVC-P2-001]
	for _, first := range []bool{false, true} {
		g := releaseSetup(t, first)
		c := g.reviewPair(t)
		src, err := g.revision(t.Context(), "mine", g.check.Device.ID, 1)
		require.NoError(t, err)
		src.Name = "A different version"
		g.request(t, "POST", "programs", src, 200, nil)
		run := g.runPair(t, c, 200)
		require.Equal(t, "passed", run.Status, "%+v", run)
		require.Equal(t, 1, run.Check.Device.Version)
		require.NotEmpty(t, run.ExecutionID)
		require.NotEmpty(t, run.RunID)
		expected := []string{"web", "phone"}
		if first {
			expected = []string{"phone", "web"}
		}
		require.Equal(t, expected, g.order)
		require.Equal(t, 1, run.Effort.Controls)
		require.False(t, g.active.Load())
		require.Equal(t, run, g.runPair(t, c, 200))
		require.EqualValues(t, 1, g.closed.Load())
		g.owner = "foreign"
		g.request(t, "GET", "release-runs/"+run.ID, nil, 404, nil)
		g.request(t, "POST", "release-runs/"+run.ID+"/stop", nil, 404, nil)
		g.runPair(t, c, 428)
		require.NotContains(t, g.request(t, "GET", "programs", nil, 200, nil), g.check.ID)
		require.Equal(t, expected, g.order)
	}
}

func TestReleaseSwipeEffortUsesReviewedDevicePixels(t *testing.T) {
	args := map[string]any{"width": 320.0, "height": 640.0, "start_x": .002, "end_x": 1.0, "start_y": .75, "end_y": .75}
	flow := execution.Flow{Steps: []execution.Step{{ID: "s", Kind: "swipe", Arguments: args}}}
	receipt := run{Status: "passed", ExecutionID: "verified", Summary: &runSummary{Steps: []stepSummary{{ID: "s", Kind: "swipe", Status: "passed", Attempts: 1}}}}
	effort, valid := estimateDevice(flow, receipt)
	require.True(t, valid)
	require.Equal(t, 319, effort.Displacement)
	delete(args, "end_y")
	_, valid = estimateDevice(flow, receipt)
	require.False(t, valid)
}

func TestReleaseCapacityDeniedBeforeEitherSurfaceActs(t *testing.T) {
	for _, first := range []bool{false, true} {
		g := releaseSetup(t, first)
		g.mode = "capacity"
		c := g.reviewPair(t)
		result := g.runPair(t, c, 200)
		require.Equal(t, "blocked", result.Status)
		require.Equal(t, "browser_busy", result.Reason)
		require.Equal(t, "skipped", result.DeviceStatus)
		require.Equal(t, "skipped", result.BrowserStatus)
		g.mode = ""
		require.Equal(t, result, g.runPair(t, c, 200))
		require.Zero(t, g.leaseCount.Load())
		require.Empty(t, g.order)
		require.Equal(t, "passed", g.runPair(t, g.reviewPair(t), 200).Status)
	}
}

func TestReleaseMissingStoredProofStopsHandoff(t *testing.T) {
	g := releaseSetup(t, true)
	_, err := g.db.ExecContext(t.Context(), `CREATE TRIGGER truncate_native AFTER UPDATE OF device_status
 ON workbench_release_runs WHEN NEW.device_status='passed'
 BEGIN UPDATE workbench_runs SET summary='{}' WHERE owner=NEW.owner AND id=NEW.run_id; END;`)
	require.NoError(t, err)
	result := g.runPair(t, g.reviewPair(t), 200)
	require.Equal(t, "not_evaluated", result.Status)
	require.Equal(t, "skipped", result.BrowserStatus)
	require.Empty(t, result.ExecutionID)
	require.Nil(t, result.Effort)
	require.Equal(t, []string{"phone"}, g.order)
}

func TestReleaseMissingProofStopsHandoff(t *testing.T) {
	cases := []struct {
		mode   string
		first  bool
		status string
	}{
		{"browser_failed", false, "failed"}, {"no_proof", false, "not_evaluated"}, {"wrong_proof", false, "not_evaluated"},
		{"unrelated", false, "not_evaluated"},
		{"revoke", false, "not_evaluated"}, {"expired", false, "not_evaluated"}, {"retired", false, "not_evaluated"},
		{"failed", true, "failed"}, {"lost", true, "not_evaluated"}, {"incomplete", true, "not_evaluated"},
		{"misbound", true, "not_evaluated"}, {"wrong_lease", true, "not_evaluated"}, {"reordered", true, "not_evaluated"}, {"duplicate", true, "not_evaluated"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			g := releaseSetup(t, tc.first)
			g.mode = tc.mode
			r := g.runPair(t, g.reviewPair(t), 200)
			require.Equal(t, tc.status, r.Status, "%+v", r)
			require.NotEmpty(t, r.Reason)
			require.Len(t, g.order, 1)
			require.EqualValues(t, 1, g.closed.Load())
			second := r.DeviceStatus
			if tc.first {
				second = r.BrowserStatus
			}
			require.Equal(t, "skipped", second)
			if tc.mode == "unrelated" {
				require.EqualValues(t, 1, g.stops.Load())
			}
			if tc.mode == "misbound" || tc.mode == "wrong_lease" {
				require.NotContains(t, g.request(t, "GET", "runs/"+r.RunID, nil, 200, nil), "private-native-receipt")
			}
		})
	}
}

func TestReleaseRecheckNeedsConfirmationAfterUncertainOrFailedActions(t *testing.T) {
	for _, mode := range []string{"browser_failed", "no_proof", "failed", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			g := releaseSetup(t, mode == "failed" || mode == "incomplete")
			g.mode = mode
			prior := g.runPair(t, g.reviewPair(t), 200)
			g.mode = ""
			g.req.PreviousID = prior.ID
			approval := g.reviewPair(t)
			g.runPair(t, approval, 428)
			require.Len(t, g.order, 1)
			approval.Reconciled = true
			run := g.runPair(t, approval, 200)
			require.Equal(t, "passed", run.Status)
			require.Equal(t, prior.ID, run.PreviousID)
			require.Len(t, g.order, 3)
		})
	}
}

func TestReleaseReviewExpiryRevocationAndPhoneConsent(t *testing.T) {
	g := releaseSetup(t, false)
	g.physical = true
	g.req.Temporary = false
	c := g.reviewPair(t)
	modified := c
	modified.PhoneConfirmed = false
	g.runPair(t, modified, 428)
	modified = c
	modified.Screenshots = true
	g.runPair(t, modified, 428)
	modified = c
	modified.Temporary = true
	g.runPair(t, modified, 428)
	modified = c
	modified.DeviceID = "someone-else"
	g.runPair(t, modified, 428)
	g.identity = "new-attachment"
	g.runPair(t, c, 428)
	g.identity = "test-attachment"
	g.turn = "different"
	g.runPair(t, c, 428)
	g.busy = true
	g.request(t, "POST", "releases/"+g.check.ID+"/review", g.req, 409, nil)
	g.busy = false
	c = g.reviewPair(t)
	g.saveCheck(t)
	g.runPair(t, c, 409)
	c = g.reviewPair(t)
	g.clock.Advance(6 * time.Minute)
	g.runPair(t, c, 428)
	require.Zero(t, g.leaseCount.Load())
	g.mode = "competing"
	require.Equal(t, "blocked", g.runPair(t, g.reviewPair(t), 200).Status)
	require.Empty(t, g.order)
	g.mode = ""
	require.Equal(t, "passed", g.runPair(t, g.reviewPair(t), 200).Status)
}

func TestReleaseEphemeralInputIntegrityAndEvidence(t *testing.T) {
	g := releaseSetup(t, false)
	web := program{Name: "Test form", Kind: "browser", Definition: json.RawMessage(`{"nodes":[{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"http://localhost:4567/form"}}},{"id":"type","action":{"type":"ACTION_TYPE_INPUT","input":{"selector":"#note","value":"{{note}}"}}}],"edges":[{"source":"open","target":"type"}]}`)}
	phone := program{Name: "Field", Kind: "device", Definition: json.RawMessage(textDoc)}
	g.request(t, "POST", "programs", web, 200, &web)
	g.request(t, "POST", "programs", phone, 200, &phone)
	g.check.Browser.ID = web.ID
	g.check.Device.ID = phone.ID
	g.saveCheck(t)
	g.req.BrowserInputs = map[string]string{"note": "private-browser-test-input"}
	g.req.DeviceInputs = map[string]string{"destination": "private-native-test-input"}
	g.req.Screenshots = true
	g.request(t, "POST", "releases/"+g.check.ID+"/review", g.req, 400, nil)
	g.req.Screenshots = false
	c := g.reviewPair(t)
	tampered := c
	tampered.DeviceInputs = map[string]string{"destination": "different"}
	g.runPair(t, tampered, 428)
	outcome := g.runPair(t, c, 200)
	require.Equal(t, "passed", outcome.Status)
	require.Equal(t, "private-browser-test-input", g.requestData.Parameters.InitialStore["note"].GetStringValue())
	require.Len(t, g.requestData.Parameters.InitialStore, 1)
	for _, path := range []string{"release-runs", "release-runs/" + outcome.ID, "runs/" + outcome.RunID, "programs", "origins"} {
		raw := g.request(t, "GET", path, nil, 200, nil)
		for _, value := range []string{"private-browser-test-input", "private-native-test-input", "private-capability", "private provider detail", c.Scope, c.Approval.Signature} {
			require.NotContains(t, raw, value, path)
		}
	}
}

func TestReleaseEphemeralPhoneInputMayAppearInBrowser(t *testing.T) {
	g := releaseSetup(t, true)
	phone := program{Name: "Phone", Kind: "device", Definition: json.RawMessage(textDoc)}
	g.request(t, "POST", "programs", phone, 200, &phone)
	g.check.Device.ID = phone.ID
	g.saveCheck(t)
	g.req.DeviceInputs = map[string]string{"destination": "private-native-test-input"}
	g.req.Screenshots = true
	g.request(t, "POST", "releases/"+g.check.ID+"/review", g.req, 400, nil)
	g.req.Screenshots = false
	result := g.runPair(t, g.reviewPair(t), 200)
	require.Equal(t, "passed", result.Status)
	require.Empty(t, g.requestData.Parameters.InitialStore)
}

func TestReleaseCancelDuplicateAndErasure(t *testing.T) {
	g := releaseSetup(t, false)
	g.waiting = make(chan struct{})
	g.continueRun = make(chan struct{})
	c := g.reviewPair(t)
	filter := "release-runs?id=" + c.Approval.ID
	require.JSONEq(t, `{"runs":[]}`, g.request(t, "GET", filter, nil, 200, nil))
	raw, _ := json.Marshal(c)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/workbench/releases/"+g.check.ID+"/run", bytes.NewReader(raw)))
	}()
	select {
	case <-g.waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("browser was not reached")
	}
	path := "release-runs/" + c.Approval.ID
	require.Contains(t, g.request(t, "GET", filter, nil, 200, nil), c.Approval.ID)
	require.JSONEq(t, `{"runs":[]}`, g.request(t, "GET", "release-runs?id="+uuid.NewString(), nil, 200, nil))
	require.Equal(t, "running", g.runPair(t, c, 200).Status)
	g.request(t, "DELETE", path, nil, 409, nil)
	g.request(t, "DELETE", "releases/"+g.check.ID+"?version=1", nil, 409, nil)
	g.request(t, "POST", path+"/stop", nil, 200, nil)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not interrupt execution")
	}
	require.Equal(t, 200, w.Code, w.Body.String())
	var outcome releaseRun
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &outcome))
	require.Equal(t, "cancelled", outcome.Status)
	require.Equal(t, "skipped", outcome.DeviceStatus)
	require.EqualValues(t, 1, g.stops.Load())
	require.EqualValues(t, 1, g.closed.Load())
	require.EqualValues(t, 0, g.native.Load())
	g.request(t, "DELETE", path, nil, 200, nil)
	g.runPair(t, c, 428)
	require.EqualValues(t, 1, g.opened.Load())
}

func TestReleaseRestartExpiryAndEvidenceRetirement(t *testing.T) {
	g := releaseSetup(t, true)
	storage := "file:" + filepath.Join(t.TempDir(), "releases.db") + "?_pragma=foreign_keys(ON)"
	g.fixture = setupStorage(t, storage)
	g.now = g.clock.Now
	g.browser = g
	g.guest = func(owner, id string) (guestRunner, bool) { return g, true }
	// Create content in this pool and keep both exact references.
	for _, kind := range []string{"device", "browser"} {
		p := program{Kind: kind, Name: kind, Definition: json.RawMessage(`{"steps":[{"id":"home","kind":"key","target":"KEYCODE_HOME"}]}`)}
		if kind == "browser" {
			p.Definition = json.RawMessage(`{"nodes":[{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"http://localhost:4567/"}}}]}`)
		}
		g.request(t, "POST", "programs", p, 200, &p)
		if kind == "browser" {
			g.check.Browser.ID = p.ID
		} else {
			g.check.Device.ID = p.ID
		}
	}
	g.check.ID, g.check.Version = "", 0
	g.saveCheck(t)
	c := g.reviewPair(t)
	run := g.runPair(t, c, 200)
	require.Equal(t, "passed", run.Status)
	reopened := setupStorage(t, storage)
	reopened.now = g.clock.Now
	reopened.browser = g
	var detail releaseRun
	reopened.request(t, "GET", "release-runs/"+run.ID, nil, 200, &detail)
	require.Equal(t, run, detail)
	reopened.request(t, "POST", "releases/"+g.check.ID+"/run", c, 428, nil)
	// Simulate a lost or truncated native summary. A browser result alone can
	// never recover a green handoff.
	for _, damaged := range []any{nil, `{`, `{}`, `{"steps":[{"id":"other","kind":"key","status":"passed","attempts":1}]}`} {
		_, err := g.db.ExecContext(t.Context(), "UPDATE workbench_runs SET summary=? WHERE id=?", damaged, run.RunID)
		require.NoError(t, err)
		var history struct{ Runs []releaseRun }
		reopened.request(t, "GET", "release-runs", nil, 200, &history)
		var lost releaseRun
		reopened.request(t, "GET", "release-runs/"+run.ID, nil, 200, &lost)
		require.Equal(t, []releaseRun{lost}, history.Runs)
		require.Equal(t, "not_evaluated", lost.Status)
		require.Equal(t, "device_incomplete", lost.Reason)
		require.Nil(t, lost.Effort)
	}
	_, err := g.db.ExecContext(t.Context(), "DELETE FROM workbench_runs WHERE id=?", run.RunID)
	require.NoError(t, err)
	reopened.request(t, "GET", "release-runs/"+run.ID, nil, 404, nil)
	g.runPair(t, c, 428)
	r2 := g.runPair(t, g.reviewPair(t), 200)
	g.req.PreviousID = r2.ID
	r3 := g.runPair(t, g.reviewPair(t), 200)
	require.Equal(t, r2.ID, r3.PreviousID)
	_, err = g.db.ExecContext(t.Context(), `CREATE TABLE executions(id TEXT PRIMARY KEY);`+BrowserRetentionSchema())
	require.NoError(t, err)
	_, err = g.db.ExecContext(t.Context(), `INSERT INTO executions VALUES (?)`, r2.ExecutionID)
	require.NoError(t, err)
	_, err = g.db.ExecContext(t.Context(), `DELETE FROM executions WHERE id=?`, r2.ExecutionID)
	require.NoError(t, err)
	reopened.request(t, "GET", "release-runs/"+r2.ID, nil, 404, nil)
	require.NotContains(t, reopened.request(t, "GET", "release-runs/"+r3.ID, nil, 200, nil), r2.ID)
	reopened.request(t, "GET", "runs/"+r2.RunID, nil, 200, nil)
	_, err = g.db.ExecContext(t.Context(), "UPDATE workbench_release_runs SET status='running',device_status='running',finished_at=NULL WHERE id=?", r3.ID)
	require.NoError(t, err)
	g.clock.Advance(4 * time.Minute)
	raw := reopened.request(t, "GET", "release-runs/"+r3.ID, nil, 200, nil)
	require.Contains(t, raw, "expired")
	g.clock.Advance(31 * 24 * time.Hour)
	require.NoError(t, reopened.expireReleases(t.Context(), g.now()))
	reopened.request(t, "GET", "release-runs/"+r3.ID, nil, 404, nil)
	reopened.request(t, "GET", "runs/"+r3.RunID, nil, 200, nil)
	require.EqualValues(t, 3, g.native.Load())
}

func TestReleaseRejectsRetriedAndUnreviewableSteps(t *testing.T) {
	g := releaseSetup(t, false)
	for _, definition := range []string{
		`{"retry_budget":1,"steps":[{"kind":"key","id":"home","target":"KEYCODE_HOME"}]}`,
		`{"steps":[{"kind":"tap","id":"touch","arguments":{"x":0.5,"y":0.1}}]}`,
		`{"steps":[{"kind":"semantic-assert","id":"check","target":"State","arguments":{"expected":""}}]}`,
		`{"steps":[{"kind":"semantic-assert","id":"check","target":"State","arguments":{"selected":false}}]}`,
		`{"steps":[{"kind":"clear-data","id":"erase","target":"com.example"}]}`,
		`{"steps":[{"kind":"text","id":"empty"}]}`,
	} {
		p := program{Kind: "device", Name: "Denied", Definition: json.RawMessage(definition)}
		g.request(t, "POST", "programs", p, 200, &p)
		bad := g.check
		bad.Device.ID = p.ID
		g.request(t, "PUT", "releases", bad, 400, nil)
	}
	for _, setting := range []string{`"continueOnError":true`, `"resilience":{"maxAttempts":2}`} {
		p := program{Kind: "browser", Name: "Denied", Definition: json.RawMessage(strings.Replace(`{"nodes":[{"id":"open","executionSettings":{SETTING},"action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"http://localhost:4567/"}}}]}`, "SETTING", setting, 1))}
		g.request(t, "POST", "programs", p, 200, &p)
		bad := g.check
		bad.Browser.ID = p.ID
		g.request(t, "PUT", "releases", bad, 400, nil)
	}
	require.Zero(t, g.leaseCount.Load())
}
