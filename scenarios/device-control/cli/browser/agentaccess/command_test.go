package agentaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

func TestBrowserCommandDiscoversAndQualifiesOnlyAnExistingSession(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		if r.Header.Get("X-Agent-Identity-Token") != "trusted-run-token" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "trusted-grant" {
			t.Errorf("browser context headers missing or wrong: %v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/browser/capabilities/profile":
			_, _ = w.Write([]byte(`{"granted_backend":"managed","grant_receipt":"trusted-grant","modes":[{"backend":"managed","open_request_allowed":true}]}`))
		case "/api/v1/browser/harnesses":
			_, _ = w.Write([]byte(`[{"id":"typed-flow","version":"1","replay_fidelity":"typed-flow"},{"id":"browser-use","version":"1","pinned_version":"1.0.3","replay_fidelity":"typed-flow","transport":"external-client"}]`))
		case "/api/v1/browser/sessions/session-123/harnesses/browser-use/qualify":
			if r.Method != http.MethodPost {
				t.Errorf("qualification method = %s", r.Method)
			}
			_, _ = w.Write([]byte(`{"adapter_id":"browser-use","outcome":"qualified","limits":["read-only probe, external client required"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv(identityTokenEnv, "trusted-run-token")
	t.Setenv(grantReceiptEnv, "")
	t.Setenv("VROOLI_HOME", t.TempDir())
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/resolve-context" || r.Header.Get("X-Agent-Identity-Token") != "trusted-run-token" {
			t.Errorf("unexpected browser context request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"grant_receipt":"trusted-grant"}`))
	}))
	t.Cleanup(manager.Close)
	t.Cleanup(cliutil.SetPortLookupRunner(func(_ context.Context, target, portVar string) cliutil.ScenarioPortOutcome {
		if target != "agent-manager" || portVar != "API_PORT" {
			t.Errorf("unexpected discovery %s %s", target, portVar)
		}
		return cliutil.ScenarioPortOutcome{Port: strings.TrimPrefix(manager.URL, "http://127.0.0.1:")}
	}))
	t.Setenv("DEVICE_CONTROL_BROWSER_CLI_TEST_CONFIG", t.TempDir())
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "device-control-browser-cli-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true,
		ConfigDirEnvVars: []string{"DEVICE_CONTROL_BROWSER_CLI_TEST_CONFIG"},
	})
	if err != nil {
		t.Fatal(err)
	}
	commands := browserCommands(t, app)
	command := commands["capabilities"]

	var reported bytes.Buffer
	preview, err := cliapp.NewTestRunContextFromArgs(command.Args, nil, app, &reported, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(preview); err != nil || !strings.Contains(reported.String(), "managed") || strings.Contains(reported.String(), "trusted-grant") {
		t.Fatalf("expected a credential-free preview without creating a session, got %v %s", err, reported.String())
	}

	var listing bytes.Buffer
	command = commands["harnesses"]
	rc, err := cliapp.NewTestRunContextFromArgs(command.Args, nil, app, &listing, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(rc); err != nil {
		t.Fatal(err)
	}
	var adapters []Harness
	if err := json.Unmarshal(listing.Bytes(), &adapters); err != nil {
		t.Fatalf("harness output is not JSON: %v", err)
	}
	if len(adapters) != 2 || adapters[1].PinnedVersion != "1.0.3" {
		t.Fatalf("harness output = %#v", adapters)
	}

	var qualification bytes.Buffer
	command = commands["qualify"]
	rc, err = cliapp.NewTestRunContextFromArgs(command.Args, []string{"--session", "session-123", "--adapter", "browser-use"}, app, &qualification, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(rc); err != nil {
		t.Fatal(err)
	}
	var result Qualification
	if err := json.Unmarshal(qualification.Bytes(), &result); err != nil {
		t.Fatalf("qualification output is not JSON: %v", err)
	}
	if result.Outcome != "qualified" || result.AdapterID != "browser-use" {
		t.Fatalf("qualification = %#v", result)
	}
	want := []string{"GET /api/v1/browser/capabilities/profile", "GET /api/v1/browser/harnesses", "POST /api/v1/browser/sessions/session-123/harnesses/browser-use/qualify"}
	if len(paths) != len(want) {
		t.Fatalf("requests = %#v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("request[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
}

func TestBrowserSessionCommandsUseBrokerRoutesAndDoNotSendIdentityInBody(t *testing.T) {
	want := map[string]string{
		"POST /api/v1/browser/sessions":                                           `"start_url":"https://example.test"`,
		"POST /api/v1/browser/sessions/session-123/attach":                        `"permission_ref":"profile-1"`,
		"POST /api/v1/browser/sessions/session-123/observe":                       `"page_id":"main"`,
		"POST /api/v1/browser/sessions/session-123/act":                           `"instruction":{"index":1`,
		"POST /api/v1/browser/sessions/session-123/task":                          `"operation":"click"`,
		"GET /api/v1/browser/sessions/session-123/accessibility-tree":             "",
		"GET /api/v1/browser/sessions/session-123/trace":                          "",
		"POST /api/v1/browser/sessions/session-123/trace/draft":                   `"assertions":[`,
		"POST /api/v1/browser/sessions/session-123/trace/promote":                 `"assertions":[`,
		"POST /api/v1/browser/sessions/session-123/workflows/workflow-123/replay": `"workflow_version":3`,
		"POST /api/v1/browser/sessions/session-123/close":                         "",
	}
	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		expected, ok := want[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		seen[key] = true
		if r.Header.Get("X-Agent-Identity-Token") != "trusted-run-token" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "trusted-grant" {
			t.Errorf("trusted context missing on %s", key)
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "trusted-run-token") || strings.Contains(string(body), "trusted-grant") {
			t.Errorf("identity material leaked into body for %s", key)
		}
		if strings.HasSuffix(key, "/replay") && strings.Contains(string(body), "workflow_id") {
			t.Error("replay sent workflow ID in the body as well as the path")
		}
		if expected != "" && !strings.Contains(string(body), expected) {
			t.Errorf("body for %s = %s, want substring %q", key, body, expected)
		}
		if key == "POST /api/v1/browser/sessions" && strings.Contains(string(body), "permission_ref") {
			t.Errorf("caller-selected permission profile reached Device Control: %s", body)
		}
		if key == "POST /api/v1/browser/sessions" && !strings.Contains(string(body), "consent-from-env") {
			t.Errorf("consent receipt was not attached by trusted context")
		}
		if strings.HasSuffix(key, "/attach") && (!strings.Contains(string(body), "consent-from-env") || !strings.Contains(string(body), "approval-from-env")) {
			t.Errorf("attach receipts missing from trusted context")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || strings.HasSuffix(key, "/close") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if key == "POST /api/v1/browser/sessions" {
			_, _ = w.Write([]byte(`{"session_id":"session-123","permission_ref":"am-derived-profile","identity_profile":{"id":"private-profile"},"outcome":{"success":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"session_id":"session-123","outcome":{"success":true}}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv(identityTokenEnv, "trusted-run-token")
	t.Setenv(grantReceiptEnv, "trusted-grant")
	t.Setenv(consentReceiptEnv, "consent-from-env")
	t.Setenv(approvalReceiptEnv, "approval-from-env")
	t.Setenv("DEVICE_CONTROL_BROWSER_CLI_OPS_TEST_CONFIG", t.TempDir())
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "device-control-browser-ops-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true, ConfigDirEnvVars: []string{"DEVICE_CONTROL_BROWSER_CLI_OPS_TEST_CONFIG"}})
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	write := func(name, value string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	var out bytes.Buffer
	run := runBrowser(t, app, &out)
	if err := run("open", "--request-file", write("open.json", `{"start_url":"https://example.test"}`)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "am-derived-profile") || strings.Contains(out.String(), "private-profile") {
		t.Fatalf("open output exposed trusted profile details: %s", out.String())
	}
	if err := run("attach", "--session", "session-123", "--request-file", write("attach.json", `{"permission_ref":"profile-1","tab_id":"tab-1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("observe", "--session", "session-123", "--request-file", write("observe.json", `{"page_id":"main"}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("act", "--session", "session-123", "--request-file", write("act.json", `{"instruction":{"index":1,"node_id":"node-1","action":{"type":"ACTION_TYPE_CLICK"}}}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("task", "--session", "session-123", "--request-file", write("task.json", `{"operation":"click","selector":"button#go"}`)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"trace", "elements"} {
		if err := run(name, "--session", "session-123"); err != nil {
			t.Fatal(err)
		}
	}
	if err := run("draft-trace", "--session", "session-123", "--request-file", write("draft-trace.json", `{"name":"preview task","assertions":[{"type":"ACTION_TYPE_ASSERT"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("promote-trace", "--session", "session-123", "--request-file", write("promote.json", `{"project_id":"project-1","name":"saved flow","assertions":[{"type":"ACTION_TYPE_ASSERT"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("promote-trace", "--session", "session-123", "--request-file", write("private.json", `{"name":"private draft","assertions":[{"type":"ACTION_TYPE_ASSERT"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("replay-flow", "--session", "session-123", "--request-file", write("replay.json", `{"workflow_id":"workflow-123","workflow_version":3,"parameters":{"query":"hello"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := run("close", "--session", "session-123"); err != nil {
		t.Fatal(err)
	}
	assertions := write("assertions.json", `[{"type":"ACTION_TYPE_ASSERT"}]`)
	for _, args := range [][]string{
		{"open", "--start-url", "https://example.test", "--viewport-width", "414", "--viewport-height", "896"},
		{"observe", "--session", "session-123", "--page-id", "main"},
		{"act", "--session", "session-123", "--instruction-index", "1", "--action-file", write("action.json", `{"type":"ACTION_TYPE_CLICK"}`)},
		{"draft-trace", "--session", "session-123", "--name", "Draft", "--assertions-file", assertions},
		{"promote-trace", "--session", "session-123", "--name", "Reviewed", "--assertions-file", assertions},
		{"replay-flow", "--session", "session-123", "--workflow-id", "workflow-123", "--workflow-version", "3"},
	} {
		if err := run(args[0], args[1:]...); err != nil {
			t.Errorf("browser %s: %v", args[0], err)
		}
	}
	if err := run("open", "--request-file", filepath.Join(dir, "open.json"), "--start-url", "https://different.test"); err == nil || !strings.Contains(err.Error(), "choose --request-file") {
		t.Errorf("silently mixed file and flags: %v", err)
	}
	for route := range want {
		if !seen[route] {
			t.Errorf("route %q was not called", route)
		}
	}
}

func TestBrowserOpenRejectsCallerSelectedPermissionReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "open.json")
	if err := os.WriteFile(path, []byte(`{"permission_ref":"caller-choice","start_url":"https://example.test"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runBrowser(t, nil, io.Discard)("open", "--request-file", path); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("caller-selected permission_ref was accepted: %v", err)
	}
}

func TestDraftTraceRequiresExistingSessionAndTypedAssertions(t *testing.T) {
	if err := runBrowser(t, nil, io.Discard)("draft-trace", "--session", "../foreign"); err == nil {
		t.Fatal("unsafe session ID must be rejected before request parsing")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(path, []byte(`{"name":"preview"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runBrowser(t, nil, io.Discard)("draft-trace", "--session", "session-1", "--request-file", path); err == nil || !strings.Contains(err.Error(), "typed assertion") {
		t.Fatalf("missing assertions error = %v", err)
	}
	path = filepath.Join(dir, "project.json")
	if err := os.WriteFile(path, []byte(`{"project_id":"project-1","name":"preview","assertions":[{}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runBrowser(t, nil, io.Discard)("draft-trace", "--session", "session-1", "--request-file", path); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("caller project authority must not be accepted on a draft: %v", err)
	}
}

func TestBrowserRequestRejectsOversizeAndIdentityFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(path, []byte(`{"permission_ref":"profile-1","grant_receipt":"forbidden"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var input openInput
	if err := readStrictRequest("request-file", path, &input); err == nil {
		t.Fatal("identity/grant fields in CLI request file must be rejected")
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxRequestBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := readStrictRequest("request-file", path, &input); err == nil {
		t.Fatal("oversized CLI request must be rejected")
	}
}

func TestBrowserQualificationRequiresSessionAdapterAndTrustedContext(t *testing.T) {
	t.Setenv(identityTokenEnv, "")
	t.Setenv(grantReceiptEnv, "")
	if err := qualify(nil, "session-1", "browser-use", &bytes.Buffer{}); err == nil {
		t.Fatal("expected missing app context / trusted credentials to fail closed")
	}
	if err := qualify(nil, "../session", "browser-use", &bytes.Buffer{}); err == nil {
		t.Fatal("expected unsafe path segment to be rejected")
	}
}

func TestBrowserRequestFileShapeAndUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.json")
	var input []json.RawMessage
	if err := readStrictRequest("assertions-file", "", &input); err == nil || !strings.Contains(err.Error(), "--assertions-file") {
		t.Fatalf("missing assertions flag: %v", err)
	}
	for _, raw := range []string{"null", "  ", "{} {}", "[] []", "1", "true", "[] null"} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := readStrictRequest("instructions-file", path, &input); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestExtensionActionsUseSessionAuthority(t *testing.T) {
	t.Setenv(identityTokenEnv, "fixture-identity")
	t.Setenv(grantReceiptEnv, "fixture-grant")
	t.Setenv("VROOLI_HOME", t.TempDir())
	const id = "abcdefghijklmnopabcdefghijklmnop"
	var actions []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Identity-Token") != "fixture-identity" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "fixture-grant" || r.Method != "POST" || r.URL.Path != "/api/v1/browser/sessions/session-1/extensions/"+id+"/action" {
			t.Errorf("wrong session or authority %s", r.URL.Path)
		}
		var req struct {
			Action string
			Args   map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Action == "inspect" && req.Args["mode"] != "summary" {
			t.Error("lost extension arguments")
		}
		actions = append(actions, req.Action)
		_, _ = w.Write([]byte(`{"session_id":"session-1","result":{}}`))
	}))
	defer server.Close()
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "device-control-browser-extension-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	run := runBrowser(t, app, io.Discard)
	base := []string{"--session", "session-1", "--extension", id}
	for _, command := range []string{"extensions-open", "extensions-actions"} {
		if err := run(command, base...); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []string{"null", "[]", `{"mode":"summary"}`} {
		err := run("extensions-invoke", append(base, "--action", "inspect", "--args", value)...)
		if (err == nil) != (value[0] == '{') {
			t.Fatalf("args %s err=%v", value, err)
		}
	}
	if strings.Join(actions, ",") != "open_popup,discover,inspect" {
		t.Fatalf("actions %v", actions)
	}
}
