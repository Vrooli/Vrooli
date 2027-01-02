package browseraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/cli-core/browserclient"
	"github.com/vrooli/cli-core/mcpstdio"
)

// ServeMCP provides a persistent stdio MCP adapter over the Device Control HTTP
// session broker. It is a client transport only; it never owns a browser.
func ServeMCP(ctx context.Context, input io.Reader, output io.Writer, baseURL, identityToken, grantReceipt string, client *http.Client) error {
	return serveMCP(ctx, input, output, baseURL, identityToken, grantReceipt, client, nil)
}

func serveMCP(ctx context.Context, input io.Reader, output io.Writer, baseURL, identityToken, grantReceipt string, client *http.Client, resolveConsole func(context.Context) (string, error)) error {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.TrimSpace(identityToken) == "" {
		return missingBrowserContext("VROOLI_AGENT_IDENTITY_TOKEN")
	}
	if strings.TrimSpace(grantReceipt) == "" {
		return missingBrowserContext("VROOLI_BROWSER_GRANT_RECEIPT")
	}
	if baseURL == "" {
		return missingBrowserContext("DEVICE_CONTROL_API_BASE_URL")
	}
	endpoint, err := browserEndpoint(baseURL)
	if err != nil {
		return err
	}

	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	broker := &brokerClient{baseURL: endpoint, token: identityToken, grant: grantReceipt, client: client, resolveConsole: resolveConsole}
	return mcpstdio.Server{
		Name: "vrooli-browser", Version: "2.0.0",
		Tools: browserTools(), Call: func(ctx context.Context, q mcpstdio.Call) (object, error) {
			var args object
			if err := json.Unmarshal(q.Arguments, &args); err != nil {
				return nil, errors.New("invalid browser tool arguments")
			}
			return broker.call(ctx, q.Name, args)
		},
		MaxRequestBytes: 2 << 20, CallTimeout: 60 * time.Second,
	}.Serve(ctx, input, output)
}

type object = map[string]any

type tool struct {
	name, description string
	method, path      string
	fields            object
	required          []string
}

var operations = browserinteraction.Actions()

