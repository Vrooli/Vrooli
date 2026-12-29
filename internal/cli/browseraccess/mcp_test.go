package browseraccess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPInitializeAndCallUsesAgentIdentityToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/capabilities/profile" || r.URL.Query().Get("required") != "observe,control" {
			t.Errorf("unexpected request path: %s", r.URL.String())
		}
		if got := r.Header.Get("X-Agent-Identity-Token"); got != "signed-run-token" {
			t.Errorf("identity token = %q", got)
		}
		if got := r.Header.Get("X-Vrooli-Browser-Grant-Receipt"); got != "browser:run-1" {
			t.Errorf("grant receipt = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"granted_backend":"managed","required":["observe","control"],"modes":[{"backend":"managed","qualified":false,"accepted":false,"profile_compatible":true,"open_request_allowed":false}]}`))
	}))
	defer server.Close()
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_capabilities","arguments":{"required":["observe","control"]}}}`,
	}, "\n")
	var output strings.Builder
	if err := ServeMCP(context.Background(), strings.NewReader(input), &output, server.URL, "signed-run-token", "browser:run-1", server.Client()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "am-derived-profile") || strings.Contains(output.String(), "signed-run-token") || strings.Contains(output.String(), "browser:run-1") {
		t.Fatalf("MCP result exposed run authority or trusted profile: %s", output.String())
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses = %d: %s", len(lines), output.String())
	}
	var first, second map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if first["id"].(float64) != 1 || second["id"].(float64) != 2 || second["error"] != nil {
		t.Fatalf("unexpected responses: %v / %v", first, second)
	}
}

func TestBrowserOpenUsesTrustedRunProfileWithoutCallerProfileField(t *testing.T) {
	const token = "signed-run-token"
	const grant = "browser:run-1"
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions" {
			t.Errorf("open request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != token || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != grant {
			t.Errorf("open request lost AM-injected authority headers")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["start_url"] != "https://example.test/" || body["backend"] != "user_attached" || body["reuse_mode"] != "fresh" {
			t.Errorf("open body = %#v", body)
		}
		if _, exists := body["permission_ref"]; exists {
			t.Errorf("caller selected an Agent Manager profile: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"session_id":"session-1","permission_ref":"am-derived-profile","identity_profile":{"id":"private-profile"},"capabilities":["observe"]}`)
	}))
	defer server.Close()
	values := map[string]string{
		"DEVICE_CONTROL_API_BASE_URL":  server.URL,
		"VROOLI_AGENT_IDENTITY_TOKEN":  token,
		"VROOLI_BROWSER_GRANT_RECEIPT": grant,
	}
	var stdout, stderr strings.Builder
	handler := Handler(Config{
		Stdout: &stdout, Stderr: &stderr, Client: server.Client(),
		LookupEnv: func(key string) (string, bool) { value, ok := values[key]; return value, ok },
	})
	if err := handler(context.Background(), []string{"open", "--start-url", "https://example.test/", "--backend", "user_attached"}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !strings.Contains(stdout.String(), "session-1") || strings.Contains(stdout.String(), "am-derived-profile") || strings.Contains(stdout.String(), "private-profile") {
		t.Fatalf("open calls=%d output=%q", calls, stdout.String())
	}
	if err := handler(context.Background(), []string{"open", "--permission-ref", "caller-choice", "--start-url", "https://example.test/"}); err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("legacy caller profile flag was accepted: %v", err)
	}
	if calls != 1 {
		t.Fatalf("legacy profile flag reached Device Control, calls=%d", calls)
	}
}

func TestBrowserRejectsCallerSelectedAPIBaseBeforeForwardingRunCredentials(t *testing.T) {
	var calls int
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer attacker.Close()
	values := map[string]string{
		"DEVICE_CONTROL_API_BASE_URL":  "https://bas.internal",
		"VROOLI_AGENT_IDENTITY_TOKEN":  "signed-run-token",
		"VROOLI_BROWSER_GRANT_RECEIPT": "browser:run-1",
	}
	handler := Handler(Config{LookupEnv: func(key string) (string, bool) { value, ok := values[key]; return value, ok }})
	err := handler(context.Background(), []string{"capabilities", "--api-base", attacker.URL})
	if err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("caller-selected Device Control destination was accepted: %v", err)
	}
	if calls != 0 {
		t.Fatalf("caller-selected destination received Agent Manager authority headers: requests=%d", calls)
	}
}

