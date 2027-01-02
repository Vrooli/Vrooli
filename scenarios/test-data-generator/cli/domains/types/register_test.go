package types

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestRunListSortsDefinitionsAndReportsFields(t *testing.T) {
	server := cliapptest.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/types" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"definitions":{"user":{"description":"Person","fields":["name","email"]},"company":{"fields":["name"]}}}}`))
	}))
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "test-data-generator", Version: "1.0.0", DefaultAPIBase: server.URL,
		APIPrefix: "/api", AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp() error: %v", err)
	}
	app.APIOverride = server.URL

	var report cliapp.ListReport
	stdout := cliapptest.CaptureStdout(t, func() error {
		return runList(app, []string{"--json"})
	})
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("report JSON: %v; stdout=%s", err, stdout)
	}
	if !reflect.DeepEqual(report.Summary, []string{"Available data types: 2"}) {
		t.Fatalf("summary = %#v", report.Summary)
	}
	want := []string{"company [fields: name]", "user: Person [fields: name, email]"}
	if !reflect.DeepEqual(report.Results, want) {
		t.Fatalf("results = %#v, want %#v", report.Results, want)
	}
}
