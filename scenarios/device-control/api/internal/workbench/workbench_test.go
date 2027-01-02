package workbench

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	_ "modernc.org/sqlite"
)

type fixture struct {
	*service
	handler  http.Handler
	calls    int
	nowAt    time.Time
	owner    string
	allowed  bool
	received execution.Flow
}

func (f *fixture) Validate(_ context.Context, _ execution.Flow, device string) execution.GapReport {
	if device == "offline" {
		return execution.GapReport{Gaps: []string{"offline"}}
	}
	return execution.GapReport{Runnable: true}
}
func (f *fixture) RunWithLeaseConfirmed(_ context.Context, flow execution.Flow, device, actor, lease string, confirmed bool) (execution.RunResult, error) {
	f.calls++
	f.received = flow
	if device != "test-target" || actor != "workbench:mine" || !confirmed || lease != "" {
		return execution.RunResult{}, context.Canceled
	}
	return execution.RunResult{RunID: "receipt", Disposition: "passed", Chapters: []execution.Chapter{{ID: "write", Disposition: "passed", Message: "private diagnostics"}}}, nil
}

func setup(t *testing.T) *fixture {
	t.Helper()
	return setupStorage(t, filepath.Join(t.TempDir(), "workbench.db"))
}

func setupStorage(t *testing.T, dsn string) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	f := &fixture{nowAt: time.Now(), owner: "mine", allowed: true}
	f.service = &service{db: db, device: func(_, _ string) (DeviceRunner, bool) { return f, true }, catalog: &catalogIndex{root: t.TempDir()}, reviewKey: newReviewKey(),
		authorize: func(*http.Request) (string, bool) { return f.owner, f.allowed }, now: func() time.Time { return f.nowAt }}
	router := mux.NewRouter()
	f.module().Mount(router)
	f.handler = router
	return f
}
func (f *fixture) request(t *testing.T, method, path string, body any, status int, dst any) string {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	r := httptest.NewRequest(method, "/api/v1/workbench/"+path, bytes.NewReader(data))
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	require.Equal(t, status, w.Code, w.Body.String())
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	if dst != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), dst))
	}
	return w.Body.String()
}

const textDoc = `{"steps":[{"id":"write","kind":"text","target":"{{destination}}"}]}`

func (f *fixture) create(t *testing.T) program {
	t.Helper()
	p := program{Kind: "device", Name: "Journey", DeviceID: "test-target", Definition: json.RawMessage(textDoc)}
	f.request(t, "POST", "programs", p, 200, &p)
	require.Equal(t, 1, p.Version)
	require.NotEmpty(t, p.ID)
	return p
}
func TestOwnerIsolationRevisionConflictAndHistory(t *testing.T) { // [REQ:DVC-P0-025]
	f := setup(t)
	f.allowed = false
	f.request(t, "GET", "programs", nil, 403, nil)
	f.request(t, "POST", "programs", nil, 403, nil)
	f.allowed = true
	p := f.create(t)
	p.Name = "Updated program"
	var updated program
	f.request(t, "POST", "programs", p, 200, &updated)
	require.Equal(t, 2, updated.Version)
	f.request(t, "POST", "programs", p, 409, nil)
	b := bookmark{"draft:" + p.ID, "QA/Mobile", true}
	f.request(t, "PUT", "bookmark", b, 200, nil)
	var library struct {
		Programs  []program
		Bookmarks []bookmark
	}
	f.request(t, "GET", "programs", nil, 200, &library)
	require.Len(t, library.Programs, 1)
	require.Nil(t, library.Programs[0].Definition)
	require.Equal(t, []bookmark{b}, library.Bookmarks)
	var snapshot struct {
		Program program
		History []program
	}
	f.request(t, "GET", "programs/"+p.ID+"?version=1", nil, 200, &snapshot)
	require.Len(t, snapshot.History, 2)
	require.Equal(t, "Journey", snapshot.Program.Name)
	f.owner = "other"
	f.request(t, "GET", "programs/"+p.ID, nil, 404, nil)
	f.request(t, "POST", "programs", p, 409, nil)
	f.request(t, "GET", "programs", nil, 200, &library)
	require.Empty(t, library.Programs)
	require.Empty(t, library.Bookmarks)
}

