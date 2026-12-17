package browseraccess

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ServeMCP provides a persistent stdio MCP adapter over the same BAS HTTP
// session broker. It is a client transport only; it never owns a browser.
func ServeMCP(ctx context.Context, input io.Reader, output io.Writer, baseURL, identityToken, grantReceipt string, client *http.Client) error {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.TrimSpace(identityToken) == "" {
		return missingBrowserContext("VROOLI_AGENT_IDENTITY_TOKEN")
	}
	if strings.TrimSpace(grantReceipt) == "" {
		return missingBrowserContext("VROOLI_BROWSER_GRANT_RECEIPT")
	}
	if baseURL == "" {
		return missingBrowserContext("BAS_BROWSER_API_URL")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed == nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return errors.New("BAS_BROWSER_API_URL must be absolute http(s)")
	}

	if client == nil {
		client = &http.Client{}
	}
	server := &mcpBrowser{baseURL: baseURL, token: identityToken, grant: grantReceipt, client: client}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 2<<20)
	writer := bufio.NewWriter(output)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		var request struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			if err := writeMCP(writer, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "invalid JSON-RPC request"}}); err != nil {
				return err
			}
			continue
		}
		if len(request.ID) == 0 {
			if request.Method == "notifications/initialized" {
				continue
			}
			continue
		}
		var result any
		var callErr error
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}}, "serverInfo": map[string]any{"name": "vrooli-browser", "version": "1"}}
		case "ping":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": browserTools()}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				callErr = fmt.Errorf("invalid tools/call params: %w", err)
			} else {
				result, callErr = server.call(ctx, params.Name, params.Arguments)
			}
		default:
			callErr = fmt.Errorf("unsupported MCP method %q", request.Method)
		}
		response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
		if callErr != nil {
			response["error"] = map[string]any{"code": -32000, "message": callErr.Error()}
		} else {
			response["result"] = result
		}
		if err := writeMCP(writer, response); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}

type mcpBrowser struct {
	baseURL, token, grant string
	client                *http.Client
}

func browserTools() []map[string]any {
	return []map[string]any{
		{"name": "browser_capabilities", "description": "Read the current Agent Manager permission profile and per-backend capability/identity negotiation before opening a browser session", "inputSchema": schema(map[string]any{"required": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}, nil)},
		{"name": "browser_open", "description": "Open a session under the Agent Manager run's trusted permission profile", "inputSchema": schema(map[string]any{"start_url": map[string]any{"type": "string"}, "backend": map[string]any{"type": "string"}, "reuse_mode": map[string]any{"type": "string"}}, []string{"start_url"})},
		{"name": "browser_observe", "description": "Observe an authorized existing session", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}}, []string{"session_id"})},
		{"name": "browser_act", "description": "Run one typed navigate, click, or input instruction on an authorized session", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}, "instruction": map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "object", "properties": map[string]any{"type": map[string]any{"type": "string", "enum": []string{"ACTION_TYPE_NAVIGATE", "ACTION_TYPE_CLICK", "ACTION_TYPE_INPUT"}}, "navigate": map[string]any{"type": "object"}, "click": map[string]any{"type": "object"}, "input": map[string]any{"type": "object"}}, "required": []string{"type"}}}}, "target_url": map[string]any{"type": "string"}}, []string{"session_id", "instruction"})},
		{"name": "browser_trace", "description": "Read authorized trace history", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}}, []string{"session_id"})},
		{"name": "browser_draft_trace", "description": "Compile a deterministic unsaved workflow draft from the current authorized session trace; does not persist a project workflow", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}, "description": map[string]any{"type": "string"}, "assertions": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}}, []string{"session_id", "name", "assertions"})},
		{"name": "browser_promote_trace", "description": "Request project-scoped trace promotion; project_id is an intent and BAS requires an independent owner scope receipt", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}, "project_id": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"}, "assertions": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}}, []string{"session_id", "project_id", "name", "assertions"})},
		{"name": "browser_close", "description": "Close an authorized broker session", "inputSchema": schema(map[string]any{"session_id": map[string]any{"type": "string"}}, []string{"session_id"})},
	}
}