// The input catalog is also the dispatch allowlist. Supplied fields travel
// unchanged to the same resource used by the CLI and program runtime.
var catalog = func() []tool {
	text := object{"type": "string", "minLength": 1}
	coord := object{"type": "integer", "minimum": 0, "maximum": 10000}
	delta := object{"type": "integer", "minimum": -10000, "maximum": 10000}
	version := object{"type": "integer", "minimum": 1, "maximum": 2147483647}
	assertions := object{"type": "array", "minItems": 1, "maxItems": 50, "items": object{"type": "object"}}
	session := func(name, description, method, path string, props object, required ...string) tool {
		if props == nil {
			props = object{}
		}
		props["session_id"] = text
		return tool{"browser_" + name, description, method, path, props, append([]string{"session_id"}, required...)}
	}
	actionFields := object{
		"operation": object{"type": "string", "enum": operations}, "ref": object{"type": "string", "pattern": "^e[0-9]+$"},
		"selector": text, "value": object{"type": "string"}, "url": text, "key": text,
		"modifiers": object{"type": "array", "maxItems": 1, "items": object{"type": "string", "enum": []string{"ctrl", "meta"}}},
		"x":         coord, "y": coord, "delta_x": delta, "delta_y": delta,
	}
	return []tool{
		{"browser_capabilities", "Find available browsers and allowed operations before opening a session.", "GET", "/browser/capabilities/profile", object{"required": object{"type": "array", "items": text}}, nil},
		{"browser_attach_shared", "Connect to the exact Chrome tab offered by Web Console Share. Never opens another tab.", "", "", object{"shared_tab": text}, []string{"shared_tab"}},
		{"browser_open", "Prefer the user's connected Chrome tab when available; otherwise start an isolated browser. Personal tabs require explicit sharing.", "POST", "/browser/sessions", object{"start_url": text, "backend": text, "reuse_mode": text}, []string{"start_url"}},
		{"browser_screenshot", "Return a screenshot of one HTTP(S) page in a fresh isolated browser and close it.", "", "", object{"url": text, "width": object{"type": "integer", "minimum": 240, "maximum": 4096}, "height": object{"type": "integer", "minimum": 180, "maximum": 4096}}, []string{"url"}},
		session("elements", "Read accessible roles, names, states and element references. Refresh after a page change.", "GET", "accessibility-tree", nil),
		session("observe", "Get the current browser image and page information.", "POST", "observe", nil),
		session("act", "Use one operation. Click, hover, focus, type or fill by ref from browser_elements or by selector. Use url for navigation, key for keyboard or deltas for scroll.", "POST", "task", maps.Clone(actionFields), "operation"),
		session("sequence", "Run 1–25 known actions in order in one call. Stops at the first failure. Check completed and observe after navigation before using new references.", "POST", "sequence", object{"steps": object{"type": "array", "minItems": 1, "maxItems": 25, "items": object{"type": "object", "properties": actionFields, "required": []string{"operation"}, "additionalProperties": false}}}, "steps"),
		session("lighthouse", "Measure one anonymous cold load of the exact local page open in this fresh managed session. The scenario must declare this route in .vrooli/lighthouse.json. No session cookies or live state are used.", "POST", "lighthouse", object{"scenario": text}, "scenario"),
		session("trace", "Read redacted interaction history.", "GET", "trace", nil),
		session("draft_trace", "Preview without saving. Use stable selectors in a fresh managed session, observe after every action (including open) and provide one typed check per action, e.g. {\"type\":\"ACTION_TYPE_ASSERT\",\"assert\":{\"selector\":\"#done\",\"mode\":\"ASSERTION_MODE_VISIBLE\"}}.", "POST", "trace/draft", object{"name": text, "description": object{"type": "string"}, "assertions": assertions}, "name", "assertions"),
		session("promote_trace", "Save the reviewed trace privately for this run. Specify project_id only for an approved project write. Follow browser_draft_trace requirements.", "POST", "trace/promote", object{"project_id": text, "name": text, "description": object{"type": "string"}, "assertions": assertions}, "name", "assertions"),
		session("validate_workflow", "Read and validate one private revision, including node IDs and required replay inputs. Does not run the workflow.", "POST", "validate", object{"workflow_id": text, "workflow_version": version}, "workflow_id", "workflow_version"),
		session("repair_workflow", "Save a new private revision by changing one click or input selector. Use a stable ID, data-testid or aria-label and preserve the recorded check.", "POST", "repair", object{"workflow_id": text, "workflow_version": version, "node_id": text, "selector": text}, "workflow_id", "workflow_version", "node_id", "selector"),
		session("replay_workflow", "Run the exact saved revision in this session under current permissions. Supply only the required string inputs. Never supply credentials.", "POST", "replay", object{"workflow_id": text, "workflow_version": version, "parameters": object{"type": "object", "additionalProperties": object{"type": "string"}}}, "workflow_id", "workflow_version"),
		session("close", "Release the session.", "POST", "close", nil),
	}
}()

func browserTools() []object {
	tools := make([]object, 0, len(catalog))
	for _, t := range catalog {
		schema := object{"type": "object", "properties": t.fields, "additionalProperties": false}
		if len(t.required) > 0 {
			schema["required"] = t.required
		}
		tools = append(tools, object{"name": t.name, "description": t.description, "inputSchema": schema})
	}
	return tools
}