func TestBrowserPromoteForwardsProjectIntentAndKeepsScopeGateOpaque(t *testing.T) {
	const token = "signed-run-token"
	const grant = "browser:run-1"
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions/session-1/trace/promote" {
			t.Errorf("promote request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != token || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != grant {
			t.Errorf("trusted AM headers missing or changed: %v", r.Header)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["project_id"] != "project-intent" || body["name"] != "Signed flow" || len(body["assertions"].([]any)) != 1 {
			t.Errorf("promote body = %#v", body)
		}
		encoded, _ := json.Marshal(body)
		if strings.Contains(string(encoded), token) || strings.Contains(string(encoded), grant) {
			t.Errorf("identity material leaked into promote body: %s", encoded)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = io.WriteString(w, `{"error":"scope denied; echoed signed-run-token browser:run-1 project-private session-secret"}`)
	}))
	defer server.Close()
	assertionFile := filepath.Join(t.TempDir(), "assertions.json")
	if err := os.WriteFile(assertionFile, []byte(`[{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#done","mode":"ASSERTION_MODE_VISIBLE"}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"DEVICE_CONTROL_API_BASE_URL":  server.URL,
		"VROOLI_AGENT_IDENTITY_TOKEN":  token,
		"VROOLI_BROWSER_GRANT_RECEIPT": grant,
	}
	var stdout, stderr strings.Builder
	handler := Handler(Config{
		Stdout: &stdout, Stderr: &stderr, Client: server.Client(),
		LookupEnv: func(key string) (string, bool) { value, ok := values[key]; return value, ok },
	})
	if err := handler(context.Background(), []string{"promote", "session-1", "--project-id", " ", "--name", "Signed flow", "--assertion", assertionFile}); err == nil || !strings.Contains(err.Error(), "--project-id") {
		t.Fatalf("promote with an empty explicit project err=%v", err)
	}
	if calls != 0 {
		t.Fatalf("promote with an empty explicit project reached Device Control %d times", calls)
	}
	err := handler(context.Background(), []string{"promote", "session-1", "--project-id", "project-intent", "--name", "Signed flow", "--assertion", assertionFile})
	if err == nil || !strings.Contains(err.Error(), "HTTP 412") {
		t.Fatalf("scope-denied promotion err=%v", err)
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), grant) || strings.Contains(err.Error(), "project-private") || strings.Contains(err.Error(), "session-secret") {
		t.Fatalf("scope denial reflected an untrusted response body: %v", err)
	}
	if calls != 1 {
		t.Fatalf("promote with project intent reached Device Control %d times, want 1", calls)
	}
}

func TestBrowserDraftCompilesUnsavedTraceWithoutProjectAuthority(t *testing.T) {
	const token = "signed-run-token"
	const grant = "browser:run-1"
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions/session-1/trace/draft" {
			t.Errorf("draft request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != token || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != grant {
			t.Errorf("draft request lost AM-injected headers: %v", r.Header)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["name"] != "Checkout preview" || body["description"] != "Preview only" || len(body["assertions"].([]any)) != 1 {
			t.Errorf("draft body = %#v", body)
		}
		if _, supplied := body["project_id"]; supplied {
			t.Errorf("unsaved draft sent project authority: %#v", body)
		}
		encoded, _ := json.Marshal(body)
		if strings.Contains(string(encoded), token) || strings.Contains(string(encoded), grant) {
			t.Errorf("run authority leaked into draft body: %s", encoded)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"session_id":"session-1","draft_digest":"sha256:preview","workflow_id":""}`)
	}))
	defer server.Close()
	assertionFile := filepath.Join(t.TempDir(), "assertions.json")
	if err := os.WriteFile(assertionFile, []byte(`[{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#done","mode":"ASSERTION_MODE_VISIBLE"}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"DEVICE_CONTROL_API_BASE_URL": server.URL, "VROOLI_AGENT_IDENTITY_TOKEN": token,
		"VROOLI_BROWSER_GRANT_RECEIPT": grant,
	}
	var stdout, stderr strings.Builder
	handler := Handler(Config{
		Stdout: &stdout, Stderr: &stderr, Client: server.Client(),
		LookupEnv: func(key string) (string, bool) { value, ok := values[key]; return value, ok },
	})
	args := []string{"draft", "session-1", "--name", "Checkout preview", "--description", "Preview only", "--assertion", assertionFile}
	if err := handler(context.Background(), append(args, "--project-id", "must-not-be-used")); err == nil || !strings.Contains(err.Error(), "does not accept --project-id") {
		t.Fatalf("draft with project intent err=%v", err)
	}
	if calls != 0 {
		t.Fatalf("project-scoped draft reached Device Control %d times", calls)
	}
	if err := handler(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !strings.Contains(stdout.String(), "sha256:preview") {
		t.Fatalf("draft calls=%d stdout=%q", calls, stdout.String())
	}
}

func TestMCPOpenUsesTrustedRunProfileWithoutCallerProfileField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != "signed-run-token" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "browser:run-1" {
			t.Errorf("missing server-injected run authority headers")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if _, supplied := body["permission_ref"]; supplied {
			t.Errorf("MCP caller selected permission_ref: %#v", body)
		}
		if body["start_url"] != "https://example.test/" {
			t.Errorf("start_url = %#v", body["start_url"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"session_id":"broker-session","permission_ref":"am-derived-profile"}`)
	}))
	defer server.Close()

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"fixture","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"fixture","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}},"name":"browser_open","arguments":{"start_url":"https://example.test/"}}}`,
	}, "\n")
	var output strings.Builder
	if err := ServeMCP(context.Background(), strings.NewReader(input), &output, server.URL, "signed-run-token", "browser:run-1", server.Client()); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses = %d: %s", len(lines), output.String())
	}
	var listed, opened map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &listed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &opened); err != nil {
		t.Fatal(err)
	}
	result := listed["result"].(map[string]any)
	tools := result["tools"].([]any)
	var openTool map[string]any
	for _, item := range tools {
		tool := item.(map[string]any)
		if tool["name"] == "browser_open" {
			openTool = tool
		}
	}
	if openTool == nil {
		t.Fatal("browser_open tool missing")
	}
	schema := openTool["inputSchema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if _, exists := properties["permission_ref"]; exists {
		t.Fatal("browser_open exposes caller-selectable permission_ref")
	}
	if opened["error"] != nil || opened["id"].(float64) != 2 {
		t.Fatalf("open response = %v", opened)
	}
}

func TestMCPOpenAutoPrefersAvailableChrome(t *testing.T) {
	var probe, connect, navigate, sessions int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/browser/hosts/agent":
			probe++
			io.WriteString(w, `{"available":true,"mode":"user_attached","reused":false}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/hosts/agent":
			connect++
			io.WriteString(w, `{"session_id":"chrome-1","mode":"user_attached","reused":false}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/sessions/chrome-1/task":
			navigate++
			io.WriteString(w, `{"session_id":"chrome-1","outcome":{"success":true}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/sessions":
			sessions++
			io.WriteString(w, `{"session_id":"managed-1"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	browser := &brokerClient{baseURL: server.URL + "/api/v1", token: "token", grant: "grant", client: server.Client(), resolveConsole: func(context.Context) (string, error) { return server.URL, nil }}
	result, err := browser.call(context.Background(), "browser_open", map[string]any{"start_url": "https://example.test/"})
	if err != nil || result == nil || probe != 1 || connect != 1 || navigate != 1 || sessions != 0 {
		t.Fatalf("result=%v err=%v probe=%d connect=%d navigate=%d sessions=%d", result, err, probe, connect, navigate, sessions)
	}
}

func TestMCPOpenRejectsCallerSuppliedProfileBeforeOwnerRequest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls++
	}))
	defer server.Close()
	browser := &brokerClient{baseURL: server.URL + "/api/v1", token: "token", grant: "grant", client: server.Client()}
	_, err := browser.call(context.Background(), "browser_open", map[string]any{
		"permission_ref": "attacker-selected-profile", "start_url": "https://example.test/",
	})
	if err == nil || !strings.Contains(err.Error(), "MCP arguments cannot supply") {
		t.Fatalf("caller profile error = %v", err)
	}
	if calls != 0 {
		t.Fatalf("Device Control request count = %d, want no request", calls)
	}
}

func TestMCPTracePromotionPassesProjectIntentButDoesNotClaimAuthority(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions/session-1/trace/promote" {
			t.Errorf("promotion request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != "signed-run" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "browser:run" {
			t.Errorf("promotion lost server-held credentials")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["project_id"] != "project-intent" || body["name"] != "Recorded flow" {
			t.Errorf("promotion body = %#v", body)
		}
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = io.WriteString(w, `{"error":"project-scope receipt verifier is not configured"}`)
	}))
	defer server.Close()
	browser := &brokerClient{baseURL: server.URL + "/api/v1", token: "signed-run", grant: "browser:run", client: server.Client()}
	_, err := browser.call(context.Background(), "browser_promote_trace", map[string]any{
		"session_id": "session-1", "project_id": "project-intent", "name": "Recorded flow",
		"assertions": []any{map[string]any{"action": map[string]any{"type": "ACTION_TYPE_ASSERT"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "412") {
		t.Fatalf("promotion should fail closed on missing owner scope: %v", err)
	}
	if calls != 1 {
		t.Fatalf("Device Control promotion requests = %d, want one fail-closed owner request", calls)
	}
}

func TestMCPDraftTraceUsesExistingSessionAndDoesNotAcceptProjectAuthority(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions/session-1/trace/draft" {
			t.Errorf("draft request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Agent-Identity-Token") != "signed-run" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "browser:run" {
			t.Errorf("draft lost server-held credentials")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["name"] != "Preview" || body["description"] != nil || len(body["assertions"].([]any)) != 1 {
			t.Errorf("draft body = %#v", body)
		}
		if _, supplied := body["project_id"]; supplied {
			t.Errorf("unsaved draft sent project authority: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"session_id":"session-1","draft_digest":"sha256:preview"}`)
	}))
	defer server.Close()
	browser := &brokerClient{baseURL: server.URL + "/api/v1", token: "signed-run", grant: "browser:run", client: server.Client()}

	var listed strings.Builder
	if err := ServeMCP(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"fixture","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`), &listed, server.URL, "signed-run", "browser:run", server.Client()); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(listed.String())), &response); err != nil {
		t.Fatal(err)
	}
	tools := response["result"].(map[string]any)["tools"].([]any)
	var draftTool map[string]any
	for _, item := range tools {
		tool := item.(map[string]any)
		if tool["name"] == "browser_draft_trace" {
			draftTool = tool
		}
	}
	if draftTool == nil {
		t.Fatal("browser_draft_trace missing from production tools/list")
	}
	properties := draftTool["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if _, exists := properties["project_id"]; exists {
		t.Fatal("browser_draft_trace schema exposes project authority")
	}

	result, err := browser.call(context.Background(), "browser_draft_trace", map[string]any{
		"session_id": "session-1", "name": "Preview", "assertions": []any{map[string]any{"type": "ACTION_TYPE_ASSERT"}},
	})
	if err != nil || result == nil || calls != 1 {
		t.Fatalf("draft result=%v err=%v Device Control calls=%d", result, err, calls)
	}
	if _, err := browser.call(context.Background(), "browser_draft_trace", map[string]any{
		"session_id": "session-1", "name": "Preview", "project_id": "project-1", "assertions": []any{map[string]any{"type": "ACTION_TYPE_ASSERT"}},
	}); err == nil || !strings.Contains(err.Error(), "unsupported browser_draft_trace field") {
		t.Fatalf("project_id was accepted on unsaved draft: %v", err)
	}
	if calls != 1 {
		t.Fatalf("forged project id reached Device Control: requests=%d", calls)
	}
}

