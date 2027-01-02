package main

import (
	"encoding/json"
	"github.com/vrooli/cli-core/cliutil"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResumeFromFailedUsesSourceOnly(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		var m map[string]any
		if r.Method != "POST" || r.URL.Path != "/api/v1/runs/resume-from-failed" || json.NewDecoder(r.Body).Decode(&m) != nil || len(m) != n || (n == 2 && m["customContext"] != "local only") || m["runId"] != id {
			t.Error("bad recovery request")
		}
		w.Write([]byte(`{"run":{"id":"22222222-2222-4222-8222-222222222222"}}`))
	}))
	defer srv.Close()
	api := cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions { return cliutil.APIBaseOptions{DefaultBase: srv.URL} }, nil)
	a := &App{services: NewServices(api)}
	if err := a.cmdRun([]string{"resume-from-failed", "invalid"}); err == nil {
		t.Fatal("invalid id")
	}
	if err := a.cmdRun([]string{"resume-from-failed", id, "--json"}); err != nil || n != 1 {
		t.Fatal(err, n)
	}
	if err := a.cmdRun([]string{"resume-from-failed", id, "--context", "local only"}); err != nil || n != 2 {
		t.Fatal(err, n)
	}
}
