package catalog

import (
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
)

func TestDisplayModelRates(t *testing.T) {
	var out strings.Builder
	if err := renderModelRates(&out, []byte(`{"status":"failed","stale":true,"fetched_at":"2026-12-01","models":[{"id":"org/model","current":{"input":"0","conditional":true},"previous":{"input":"1.23"},"change":"changed"}]}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Stale", "failed", "org/model", " 0 ", "unknown", "true", "previous", "1.23"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("%q missing in %s", want, out.String())
		}
	}
}

func TestRateCommandReadsLocalSnapshot(t *testing.T) {
	const snapshot = `{"status":"current","models":[]}`
	app := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/model-rates" || r.URL.Query().Get("q") != "org/model" || r.URL.Query().Get("changes") != "true" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(snapshot))
	}))
	var out strings.Builder
	if err := modelRates(app, []string{"org/model", "--changes", "--json"}, &out); err != nil || strings.TrimSpace(out.String()) != snapshot {
		t.Fatal(out.String(), err)
	}
}