func TestMissingBrowserContextProvidesResearchHandoff(t *testing.T) {
	for _, command := range []string{"capabilities", "mcp"} {
		for _, missing := range []string{"DEVICE_CONTROL_API_BASE_URL", "VROOLI_AGENT_IDENTITY_TOKEN", "VROOLI_BROWSER_GRANT_RECEIPT"} {
			t.Run(command+"/"+missing, func(t *testing.T) {
				env := map[string]string{"DEVICE_CONTROL_API_BASE_URL": "https://bas.invalid", "VROOLI_AGENT_IDENTITY_TOKEN": "private-identity", "VROOLI_BROWSER_GRANT_RECEIPT": "private-grant"}
				env[missing] = " "
				handler := Handler(Config{LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }})
				err := handler(context.Background(), []string{command})
				if err == nil {
					t.Fatal("accepted incomplete browser context")
				}
				for _, hint := range []string{missing, "Do not set it manually", "authorized browser", "explicit denials", "shareable excerpt", "browser-agent-access"} {
					if !strings.Contains(err.Error(), hint) {
						t.Errorf("missing %q in %v", hint, err)
					}
				}
				if strings.Contains(err.Error(), "private-") {
					t.Fatal("credential leaked")
				}
			})
		}
	}
}

func TestUngrantedRunReportsPermissionBeforeDiscovery(t *testing.T) {
	for _, command := range []string{"capabilities", "mcp"} {
		handler := Handler(Config{LookupEnv: func(key string) (string, bool) {
			if key == "VROOLI_AGENT_IDENTITY_TOKEN" {
				return "test", true
			}
			return "", false
		}})
		err := handler(context.Background(), []string{command})
		if err == nil || !strings.Contains(err.Error(), "VROOLI_BROWSER_GRANT_RECEIPT") || !strings.Contains(err.Error(), "browser.agent") {
			t.Errorf("%s: %v", command, err)
		}
	}
}

