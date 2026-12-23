package studio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabWorkflow(t *testing.T) {
	st, ctx := newTestStudio(t)
	root := t.TempDir()
	t.Setenv("WEB_STUDIO_REPO_ROOT", root)
	dist := filepath.Join(root, "scenarios/web-studio/ui/dist/library")
	writeFixture(t, dist, "catalog.json", `[{"id":"chalk","type":"Styles","name":"Chalk","revision":"a","details":["rough"],"specimens":[{"path":"library/chalk.svg","revision":"d7c504f08890fcc37192476c4e43aa745d2e8b0580cc5b29360d82cd4ea7f3b5"}]},{"id":"basic","type":"Kits","revision":"c","details":["form"]}]`)
	writeFixture(t, dist, "chalk.svg", `<svg viewBox="0 0 5 5"><path d="M1 1"/></svg>`)
	handler := st.Handler()
	call := func(method, path, body string, code int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/lab"+path, strings.NewReader(body)))
		if rec.Code != code {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	call("POST", "/reviews", `{"kind":"Styles","id":"chalk","verdict":"Keep"}`, 400)
	call("POST", "/reviews", `{"kind":"Styles","id":"chalk","verdict":"revise","note":"lighter","revision":"d7c504f08890fcc37192476c4e43aa745d2e8b0580cc5b29360d82cd4ea7f3b5","specimenId":"folio:chalk:0"}`, 200)
	call("PUT", "/schedule", `{"enabled":true,"intervalHours":2,"batchSize":1}`, 200)
	request := `{"resources":[{"kind":"Styles","id":"chalk","revision":"a"}]}`
	if out := call("POST", "/jobs", request, 200); strings.Count(out, `"status":"queued"`) != 1 {
		t.Fatal(out)
	}
	var job labJob
	if err := json.Unmarshal([]byte(call("POST", "/claim", `{"agent":"A"}`, 200)), &job); err != nil {
		t.Fatal(err)
	}
	if job.Status != "claimed" || labFailed(job.Checks) || !strings.Contains(job.Prompt, "lighter") {
		t.Fatalf("%+v", job)
	}
	call("POST", "/claim", `{"agent":"B"}`, 404)
	path := "/jobs/" + job.ID + "/complete"
	call("POST", path, `{"agent":"B","url":"/evidence","note":"ok"}`, 400)
	call("POST", path, `{"agent":"A","url":"javascript:void()","note":"ok"}`, 400)
	call("POST", path, `{"agent":"A","url":"/evidence","note":"ok"}`, 200)
	writeFixture(t, dist, "chalk.svg", "broken")
	if out := call("POST", "/jobs", request, 200); !strings.Contains(out, "Regression since "+job.ID) {
		t.Fatal(out)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE lab_schedule SET payload=json_set(payload,'$.nextRun','')`); err != nil {
		t.Fatal(err)
	}
	if err := st.labTick(ctx); err != nil {
		t.Fatal(err)
	}
	if out := call("GET", "", "", 200); !strings.Contains(out, `"resourceId":"basic"`) {
		t.Fatal(out)
	}
	call("PUT", "/schedule", `{"enabled":false}`, 200)
	if err := json.Unmarshal([]byte(call("POST", "/claim", `{"agent":"A"}`, 200)), &job); err != nil {
		t.Fatal(err)
	}
	result := call("POST", "/jobs/"+job.ID+"/complete", `{"agent":"A","model":"artist","executionId":"run-2","html":"<h1>Study</h1>","note":"Observed"}`, 200)
	if !strings.Contains(result, "artist") || !strings.Contains(result, "run-2") {
		t.Fatal(result)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/lab/jobs/"+job.ID+"/artifact", nil))
	if rec.Code != 200 || rec.Body.String() != "<h1>Study</h1>" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatal(rec)
	}

	var count int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM works").Scan(&count); err != nil || count != 0 {
		t.Fatalf("works %d %v", count, err)
	}
}

// Exercise real generated assets when running against a built checkout.
func TestLabBuiltCatalog(t *testing.T) {
	dist := filepath.Join(repoRootFromCwd(), "scenarios/web-studio/ui/dist")
	data, err := os.ReadFile(filepath.Join(dist, "library/catalog.json"))
	if os.IsNotExist(err) {
		t.Skip("Folio has not been built")
	}
	if err != nil {
		t.Fatal(err)
	}
	var records []labRecord
	if err = json.Unmarshal(data, &records); err != nil || len(records) == 0 {
		t.Fatalf("empty or invalid catalog: %v", err)
	}
	for _, r := range records {
		checks := labChecks(dist, r, labResource{Revision: r.Revision}, true)
		if labFailed(checks) {
			t.Errorf("%s %s: %v", r.Type, r.ID, checks)
		}
	}
	t.Logf("%d resources", len(records))
}
