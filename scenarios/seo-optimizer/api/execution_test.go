package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"seo-optimizer-api/internal/testutil"

	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"seo-optimizer-api/internal/capture"
	ex "seo-optimizer-api/internal/execution"
	"seo-optimizer-api/internal/workspace"
)

// Uses two distinct roles on a disposable PostgreSQL database. The API role
// must neither own its tables nor have BYPASSRLS.
// [REQ:SEO-EXECUTION]
func TestExecutionPostgres(t *testing.T) {
	app := testutil.Workspace(t)
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const address = "https://unfamiliar.invalid/guide?edition=2"
	p, e := workspace.Create(ctx, app, "one", workspace.Project{Name: "Guide", URL: address})
	check(e)
	other, e := workspace.Create(ctx, app, "two", workspace.Project{Name: "Guide", URL: address})
	check(e)
	report := capture.Report{ID: uuid.NewString(), Actor: "one", ProjectID: p.ID, URL: address, Links: []capture.Link{{Href: "#files", Status: "fail"}}}
	capture.Store(&report, []byte(`<base href="/"><a href="#files">Files</a><main id="files" tabindex="-1">Find them here</main>`))
	s := &executionServer{db: app, workers: make(chan struct{}, 1)}
	call := func(action, id, actor, project string, input any, result any) error {
		data, _ := json.Marshal(input)
		method := http.MethodPost
		if input == nil {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, "/?projectId="+project, bytes.NewReader(data))
		r.SetPathValue("id", id)
		response, err := s.execute(httptest.NewRecorder(), r, actor, action)
		if err != nil {
			return err
		}
		data, err = json.Marshal(response)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, result)
	}
	var latest *ex.Batch
	check(call("read", "latest", "one", p.ID, nil, &latest))
	if latest != nil {
		t.Fatal("new project must have a null latest run")
	}
	if err := call("read", "latest", "two", p.ID, nil, &latest); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unknown project must not appear empty", err)
	}
	if err := call("read", uuid.NewString(), "one", p.ID, nil, &latest); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing batch must not appear empty", err)
	}
	brief := ex.Brief{ProjectID: p.ID, CaptureID: report.ID, Tasks: []ex.Task{{ID: "capture-navigation", Title: "Repair navigation"}}}
	var review ex.Review
	check(call("review", "", "one", p.ID, brief, &review))
	if len(review.Effects) != 3 {
		t.Fatalf("unexpected review %+v", review)
	}
	start := ex.Start{ProjectID: p.ID, ReviewID: review.ReviewID, RequestID: uuid.NewString(), Revision: review.Revision, Effects: review.Effects}
	var b ex.Batch
	check(call("start", "", "one", p.ID, start, &b))
	var replay ex.Batch
	check(call("start", "", "one", p.ID, start, &replay))
	var history []ex.Batch
	check(call("history", "", "one", p.ID, nil, &history))
	if len(history) != 1 || history[0].BatchID != b.BatchID {
		t.Fatal("history did not deduplicate start", history)
	}
	check(call("history", "", "two", other.ID, nil, &history))
	if len(history) != 0 {
		t.Fatal("history crossed workspace")
	}
	if replay.BatchID != b.BatchID {
		t.Fatal("duplicate run")
	}
	if err := call("read", b.BatchID, "two", other.ID, nil, &replay); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cross-project receipt: %v", err)
	}
	changed := start
	changed.Effects = []string{"draft"}
	if err := call("start", "", "one", p.ID, changed, &replay); !errors.Is(err, ex.ErrConflict) {
		t.Fatalf("changed replay: %v", err)
	}
	deadline := time.Now().Add(45 * time.Second)
	for b.Active() && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		check(call("read", b.BatchID, "one", p.ID, nil, &b))
	}
	t.Log(b.State, b.Items[0].State, b.Candidate.Checks)
	if b.Active() || os.Getenv("SEO_BROWSER_TEST") == "1" && b.Items[0].State != "preview_passed" {
		t.Fatal(b)
	}
	check(call("review", "", "one", p.ID, brief, &review))
	start.RequestID = uuid.NewString()
	start.ReviewID = review.ReviewID
	check(call("start", "", "one", p.ID, start, &b))
	check(call("stop", b.BatchID, "one", p.ID, map[string]string{"projectId": p.ID}, &b))
	for len(s.workers) > 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	check(call("read", b.BatchID, "one", p.ID, nil, &b))
	if b.State != "stopped" {
		t.Fatal("late completion escaped stop", b.State)
	}
}
