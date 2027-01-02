package agentaccess

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"device-control/cli/browser/internal/appctx"
	"github.com/vrooli/cli-core/cliapp"
)

func TestHarnessLaunchUsesOnlySignedBrokerCalls(t *testing.T) {
	t.Setenv(identityTokenEnv, "signed-run")
	t.Setenv(grantReceiptEnv, "signed-grant")
	t.Setenv("HARNESS_TEST_HOME", t.TempDir())
	var calls []harnessToolRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Identity-Token") != "signed-run" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "signed-grant" {
			t.Error("unsigned request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/browser/harnesses":
			_, _ = io.WriteString(w, `[{"id":"playwright-mcp","version":"1","transport":"mcp-stdio","runtime":"Installed sidecar","cost":"No model invocation.","upstream":"playwright-core","pinned_version":"1.65.0"},{"id":"browser-use","transport":"external-client","runtime":"Requires Python.","cost":"A caller-selected model may charge."}]`)
		case "POST /api/v1/browser/sessions/current/harnesses/playwright-mcp/mcp":
			body, _ := io.ReadAll(r.Body)
			var call harnessToolRequest
			if json.Unmarshal(body, &call) != nil || bytes.Contains(body, []byte("signed-")) || bytes.Contains(body, []byte("secret")) {
				t.Error("invalid signed request boundary")
			}
			calls = append(calls, call)
			switch call.Method {
			case "tools/list":
				_, _ = io.WriteString(w, `{"tools":[{"name":"browser_snapshot"}]}`)
			case "tools/call":
				if len(calls) == 3 {
					_, _ = io.WriteString(w, "null")
					return
				}
				w.WriteHeader(422)
				_, _ = io.WriteString(w, `{"code":"BROWSER_ACTION_FAILED","error":"private diagnostics"}`)
			default:
				t.Error("unexpected tool operation")
			}
		default:
			t.Errorf("harness attempted another operation: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "harness-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true, ConfigDirEnvVars: []string{"HARNESS_TEST_HOME"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &appctx.Context{Core: app}
	var out, stderr bytes.Buffer
	if err := launchHarness(ctx, "current", "browser-use", strings.NewReader(""), &out, &stderr); err == nil || !strings.Contains(err.Error(), "Python") || !strings.Contains(err.Error(), "charge") {
		t.Errorf("external client restrictions missing: %v", err)
	}
	if err := launchHarness(ctx, "../current", "playwright-mcp", strings.NewReader(""), &out, &stderr); err == nil {
		t.Fatal("invalid session accepted")
	}
	if len(calls) > 0 || out.Len() > 0 {
		t.Fatal("unavailable harness launched")
	}
	input := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_snapshot"}}
{"jsonrpc":"2.0","id":"i","method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"secret","version":"test"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":3,"method":"tools/list"}
{"jsonrpc":"2.0","method":"tools/call","params":{"name":"browser_snapshot"}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser_snapshot","session":"other"}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"browser_snapshot","arguments":{},"_meta":{"secret":"private"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"browser_snapshot"}}
`
	if err := launchHarness(ctx, "current", "playwright-mcp", strings.NewReader(input), &out, &stderr); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[0].Method != "tools/list" || calls[1].Name != "browser_snapshot" || string(calls[1].Input) != "{}" {
		t.Fatalf("unexpected operations %+v", calls)
	}
	for _, leak := range []string{"signed-run", "signed-grant", "secret", "private diagnostics"} {
		if strings.Contains(out.String()+stderr.String(), leak) {
			t.Error("sensitive material appeared in the protocol")
		}
	}
	if !strings.Contains(stderr.String(), "playwright-core 1.65.0") || !strings.Contains(stderr.String(), "No model invocation") || !strings.Contains(stderr.String(), "stdio") {
		t.Errorf("missing runtime disclosure %s", stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected six envelopes, got %d", len(lines))
	}
	for i, part := range []string{"-32002", "device-control-playwright-mcp", "browser_snapshot", "-32602", "BROWSER_ACTION_FAILED", "Inspect the current page"} {
		if !json.Valid([]byte(lines[i])) || !strings.Contains(lines[i], part) {
			t.Errorf("bad protocol response %d: %s", i, lines[i])
		}
	}
}

func TestStdioRejectsOversizedAndMalformedMessagesWithoutCallingTools(t *testing.T) {
	var out bytes.Buffer
	dispatch := func(harnessToolRequest) (json.RawMessage, error) { t.Fatal("unexpected side effect"); return nil, nil }
	err := serveHarness(strings.NewReader("bad json\n"+strings.Repeat("x", maxRequestBytes+1)), &out, Harness{}, nil, dispatch)
	if err == nil || !strings.Contains(fmt.Sprint(err), "limit") || !strings.Contains(out.String(), "-32700") {
		t.Fatalf("unexpected parse result %v %s", err, out.String())
	}
}
