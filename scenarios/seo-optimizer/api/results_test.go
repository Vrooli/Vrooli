package main

import (
	"context"
	"seo-optimizer-api/internal/testutil"

	"net/http/httptest"

	"strings"
	"testing"
	"time"

	"seo-optimizer-api/internal/workspace"
)

// Run with disposable PostgreSQL owner and client DSNs.
// Use a schema private to this test, including its migration ledger.
// [REQ:SEO-MEASUREMENT]
func TestMeasurementWorkspace(t *testing.T) {
	db := testutil.Workspace(t)
	var err error
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	original := workspaceAccessPolicy
	defer func() { workspaceAccessPolicy = original }()
	workspaceAccessPolicy, err = accessPolicy(func(string) string { return "" })
	check(err)
	p, err := workspace.Create(ctx, db, "trusted-device", workspace.Project{Name: "Test", URL: "https://example.org/", Goal: "Call"})
	check(err)
	api := resultsAPI{db: db}
	call := func(method, action, body string, code int, want string) {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost/api/measurement/"+action+"?project="+p.ID, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:20000"
		w := httptest.NewRecorder()
		api.handle(w, r)
		if w.Code != code || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s got %d %s want %d %s", action, w.Code, w.Body, code, want)
		}
	}
	payload := `{"csv":"Date,Clicks,Impressions\n2026-01-01,3,10","revision":0,"projectRevision":1,"preview":true}`
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GSC_TOKEN_FILE", "")
	t.Setenv("GSC_SERVICE_ACCOUNT_FILE", "")
	call("GET", "provider", "", 200, `"properties":["https://example.org/","sc-domain:example.org"]`)
	call("POST", "collect", `{"desktopProperty":"https://other.example/","revision":0,"projectRevision":1}`, 502, "could not verify")
	call("POST", "provider", `{"provider":"fixture-v1"}`, 405, "Method")
	call("POST", "import", payload, 200, `"replaced":0`)
	call("GET", "summary", "", 200, `"days":[]`)
	payload = strings.ReplaceAll(payload, "true", "false")
	call("POST", "import", payload, 200, `"days":1`)
	call("POST", "import", payload, 409, "changed")
	call("GET", "summary", "", 200, `"clicks":3`)
	newURL := "https://example.net/"
	_, err = workspace.Change(ctx, db, "trusted-device", p.ID, "update", workspace.Changes{URL: &newURL, Revision: 1}, nil)
	check(err)
	call("GET", "summary", "", 200, `"days":[]`)
	call("POST", "import", payload, 409, "changed")
}
