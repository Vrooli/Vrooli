package agentaccess

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/agentaccess"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/agentaccess/agentaccessv1connect"

	"device-control/cli/browser/internal/appctx"
)

func browserCommands(t *testing.T, app *cliapp.ScenarioApp) map[string]cliapp.Command {
	t.Helper()
	raw, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(&appctx.Context{Core: app}, manifest)
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]cliapp.Command{}
	for _, cmd := range group.Subcommands {
		commands[cmd.Name] = cmd
	}
	return commands
}

func runBrowser(t *testing.T, app *cliapp.ScenarioApp, out io.Writer) func(string, ...string) error {
	commands := browserCommands(t, app)
	return func(name string, args ...string) error {
		t.Helper()
		cmd, ok := commands[name]
		if !ok {
			t.Fatal(name)
		}
		rc, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, app, out, io.Discard)
		if err != nil {
			return err
		}
		return cmd.RunCtx(rc)
	}
}

func TestBrowserSequenceUsesOneGrantAndPreservesPartialFailure(t *testing.T) {
	t.Setenv(identityTokenEnv, "fixture-identity")
	t.Setenv(grantReceiptEnv, "fixture-grant")
	t.Setenv("VROOLI_HOME", t.TempDir())
	count := 0
	handler := connect.NewUnaryHandler(agentaccessv1connect.BrowserSessionServiceRunTaskProcedure,
		func(ctx context.Context, r *connect.Request[sessionv1.RunTaskRequest]) (*connect.Response[sessionv1.RunTaskResponse], error) {
			count++
			if r.Header().Get("X-Agent-Identity-Token") != "fixture-identity" || r.Header().Get("X-Vrooli-Browser-Grant-Receipt") != "fixture-grant" {
				t.Error("missing authority")
			}
			if r.Msg.SessionId != "session-1" || len(r.Msg.Instructions) != 1 || r.Msg.Instructions[0].Action.GetNavigate().GetUrl() != "https://example.test" {
				t.Error("lost action or session")
			}
			return connect.NewResponse(&sessionv1.RunTaskResponse{SessionId: "session-1", Results: []*sessionv1.RunTaskActionResult{{FailureClass: "action_denied"}}}), nil
		})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "device-control-browser-sequence-test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	run := runBrowser(t, app, &out)
	path := filepath.Join(t.TempDir(), "steps.json")
	call := func(value string) error {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return run("sequence", "--session", "session-1", "--instructions-file", path)
	}
	action := `{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"https://example.test"}}`
	for _, data := range []string{"[]", `[{}]`, `[{"action":` + action + `,"approvalReceipt":"injected"}]`} {
		if err := call(data); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
	if count != 0 {
		t.Fatal("invalid requests hit broker")
	}
	err = call(`[{"action":` + action + `}]`)
	if err == nil || !strings.Contains(err.Error(), "stopped early") || !strings.Contains(out.String(), "action_denied") || count != 1 {
		t.Fatalf("expected one denied step, got err=%v output=%s calls=%d", err, out.String(), count)
	}
}