func TestDeviceReviewIsBoundToOneImmutableLaunch(t *testing.T) {
	f := setup(t)
	p := f.create(t)
	path := "programs/" + p.ID
	req := launch{DeviceID: p.DeviceID, Version: p.Version, Inputs: map[string]string{"destination": "runtime-only"}}
	var reviewed struct{ Approval approval }
	f.request(t, "POST", path+"/review", req, 200, &reviewed)
	require.NotEmpty(t, reviewed.Approval.ID)
	require.Zero(t, f.calls)
	confirm := confirmation{launch: req, Approval: reviewed.Approval, Confirmed: true}
	for _, change := range []func(*confirmation){
		func(c *confirmation) { c.Confirmed = false }, func(c *confirmation) { c.DeviceID = "other" },
		func(c *confirmation) { c.Version++ }, func(c *confirmation) { c.Inputs = map[string]string{"destination": "edited"} },
		func(c *confirmation) { c.Approval.ID = "replacement" },
	} {
		altered := confirm
		change(&altered)
		f.request(t, "POST", path+"/run", altered, 428, nil)
	}
	f.owner = "other"
	f.request(t, "POST", path+"/run", confirm, 428, nil)
	f.owner = "mine"
	require.Zero(t, f.calls)
	var outcome run
	for range 2 {
		body := f.request(t, "POST", path+"/run", confirm, 200, &outcome)
		require.Equal(t, "passed", outcome.Status)
		require.NotContains(t, body, "runtime-only")
		require.NotContains(t, body, "private diagnostics")
	}
	require.Equal(t, "runtime-only", f.received.Steps[0].Target)
	require.Equal(t, 1, f.calls)
	f.nowAt = f.nowAt.Add(6 * time.Minute)
	f.request(t, "POST", path+"/run", confirm, 428, nil)
	require.Contains(t, f.request(t, "GET", "runs", nil, 200, nil), "receipt")
	require.NotContains(t, f.request(t, "GET", "runs/"+outcome.ID, nil, 200, nil), "runtime-only")
	f.owner = "other"
	f.request(t, "GET", "runs/"+outcome.ID, nil, 404, nil)
	require.NotContains(t, f.request(t, "GET", "runs", nil, 200, nil), "receipt")
}
func TestPrivateNativeTargetIsResolvedForEveryReviewAndDispatch(t *testing.T) {
	f := setup(t)
	selected := &fixture{}
	active := true
	f.device = func(owner, target string) (DeviceRunner, bool) {
		if !active || owner != "mine" || target != "test-target" {
			return nil, false
		}
		return selected, true
	}
	p := f.create(t)
	path := "programs/" + p.ID
	req := launch{DeviceID: p.DeviceID, Version: p.Version, Inputs: map[string]string{"destination": "transient"}}
	var reviewed struct{ Approval approval }
	foreign := req
	foreign.DeviceID = "other"
	f.request(t, "POST", path+"/review", foreign, 404, nil)
	f.request(t, "POST", path+"/review", req, 200, &reviewed)
	confirm := confirmation{launch: req, Approval: reviewed.Approval, Confirmed: true}
	active = false
	f.request(t, "POST", path+"/run", confirm, 404, nil)
	f.request(t, "GET", "runs/"+reviewed.Approval.ID, nil, 404, nil)
	require.Zero(t, selected.calls)
	active = true
	var got run
	f.request(t, "POST", path+"/run", confirm, 200, &got)
	require.Equal(t, "passed", got.Status)
	require.Equal(t, 1, selected.calls)
	require.Zero(t, f.calls)
	active = false
	prior := f.request(t, "POST", path+"/run", confirm, 200, &got)
	require.Equal(t, "passed", got.Status)
	require.NotContains(t, prior, "transient")
	require.Equal(t, 1, selected.calls)
	f.owner = "other"
	f.request(t, "GET", "runs/"+reviewed.Approval.ID, nil, 404, nil)
}

