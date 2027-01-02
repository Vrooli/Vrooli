package authorization

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

// [REQ:SEC-CLI-AUTH-001]
func TestAuthorizationShowAndSetRoundTrip(t *testing.T) {
	var lastMethod, lastPath string
	var putBody map[string]string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath = r.Method, r.URL.Path
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings/authorization":
			_, _ = io.WriteString(w, `{"mode":"strict","source":"default","modes":["strict","open"],"open_mode_available":true}`)
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/settings/authorization":
			_ = json.Unmarshal(body, &putBody)
			_, _ = io.WriteString(w, `{"mode":"open","source":"settings","modes":["strict","open"],"open_mode_available":true}`)
		default:
			http.NotFound(w, r)
		}
	})
	server := cliapptest.NewHTTPServer(t, handler)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := runShow(core, []string{"--json"}); err != nil {
		t.Fatalf("authorization show: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/api/v1/settings/authorization" {
		t.Fatalf("show request = %s %s", lastMethod, lastPath)
	}

	if err := runSet(core, []string{"open", "--json"}); err != nil {
		t.Fatalf("authorization set open: %v", err)
	}
	if lastMethod != http.MethodPut || putBody["mode"] != "open" {
		t.Fatalf("set request = %s body %v", lastMethod, putBody)
	}

	if err := runSet(core, []string{"unlocked", "--json"}); err == nil {
		t.Fatal("an unknown mode must be rejected before any request")
	}
}
