package checkup

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

// [REQ:SEC-CHECKUP-002]
func TestCheckupRun(t *testing.T) {
	var lastMethod, lastPath string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/vaults/personal/checkup" {
			_, _ = io.WriteString(w, `{"scanned":3,"breach_check":"checked","breached_passwords":["a"],"digest":"must-never-appear","reused_passwords":[{"item_ids":["a","b"],"count":2}],"old_passwords":["c"]}`)
			return
		}
		http.NotFound(w, r)
	})
	server := cliapptest.NewHTTPServer(t, handler)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}

	result := cliapptest.CaptureStdout(t, func() error { return runCheckup(core, []string{"--json"}) })
	if !strings.Contains(result, "breached_passwords") || !strings.Contains(result, "checked") || strings.Contains(result, "must-never-appear") {
		t.Fatal("unexpected Checkup JSON")
	}
	summary := cliapptest.CaptureStdout(t, func() error { return runCheckup(core, nil) })
	if !strings.Contains(summary, "Local breach list matches: 1") {
		t.Fatal("missing breach count")
	}
	if lastMethod != http.MethodGet || lastPath != "/api/v1/vaults/personal/checkup" {
		t.Fatalf("checkup request = %s %s", lastMethod, lastPath)
	}
}