func TestPrivateContentAndUnsupportedDispatchFailClosed(t *testing.T) {
	f := setup(t)
	for _, doc := range []string{
		`{"steps":[{"id":"a","kind":"text","target":"literal"}]}`,
		`{"steps":[{"id":"a","kind":"clipboard-read"}]}`,
		`{"steps":[],"allow_unredacted_capture":true}`,
		`{"steps":[{"id":"a"},{"id":"a"}]}`,
		`{"steps":[{"id":"a","kind":"controller","arguments":{"buttons":["HOME"],"duration_ms":10001}}]}`,
		`{"steps":[{"id":"a","kind":"controller","arguments":{"buttons":["HOME"],"duration_ms":1000},"timeout_ms":1000}]}`,
		`{"steps":[{"id":"a","kind":"controller","arguments":{"buttons":["HOME"],"duration_ms":60}}],"retry_budget":1}`,
		`{"steps":[{"id":"a","kind":"controller","arguments":{"axes":[{"name":"x","value":1.25}],"duration_ms":120}}]}`,
	} {
		f.request(t, "POST", "programs", program{Kind: "device", Name: "Unsafe", Definition: json.RawMessage(doc)}, 400, nil)
	}
	p := f.create(t)
	req := launch{DeviceID: "offline", Version: p.Version, Inputs: map[string]string{"destination": "value"}}
	body := f.request(t, "POST", "programs/"+p.ID+"/review", req, 200, nil)
	require.NotContains(t, body, "approval")
	req.Inputs = nil
	f.request(t, "POST", "programs/"+p.ID+"/review", req, 400, nil)
	_, status := summarize(nil, execution.RunResult{RunID: "empty", Disposition: "passed"}, nil)
	require.Equal(t, "not_evaluated", status)
	require.Zero(t, f.calls)
}
func TestBrowserDraftKeepsGraphAndStrictlyDecodes(t *testing.T) {
	f := setup(t)
	graph := json.RawMessage(`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.invalid"}}},{"id":"b","action":{"type":"ACTION_TYPE_WAIT","wait":{"durationMs":500}}}],"edges":[{"id":"path","source":"a","target":"b","sourceHandle":"success"}]}`)
	var p program
	f.request(t, "POST", "programs", program{Kind: "browser", Name: "Browser", Definition: graph}, 200, &p)
	require.JSONEq(t, string(graph), string(p.Definition))
	require.Equal(t, 2, p.StepCount)
	for _, doc := range []string{`{"unknown":true}`, `{"nodes":[{"id":"a","action":{"input":{"isSensitive":true,"value":"literal"}}}]}`} {
		f.request(t, "POST", "programs", program{Kind: "browser", Name: "Browser", Definition: json.RawMessage(doc)}, 400, nil)
	}
	f.request(t, "POST", "programs/"+p.ID+"/review", launch{DeviceID: "test-target", Version: p.Version}, 400, nil)
}

func TestIndexedSourcesAreReadOnlyAndBoundToScan(t *testing.T) { // [REQ:DVC-P0-025]
	f := setup(t)
	dir := filepath.Join(f.catalog.root, "example", "bas", "cases")
	require.NoError(t, os.MkdirAll(dir, 0700))
	file := filepath.Join(dir, "check.json")
	doc := []byte(`{"metadata":{"name":"Inspect","execution_mode":"EXECUTION_MODE_OBSERVER"},"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":5}}}]}`)
	require.NoError(t, os.WriteFile(file, doc, 0600))
	var index catalogSnapshot
	f.request(t, "GET", "catalog", nil, 200, &index)
	require.Len(t, index.Assets, 1)
	item := index.Assets[0]
	require.True(t, item.Eligible)
	body := f.request(t, "GET", "catalog/"+item.ID, nil, 200, nil)
	require.Contains(t, body, "durationMs")
	f.request(t, "GET", "catalog/not-indexed", nil, 404, nil)
	require.NoError(t, os.WriteFile(file, []byte(`{"nodes":[]}`), 0600))
	f.request(t, "GET", "catalog/"+item.ID, nil, 409, nil)
	f.request(t, "GET", "catalog?refresh=1", nil, 200, &index)
	require.False(t, index.Assets[0].Eligible)
	require.NotContains(t, f.request(t, "GET", "catalog/"+item.ID, nil, 200, nil), "project_root")
}

