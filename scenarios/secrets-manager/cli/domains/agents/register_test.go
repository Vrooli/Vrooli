package agents

import (
	"io"
	"net/http"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

// [REQ:SEC-PLANET-002]
func TestAgentsListNameAndStop(t *testing.T) {
	var lastMethod, lastPath string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agents":
			_, _ = io.WriteString(w, `{"agents":[{"id":"planet:1","tool":"claude-code","project":"conversation-1","principal_id":"planet:1","name":"Echo","status":"named"}]}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/agents/planet:1/name":
			_, _ = io.WriteString(w, `{"id":"planet:1","principal_id":"planet:1","name":"Echo","status":"named"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agents/planet:1/stop":
			_, _ = io.WriteString(w, `{"id":"planet:1","principal_id":"planet:1","name":"Echo","status":"stopped"}`)
		default:
			http.NotFound(w, r)
		}
	})
	server := cliapptest.NewHTTPServer(t, handler)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := runList(core, []string{"--json"}); err != nil {
		t.Fatalf("agents list: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/api/v1/agents" {
		t.Fatalf("list request = %s %s", lastMethod, lastPath)
	}

	if err := runName(core, []string{"--json"}); err == nil {
		t.Fatal("name without --id and --name must be refused")
	}
	if err := runName(core, []string{"--id", "planet:1", "--name", "Echo", "--json"}); err != nil {
		t.Fatalf("agents name: %v", err)
	}
	if lastMethod != http.MethodPut || lastPath != "/api/v1/agents/planet:1/name" {
		t.Fatalf("name request = %s %s", lastMethod, lastPath)
	}

	if err := runStop(core, []string{"--id", "planet:1", "--json"}); err == nil {
		t.Fatal("stop without --yes must be refused")
	}
	if err := runStop(core, []string{"--id", "planet:1", "--yes", "--json"}); err != nil {
		t.Fatalf("agents stop: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/v1/agents/planet:1/stop" {
		t.Fatalf("stop request = %s %s", lastMethod, lastPath)
	}
}
