package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDirectoryChecks(t *testing.T) {
	t.Setenv("API_LIBRARY_SOURCE_CHECKS", "on")
	env := setupTestEnvironment(t)
	checks := directoryChecks()
	checks.Base.DB = env.DB
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	checks.Base.Now = func() time.Time { return now }
	calls := 0
	checks.Base.Transport = rateTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if len(r.Header) != 1 || r.Method != "GET" || r.URL.RawQuery != "" {
			t.Fatal("unexpected outbound request")
		}
		body := "[]"
		switch r.URL.Host {
		case "raw.githubusercontent.com":
			if calls == 1 {
				body = `[{"id":"private-marker","website":"https://example.com"}]`
			}
		case "api.apis.guru":
			body = `{"abc":{"preferred":"v1","versions":{"v1":{"swaggerUrl":"https://api.apis.guru/v2/specs/abc"}}}}`
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	read := func(want ...string) {
		t.Helper()
		w := httptest.NewRecorder()
		checks.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/integration-sources?q=secret", nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), "private-marker") {
			t.Fatal(w.Body.String())
		}
		for _, s := range want {
			if !strings.Contains(w.Body.String(), s) {
				t.Fatal(s, w.Body.String())
			}
		}
	}
	read(`"comparison":"unknown"`, `"status":"pending"`)
	for _, job := range checks.Jobs() {
		if err := job.RefreshIfDue(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	read(`"status":"current"`, `"comparison":"changed"`, `"entries":1`, `"entries":89`, `"entries":2529`)
	now = now.Add(24 * time.Hour)
	if checks.Jobs()[0].RefreshIfDue(t.Context()) == nil {
		t.Fatal("accepted empty source")
	}
	read(`"status":"failed"`, `"status":"stale"`, `"comparison":"changed"`)
	checks.Base.Disabled = true
	read(`"status":"disabled"`)
	if calls != 3 {
		t.Fatal(calls)
	}
}