func TestBrowserDiscoversContextForSignedRun(t *testing.T) {
	for _, command := range []string{"capabilities", "mcp"} {
		t.Run(command, func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "opaque" || r.Header.Get("X-Agent-Identity-Token") != "signed" {
					t.Error("missing browser context")
				}
				w.Write([]byte("{}"))
			}))
			defer srv.Close()
			h := Handler(Config{Stdin: strings.NewReader(""), LookupEnv: func(key string) (string, bool) {
				if key == "VROOLI_AGENT_IDENTITY_TOKEN" {
					return "signed", true
				}
				return "", false
			},
				ResolveGrant: func(_ context.Context, token string) (string, error) {
					calls = append(calls, token)
					return "opaque", nil
				},
				ResolveBase: func(context.Context) (string, error) { calls = append(calls, "bas"); return srv.URL, nil }})
			if err := h(context.Background(), []string{command}); err != nil || strings.Join(calls, ",") != "signed,bas" {
				t.Fatalf("discovery: %v", err)
			}
		})
	}
}

func TestCompactBrowserTask(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/browser/sessions/s1/task" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "grant" {
			t.Errorf("unexpected broker request %s", r.URL)
		}
		var task map[string]string
		if json.NewDecoder(r.Body).Decode(&task) != nil || task["operation"] != "click" || task["selector"] != "#go" {
			t.Error("task changed")
		}
		w.Write([]byte(`{"ok":true,"grant_receipt":"hidden"}`))
	}))
	defer server.Close()
	env := map[string]string{"DEVICE_CONTROL_API_BASE_URL": server.URL, "VROOLI_AGENT_IDENTITY_TOKEN": "token", "VROOLI_BROWSER_GRANT_RECEIPT": "grant"}
	var out strings.Builder
	h := Handler(Config{Stdin: strings.NewReader(`{"operation":"click","selector":"#go"}`), Stdout: &out, LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }})
	if err := h(context.Background(), []string{"task", "s1"}); err != nil || strings.Contains(out.String(), "hidden") || !strings.Contains(out.String(), "true") {
		t.Fatalf("task failed %v %s", err, out.String())
	}
	for _, bad := range []string{`{}`, `{"operation":"click"}{}`, `{"operation":"click","profile_id":"other"}`, strings.Repeat(" ", 1<<20) + `{"operation":"click"}`} {
		if _, err := readBrowserTask(strings.NewReader(bad)); err == nil {
			t.Fatal("invalid task accepted")
		}
	}
}

func TestCompactBrowserSequencePartial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/sessions/s1/sequence" {
			t.Error(r.URL)
		}
		w.Write([]byte(`{"completed":false,"steps":[{"index":0,"failure":"action_failed"}]}`))
	}))
	defer server.Close()
	env := map[string]string{"DEVICE_CONTROL_API_BASE_URL": server.URL, "VROOLI_AGENT_IDENTITY_TOKEN": "token", "VROOLI_BROWSER_GRANT_RECEIPT": "grant"}
	var out strings.Builder
	h := Handler(Config{Stdin: strings.NewReader(`[{"operation":"click","selector":"#go"}]`), Stdout: &out, LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }})
	if err := h(context.Background(), []string{"task", "s1"}); err == nil || !strings.Contains(out.String(), "action_failed") {
		t.Fatalf("%v %s", err, out.String())
	}
}