func BenchmarkScenarioCatalog(b *testing.B) {
	index := newCatalog()
	for b.Loop() {
		snap, err := index.load(b.Context(), time.Now(), true)
		require.NoError(b, err)
		eligible := 0
		for _, item := range snap.Assets {
			if item.Eligible {
				eligible++
			}
		}
		b.ReportMetric(float64(len(snap.Assets)), "assets")
		b.ReportMetric(float64(eligible), "observer")
		b.ReportMetric(float64(len(snap.Unavailable)), "unavailable")
		if len(snap.Unavailable) > 0 {
			b.Logf("Unavailable scenario indexes %v", snap.Unavailable)
		}
	}
}

func TestUnauthenticatedWorkbenchCannotTrustCallerHeaders(t *testing.T) {
	router := mux.NewRouter()
	Module(nil, nil, nil, authn.Config{}).Mount(router)
	for _, r := range routes {
		req := httptest.NewRequest(r.method, "/api/v1/workbench"+r.path, nil)
		req.Header.Set("X-Surface-Client", "studio")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("X-Surface-Owner", "pretend-owner")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, 403, w.Code, r.id)
		require.Contains(t, w.Body.String(), "owner_required")
	}
}

func TestConcurrentConfirmationDispatchesOnlyOnce(t *testing.T) { // [REQ:DVC-P0-026]
	f := setup(t)
	p := f.create(t)
	path := "programs/" + p.ID
	req := launch{DeviceID: p.DeviceID, Version: p.Version, Inputs: map[string]string{"destination": "not-retained"}}
	var reviewed struct{ Approval approval }
	f.request(t, "POST", path+"/review", req, 200, &reviewed)
	body, err := json.Marshal(confirmation{launch: req, Approval: reviewed.Approval, Confirmed: true})
	require.NoError(t, err)
	const count = 12
	responses := make(chan *httptest.ResponseRecorder, count)
	for range count {
		go func() {
			w := httptest.NewRecorder()
			f.handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/workbench/"+path+"/run", bytes.NewReader(body)))
			responses <- w
		}()
	}
	for range count {
		w := <-responses
		require.Equal(t, 200, w.Code)
		require.NotContains(t, w.Body.String(), "not-retained")
		var receipt run
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &receipt))
		require.Equal(t, reviewed.Approval.ID, receipt.ID)
	}
	require.Equal(t, 1, f.calls)
}

func TestSummaryRequiresTheReviewedSteps(t *testing.T) {
	steps := []execution.Step{{ID: "a", Kind: "key"}, {ID: "b", Kind: "observe"}}
	outcome := execution.RunResult{RunID: "receipt", Disposition: "passed", Chapters: []execution.Chapter{{ID: "a", Disposition: "passed"}}}
	summary, status := summarize(steps, outcome, nil)
	require.Equal(t, "not_evaluated", status)
	require.Equal(t, "key", summary.Steps[0].Kind)
	outcome.Chapters = append(outcome.Chapters, execution.Chapter{ID: "b", Disposition: "failed"})
	_, status = summarize(steps, outcome, nil)
	require.Equal(t, "not_evaluated", status)
	outcome.Chapters[1].Disposition = "passed"
	_, status = summarize(steps, outcome, nil)
	require.Equal(t, "passed", status)
}

func TestBrowserOriginBoundToPrivateRevision(t *testing.T) {
	f := setup(t)
	var draft program
	f.request(t, "POST", "programs", program{Name: "Original", Kind: "browser", Definition: json.RawMessage(`{"nodes":[]}`)}, 200, &draft)
	link := origin{ExecutionID: "a66f0efb-be8a-4fba-b713-c7cbee07830d", ProgramID: draft.ID, Version: 1}
	claimed, err := f.claimBrowserRun(context.Background(), f.owner, link, nil, 0)
	require.NoError(t, err)
	require.True(t, claimed)
	draft.Name = "Changed"
	f.request(t, "POST", "programs", draft, 200, &draft)
	link.Version = 2
	claimed, err = f.claimBrowserRun(context.Background(), f.owner, link, nil, 0)
	require.NoError(t, err)
	require.False(t, claimed)
	body := f.request(t, "GET", "origins", nil, 200, nil)
	require.Contains(t, body, `"name":"Original"`)
	require.Contains(t, body, `"latest_version":2`)
	require.NotContains(t, body, "Changed")
	f.owner = "other"
	require.JSONEq(t, `{"origins":[]}`, f.request(t, "GET", "origins", nil, 200, nil))

}

