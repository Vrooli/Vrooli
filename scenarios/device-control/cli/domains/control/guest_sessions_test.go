package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestDeviceGuestOpenAndCloseCommandsSendReachAndLease(t *testing.T) {
	var opened, closed, status map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/routed-guests":
			opened = body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"reach_id":"reach-1","guest_id":"guest-1","serial":"GUEST123","name":"Temporary Android"}`))
		case "/api/v1/routed-guests/reach-1/close":
			closed = body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"closed":true}`))
		case "/api/v1/routed-guests/reach-1/status":
			status = body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"alive":true,"reach_id":"reach-1","guest_id":"guest-1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args []string) string {
		t.Helper()
		cmd := mediaCommand(t, core, name)
		var stdout bytes.Buffer
		ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &stdout, &stdout)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.RunCtx(ctx); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return stdout.String()
	}
	out := run("guest-open", []string{"reach-1", "--lease", "reach-token", "--actor", "control", "--json"})
	if !strings.Contains(out, "guest-1") || opened["reach_id"] != "reach-1" || opened["lease_token"] != "reach-token" || opened["actor"] != "control" {
		t.Fatalf("open out=%s request=%v", out, opened)
	}
	out = run("guest-close", []string{"reach-1", "--lease", "reach-token", "--actor", "control", "--json"})
	if !strings.Contains(out, "closed") || closed["lease_token"] != "reach-token" || closed["actor"] != "control" {
		t.Fatalf("close out=%s request=%v", out, closed)
	}
	out = run("guest-status", []string{"reach-1", "--lease", "reach-token", "--actor", "control", "--json"})
	if !strings.Contains(out, "alive") || status["lease_token"] != "reach-token" || status["actor"] != "control" {
		t.Fatalf("status out=%s request=%v", out, status)
	}
}
