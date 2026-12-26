package control

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
)

func TestComponentActionPostsDeclaredActionAndPrintsOutcome(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/components/adb/actions/repair.adb" {
			t.Fatalf("request = %s %s, want POST /api/v1/components/adb/actions/repair.adb", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		if strings.TrimSpace(string(body)) != "{}" {
			t.Fatalf("body = %q, want empty JSON object", string(body))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"component":"adb","action_id":"repair.adb","status":"installed","message":"verified and installed from the pinned artifact"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var action cliapp.Command
	for _, candidate := range StrategyGroup(core).Subcommands {
		if candidate.Name == "component-action" {
			action = candidate
			break
		}
	}
	if action.RunCtx == nil {
		t.Fatal("component-action command has no handler")
	}
	var stdout bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(action.Args, []string{"adb", "repair.adb", "--json"}, core, &stdout, &stdout)
	if err != nil {
		t.Fatalf("parse args: %v", err)
	}
	if err := action.RunCtx(ctx); err != nil {
		t.Fatalf("component-action: %v", err)
	}
	var outcome struct {
		Component string `json:"component"`
		ActionID  string `json:"action_id"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &outcome); err != nil {
		t.Fatalf("decode output %q: %v", stdout.String(), err)
	}
	if outcome.Component != "adb" || outcome.ActionID != "repair.adb" || outcome.Status != "installed" {
		t.Fatalf("outcome = %+v, want installed repair.adb", outcome)
	}
}