func TestSuiteHandoffUsesOnlyCurrentPrivateCaseSelection(t *testing.T) {
	f := setup(t)
	for _, scenario := range []string{"one", "two"} {
		dir := filepath.Join(f.catalog.root, scenario, "bas", "cases")
		require.NoError(t, os.MkdirAll(dir, 0700))
		for _, name := range []string{"first", "second", "third", "bad;name", "comma,name"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), []byte(`{"nodes":[{"id":"a","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":5}}}]}`), 0600))
		}
	}
	var snap catalogSnapshot
	f.request(t, "GET", "catalog", nil, 200, &snap)
	ids := map[string]string{}
	for _, a := range snap.Assets {
		ids[a.Scenario+"/"+a.Path] = a.ID
	}
	first, second := ids["one/bas/cases/first.json"], ids["one/bas/cases/second.json"]
	require.NotEmpty(t, first)
	require.NotEmpty(t, second)
	item := suite{Name: "Smoke $(do-not-copy)", Scenario: "one"}
	for _, cases := range [][]string{nil, {first, first}, {first, "unknown"}, {ids["one/bas/cases/bad;name.json"]}, {ids["one/bas/cases/comma,name.json"]}, {first, ids["two/bas/cases/first.json"]}} {
		item.Cases = cases
		f.request(t, "PUT", "suites", item, 400, nil)
	}
	item.Cases = []string{second, first}
	f.request(t, "PUT", "suites", item, 200, &item)
	require.Equal(t, 1, item.Version)
	stale := item
	item.Name = "Revised"
	f.request(t, "PUT", "suites", item, 200, &item)
	f.request(t, "PUT", "suites", stale, 409, nil)
	uri := "suites/" + item.ID + "/handoff"
	f.request(t, "POST", uri, map[string]int{"version": 1}, 409, nil)
	req := map[string]int{"version": item.Version}
	body := f.request(t, "POST", uri, req, 200, nil)
	require.Contains(t, body, "workflow-health validate start-selected one --case-paths bas/cases/first.json,bas/cases/second.json --idempotency-key ")
	require.NotContains(t, body, "third")
	require.NotContains(t, body, "approval")
	var library struct {
		Suites []suite `json:"suites"`
	}
	f.request(t, "GET", "programs", nil, 200, &library)
	require.Equal(t, []suite{item}, library.Suites)
	f.owner = "other"
	f.request(t, "POST", uri, req, 404, nil)
	f.request(t, "PUT", "suites", item, 409, nil)
	require.NotContains(t, f.request(t, "GET", "programs", nil, 200, nil), "Revised")
	f.owner = "mine"
	require.NoError(t, os.Remove(filepath.Join(f.catalog.root, "one", "bas", "cases", "first.json")))
	f.request(t, "POST", uri, req, 400, nil)
}

func TestControllerReplayKeepsHoldAndRejectsStoredRetries(t *testing.T) {
	f := setupStorage(t, ":memory:")
	p := program{Kind: "device", Name: "Controller sequence", Definition: json.RawMessage(`{"steps":[{"id":"hold","kind":"controller","timeout_ms":12000,"arguments":{"buttons":["DPAD_UP","DPAD_CENTER"],"duration_ms":500}}]}`)}
	f.request(t, "POST", "programs", p, 200, &p)
	req := launch{DeviceID: "test-target", Version: 1}
	path := "programs/" + p.ID + "/review"
	f.request(t, "POST", path, req, 200, nil)
	_, err := f.db.ExecContext(context.Background(), "UPDATE workbench_revisions SET definition=? WHERE id=?", `{"steps":[{"id":"hold","kind":"controller","retry_budget":2,"arguments":{"buttons":["DPAD_UP"],"duration_ms":100}}]}`, p.ID)
	require.NoError(t, err)
	f.request(t, "POST", path, req, 400, nil)
	require.Zero(t, f.calls)
}