func schema(properties map[string]any, required []string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func (b *mcpBrowser) call(ctx context.Context, name string, args map[string]any) (any, error) {
	if err := rejectAuthorityArguments(args); err != nil {
		return nil, fmt.Errorf("MCP %w", err)
	}
	path, method := "", http.MethodPost
	var body any
	str := func(key string) (string, error) {
		v, ok := args[key].(string)
		if !ok || strings.TrimSpace(v) == "" {
			return "", fmt.Errorf("%s is required", key)
		}
		return v, nil
	}
	switch name {
	case "browser_capabilities":
		required, _ := args["required"].([]any)
		values := make([]string, 0, len(required))
		for _, v := range required {
			s, ok := v.(string)
			if !ok {
				return nil, errors.New("required entries must be strings")
			}
			values = append(values, s)
		}
		path = "/browser/capabilities/profile?required=" + url.QueryEscape(strings.Join(values, ","))
		method = http.MethodGet
	case "browser_open":
		if _, supplied := args["permission_ref"]; supplied {
			return nil, errors.New("permission_ref is derived from trusted Agent Manager run context and cannot be supplied by the MCP caller")
		}
		startURL, err := str("start_url")
		if err != nil {
			return nil, err
		}
		// The Broker derives the profile from authenticated Agent Manager run
		// context. The MCP caller can select a URL and backend, never a profile.
		body = map[string]any{"start_url": startURL, "backend": args["backend"], "reuse_mode": args["reuse_mode"]}
		path = "/browser/sessions"
	case "browser_observe", "browser_act", "browser_trace", "browser_draft_trace", "browser_promote_trace", "browser_close":
		sessionID, err := str("session_id")
		if err != nil {
			return nil, err
		}
		path = "/browser/sessions/" + url.PathEscape(sessionID)
		switch name {
		case "browser_observe":
			path += "/observe"
			body = map[string]any{}
		case "browser_act":
			instruction, ok := args["instruction"].(map[string]any)
			if !ok {
				return nil, errors.New("instruction must be a typed BAS object")
			}
			task, err := mcpTaskFromInstruction(instruction, args["target_url"])
			if err != nil {
				return nil, err
			}
			body = task
			path += "/task"
		case "browser_trace":
			path += "/trace"
			method = http.MethodGet
		case "browser_draft_trace":
			for key := range args {
				if key != "session_id" && key != "name" && key != "description" && key != "assertions" {
					return nil, fmt.Errorf("unsupported browser_draft_trace field %q", key)
				}
			}
			flowName, err := str("name")
			if err != nil {
				return nil, err
			}
			assertions, ok := args["assertions"].([]any)
			if !ok || len(assertions) == 0 {
				return nil, errors.New("assertions must be a non-empty typed assertion array")
			}
			description := ""
			if value, present := args["description"]; present {
				var valid bool
				description, valid = value.(string)
				if !valid {
					return nil, errors.New("description must be a string")
				}
			}
			body = map[string]any{"name": flowName, "description": description, "assertions": assertions}
			path += "/trace/draft"
		case "browser_promote_trace":
			projectID, err := str("project_id")
			if err != nil {
				return nil, err
			}
			flowName, err := str("name")
			if err != nil {
				return nil, err
			}
			assertions, ok := args["assertions"].([]any)
			if !ok || len(assertions) == 0 {
				return nil, errors.New("assertions must be a non-empty typed assertion array")
			}
			// Project ID selects the requested destination only. BAS independently
			// verifies project scope from trusted run context before persistence.
			body = map[string]any{"project_id": projectID, "name": flowName, "assertions": assertions}
			path += "/trace/promote"
		case "browser_close":
			path += "/close"
			body = map[string]any{}
		}
	default:
		return nil, fmt.Errorf("unknown browser tool %q", name)
	}
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, b.baseURL+path, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Agent-Identity-Token", b.token)
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", b.grant)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Do not reflect upstream bodies into tool errors: owner error pages may
		// contain sensitive run/profile metadata or hostile content.
		return nil, fmt.Errorf("BAS browser request returned HTTP %d", resp.StatusCode)
	}
	if len(data) == 0 {
		return map[string]any{"closed": true}, nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	safeData, err := json.Marshal(redactAuthorityFields(value))
	if err != nil {
		return nil, err
	}
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(safeData)}}}, nil
}