func (b *brokerClient) call(ctx context.Context, name string, args object) (object, error) {
	if err := rejectAuthorityArguments(args); err != nil {
		return nil, fmt.Errorf("MCP %w", err)
	}
	i := slices.IndexFunc(catalog, func(t tool) bool { return t.name == name })
	if i < 0 {
		return nil, errors.New("unknown browser tool")
	}
	spec := catalog[i]
	for key := range args {
		if _, ok := spec.fields[key]; !ok {
			return nil, fmt.Errorf("unsupported %s field %q", name, key)
		}
	}
	for _, key := range spec.required {
		if key == "workflow_version" {
			continue
		}
		if key == "assertions" || key == "steps" {
			if list, _ := args[key].([]any); len(list) == 0 {
				return nil, fmt.Errorf("%s must be a non-empty array", key)
			}
		} else if value, _ := args[key].(string); strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%s is required", key)
		}
	}
	path := spec.path
	body := maps.Clone(args)
	if _, ok := spec.fields["session_id"]; ok {
		id := args["session_id"].(string)
		if !browserinteraction.ValidSessionID(id) {
			return nil, errors.New("invalid browser session ID")
		}
		if _, ok := spec.fields["workflow_id"]; ok {
			var err error
			path, err = workflowPath(path, body)
			if err != nil {
				return nil, err
			}
		}
		if project, ok := body["project_id"]; ok {
			if value, _ := project.(string); strings.TrimSpace(value) == "" {
				return nil, errors.New("project_id cannot be blank")
			}
		}
		path = "/browser/sessions/" + id + "/" + path
		delete(body, "session_id")
	}
	switch name {
	case "browser_screenshot":
		target, err := screenshotTarget(ctx, args["url"].(string), "", "")
		if err != nil {
			return nil, err
		}
		dimensions := make([]int, 2)
		for i, key := range []string{"width", "height"} {
			if raw, ok := args[key]; ok {
				n, valid := raw.(float64)
				if !valid || n < 1 || n > 4096 || n != float64(int(n)) {
					return nil, errors.New("screenshot dimensions must be positive integers")
				}
				dimensions[i] = int(n)
			}
		}
		data, err := b.screenshot(ctx, target, dimensions[0], dimensions[1])
		if err != nil {
			return nil, err
		}
		return browserclient.MCPResult(data)
	case "browser_capabilities":
		var required []string
		if raw, ok := args["required"]; ok {
			list, ok := raw.([]any)
			if !ok {
				return nil, errors.New("required must be an array")
			}
			for _, value := range list {
				item, ok := value.(string)
				if !ok || item == "" {
					return nil, errors.New("required entries must be strings")
				}
				required = append(required, item)
			}
		}
		path += "?required=" + url.QueryEscape(strings.Join(required, ","))
	case "browser_attach_shared":
		value := args["shared_tab"].(string)
		id, err := uuid.Parse(value)
		if err != nil || len(value) != 36 || id == uuid.Nil {
			return nil, errors.New("expected a shared tab UUID")
		}
		if b.resolveConsole == nil {
			return nil, errors.New("Web Console unavailable")
		}
		client := *b.client
		client.Jar = nil
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		session, err := connectChrome(ctx, &client, b.resolveConsole, b.token, "", id.String())
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(session)
		if err != nil {
			return nil, err
		}
		return browserclient.MCPResult(encoded)
	case "browser_open":
		backend, _ := body["backend"].(string)
		if backend == "auto" {
			delete(body, "backend")
			backend = ""
		}
		if backend == "" && b.resolveConsole != nil {
			startURL, _ := args["start_url"].(string)
			if availability, probeErr := probeChrome(ctx, b.client, b.resolveConsole, b.token); probeErr == nil && availability.Available {
				session, connectErr := connectChrome(ctx, b.client, b.resolveConsole, b.token, startURL, "")
				if connectErr != nil {
					return nil, connectErr
				}
				action, actionErr := b.request(ctx, http.MethodPost, "/browser/sessions/"+session.SessionID+"/task", map[string]string{"operation": "navigate", "url": startURL})
				if actionErr != nil {
					return nil, actionErr
				}
				var outcome struct {
					SessionID string `json:"session_id"`
					Outcome   struct {
						Success bool `json:"success"`
					} `json:"outcome"`
				}
				if json.Unmarshal(action, &outcome) != nil || outcome.SessionID != session.SessionID || !outcome.Outcome.Success {
					return nil, errors.New("Chrome navigation was not confirmed by Device Control")
				}
				encoded, err := json.Marshal(session)
				if err != nil {
					return nil, err
				}
				return browserclient.MCPResult(encoded)
			}
		}
	case "browser_act":
		if !slices.Contains(operations, args["operation"].(string)) {
			return nil, errors.New("unsupported browser operation")
		}
	}
	var payload any
	if spec.method == "POST" {
		payload = body
	}
	data, err := b.request(ctx, spec.method, path, payload)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		data = []byte(`{"closed":true}`)
	}
	return browserclient.MCPResult(data)
}

func rejectAuthorityArguments(value any) error {
	blocked := map[string]struct{}{
		"permissionref": {}, "permissionprofile": {}, "profile": {}, "profileref": {}, "profileid": {},
		"identityprofile": {}, "identitytoken": {}, "grantreceipt": {}, "browsergrantreceipt": {},
		"credential": {}, "credentialid": {}, "credentials": {}, "cdpendpoint": {},
		"executablepath": {}, "userdatadir": {},
	}
	switch current := value.(type) {
	case map[string]any:
		for key, nested := range current {
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			if _, denied := blocked[normalized]; denied {
				return fmt.Errorf("arguments cannot supply browser authority or execution field %q", key)
			}
			if err := rejectAuthorityArguments(nested); err != nil {
				return err
			}
		}
	case []any:
		for _, nested := range current {
			if err := rejectAuthorityArguments(nested); err != nil {
				return err
			}
		}
	}
	return nil
}
