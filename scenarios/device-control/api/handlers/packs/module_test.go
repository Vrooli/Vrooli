package packs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/packs"
)

const handlerTool = `import json, os, sys
args = json.loads(sys.stdin.read() or "{}")
path = os.path.join(os.getcwd(), "state.json")
state = {}
if os.path.exists(path):
    with open(path) as handle:
        state = json.load(handle)
if "value" in args:
    state[args["property"]] = args["value"]
    with open(path, "w") as handle:
        json.dump(state, handle)
print(json.dumps({"value": state.get(args["property"], "off")}))
`

func handlerPack(t *testing.T, root string) {
	t.Helper()
	dir := filepath.Join(root, "example-device")
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"schema": internal.Schema, "id": "example-device", "title": "Example device", "version": "1.0.0",
		"capabilities": []any{map[string]any{
			"id": "device.power", "kind": "property", "modality": "property", "safety": "free",
			"actions": []any{
				map[string]any{"name": "get", "tool": "state", "args": map[string]any{"property": "${name}"}},
				map[string]any{"name": "set", "tool": "state", "args": map[string]any{"property": "${name}", "value": "${value}"}},
			},
			"properties": []any{map[string]any{"name": "power", "value_type": "string", "writable": true, "state_class": "state-bearing"}},
		}},
		"tools": []any{map[string]any{"id": "state", "command": []string{"python3", "tools/tool.py"}, "output": "json",
			"args_schema": map[string]any{"type": "object", "properties": map[string]any{"property": map[string]any{"type": "string"}}, "required": []string{"property"}}}},
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "pack.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools", "tool.py"), []byte(handlerTool), 0o644); err != nil {
		t.Fatal(err)
	}
}

func authorized(method, path, body string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true,
		Subject: "operator", Scopes: []string{"device-control:read", "device-control:write"},
	}
	return req.WithContext(identity.WithPrincipal(req.Context(), principal))
}

func TestPackModuleQueryVerifyActivateInvokeDeactivate(t *testing.T) {
	root := t.TempDir()
	handlerPack(t, root)
	store := internal.New(root)
	router := mux.NewRouter()
	Module(store).Mount(router)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/packs", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected operator refusal, got %d", response.Code)
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/packs", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"example-device"`) {
		t.Fatalf("list failed: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/packs/example-device", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"device.power"`) {
		t.Fatalf("get failed: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/packs/example-device/verify", `{}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ok":true`) {
		t.Fatalf("verify failed: %d %s", response.Code, response.Body.String())
	}

	// A capability that is not active cannot execute.
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/packs/example-device/capabilities/device.power/actions/get", `{"arguments":{"name":"power"}}`))
	if response.Code != http.StatusConflict {
		t.Fatalf("inactive invoke should be 409, got %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/packs/example-device/activate", `{"capabilities":["device.power"]}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"active":true`) {
		t.Fatalf("activate failed: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/packs/example-device/capabilities/device.power/actions/set", `{"arguments":{"name":"power","value":"on"}}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"value":"on"`) {
		t.Fatalf("invoke failed: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodPost, "/api/v1/packs/example-device/deactivate", `{}`))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"active":false`) {
		t.Fatalf("deactivate failed: %d %s", response.Code, response.Body.String())
	}
	if store.Activation("example-device").Active {
		t.Fatal("deactivation did not persist")
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/packs", ""))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"active":false`) {
		t.Fatalf("list after deactivate failed: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	router.ServeHTTP(response, authorized(http.MethodGet, "/api/v1/packs/missing", ""))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing pack should be 404, got %d", response.Code)
	}
}