// mcpTaskFromInstruction accepts the canonical proto-JSON action oneof for
// only the operations supported by the existing Broker task contract. It
// converts that typed instruction into the existing safe REST task shape;
// callers never send compiled Go interface fields, scripts or CDP data.
func mcpTaskFromInstruction(instruction map[string]any, targetURL any) (map[string]any, error) {
	for key := range instruction {
		if key != "index" && key != "node_id" && key != "action" {
			return nil, fmt.Errorf("unsupported MCP instruction field %q", key)
		}
	}
	action, ok := instruction["action"].(map[string]any)
	if !ok {
		return nil, errors.New("instruction.action must be a typed BAS action")
	}
	for key := range action {
		if key != "type" && key != "navigate" && key != "click" && key != "input" {
			return nil, fmt.Errorf("unsupported MCP action field %q", key)
		}
	}
	typeName, ok := action["type"].(string)
	if !ok {
		return nil, errors.New("instruction.action.type is required")
	}
	task := map[string]any{}
	switch typeName {
	case "ACTION_TYPE_NAVIGATE":
		params, ok := action["navigate"].(map[string]any)
		if !ok || len(params) != 1 {
			return nil, errors.New("navigate action requires only a typed navigate payload")
		}
		urlValue, ok := params["url"].(string)
		if !ok || strings.TrimSpace(urlValue) == "" || targetURL != nil && targetURL != urlValue {
			return nil, errors.New("navigate action URL must match target_url when supplied")
		}
		task["operation"], task["url"] = "navigate", urlValue
	case "ACTION_TYPE_CLICK":
		params, ok := action["click"].(map[string]any)
		if !ok || len(params) != 1 {
			return nil, errors.New("click action requires only a selector")
		}
		selector, ok := params["selector"].(string)
		if !ok || strings.TrimSpace(selector) == "" || targetURL != nil {
			return nil, errors.New("click action requires selector and no target_url")
		}
		task["operation"], task["selector"] = "click", selector
	case "ACTION_TYPE_INPUT":
		params, ok := action["input"].(map[string]any)
		if !ok {
			return nil, errors.New("input action requires a typed input payload")
		}
		for key := range params {
			if key != "selector" && key != "value" && key != "clearFirst" && key != "clear_first" {
				return nil, fmt.Errorf("unsupported MCP input field %q", key)
			}
		}
		selector, ok := params["selector"].(string)
		if !ok || strings.TrimSpace(selector) == "" || targetURL != nil {
			return nil, errors.New("input action requires selector and no target_url")
		}
		value, _ := params["value"].(string)
		clearFirst, _ := params["clearFirst"].(bool)
		if raw, exists := params["clear_first"]; exists {
			clearFirst, _ = raw.(bool)
		}
		operation := "type"
		if clearFirst {
			operation = "fill"
		}
		task["operation"], task["selector"], task["value"] = operation, selector, value
	default:
		return nil, fmt.Errorf("unsupported typed MCP action %q", typeName)
	}
	return task, nil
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

func redactAuthorityFields(value any) any {
	blocked := map[string]struct{}{
		"permissionref": {}, "permissionprofile": {}, "profile": {}, "profileref": {}, "profileid": {},
		"identityprofile": {}, "identityevidence": {}, "identitytoken": {}, "grantreceipt": {},
		"browsergrantreceipt": {}, "credential": {}, "credentialid": {}, "credentials": {},
	}
	switch current := value.(type) {
	case map[string]any:
		for key, nested := range current {
			normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(key))
			if _, denied := blocked[normalized]; denied {
				delete(current, key)
				continue
			}
			current[key] = redactAuthorityFields(nested)
		}
		return current
	case []any:
		for index := range current {
			current[index] = redactAuthorityFields(current[index])
		}
		return current
	default:
		return value
	}
}

func writeMCP(w *bufio.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err = w.Write(data); err != nil {
		return err
	}
	if err = w.WriteByte('\n'); err != nil {
		return err
	}
	return w.Flush()
}
