package mcpcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
)

// PublicBuiltins returns only untouched, enabled definitions eligible for
// keyless discovery. Custom endpoints, auth and stdio stay outside this path.
func (c Catalog) PublicBuiltins() ([]Server, error) {
	builtin, err := Load("")
	if err != nil {
		return nil, err
	}
	var servers []Server
	for _, s := range builtin.Servers {
		if !s.Enabled || s.Transport != "http" || !strings.HasPrefix(s.URL, "https://") || s.Auth.Required || len(s.Auth.CredentialFiles)+len(s.Headers)+len(s.Env) != 0 {
			continue
		}
		if current, ok := c.Lookup(s.ID); ok && reflect.DeepEqual(current, s) {
			servers = append(servers, s)
		}
	}
	return servers, nil
}

// PublicToolServer checks the manifest's explicit direct-call opt-in. New
// catalog additions remain denied by default and must still be unchanged,
// enabled, keyless HTTP built-ins before they can receive tool inputs.
func (c Catalog) PublicToolServer(id string) (Server, bool) {
	servers, err := c.PublicBuiltins()
	if err != nil {
		return Server{}, false
	}
	for _, s := range servers {
		if s.ID == id && s.AllowPublicCalls && len(s.ExpectedTools) > 0 {
			return s, true
		}
	}
	return Server{}, false
}

type PublicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations *struct {
		Destructive bool `json:"destructiveHint"`
	} `json:"annotations,omitempty"`
}

// PublicSession holds one negotiated HTTP session. Only the summary is
// suitable for a local probe receipt. Never persist tool inputs or results.
type PublicSession struct {
	rpc             probeRPC
	called          atomic.Bool
	outcome         atomic.Pointer[publicCall]
	allowed         map[string][]string
	Tools           []PublicTool
	Observation     ProbeResult
	MatchesExpected bool
}

func (c Catalog) OpenPublicTools(ctx context.Context, id string) (*PublicSession, error) {
	s, ok := c.PublicToolServer(id)
	if !ok {
		return nil, errors.New("requires an enabled, unchanged public MCP built-in")
	}
	rpc, err := newHTTPProbeRPC(s)
	if err != nil {
		return nil, err
	}
	return discoverPublic(ctx, rpc, s.ExpectedTools)
}

func discoverPublic(ctx context.Context, rpc probeRPC, expected []string) (*PublicSession, error) {
	version, err := initializeLegacy(ctx, rpc)
	if err != nil {
		return nil, err
	}
	session := &PublicSession{rpc: rpc, allowed: map[string][]string{}}
	size := 0
	result, err := visitTools(ctx, rpc, version, func(raw json.RawMessage) error {
		size += len(raw)
		if size > maxProbeHTTPResponseBytes {
			return errProbeOutput
		}
		var t PublicTool
		if json.Unmarshal(raw, &t) != nil || len(t.InputSchema) == 0 || t.InputSchema[0] != '{' {
			return errProbeProtocol
		}
		session.Tools = append(session.Tools, t)
		return nil
	})
	if err != nil {
		return nil, err
	}
	session.Observation = result
	extra, missing := CompareToolNames(expected, result.ToolNames)
	session.MatchesExpected = len(extra) == 0 && len(missing) == 0
	if session.MatchesExpected {
		for _, t := range session.Tools {
			if t.Annotations == nil || !t.Annotations.Destructive {
				var schema struct {
					Required []string `json:"required"`
				}
				if json.Unmarshal(t.InputSchema, &schema) != nil {
					return nil, errProbeProtocol
				}
				session.allowed[t.Name] = schema.Required
			}
		}
	}
	return session, nil
}

const MaxPublicInput = 64 << 10

// Call sends one explicit tool request on the discovery session. Never retry
// a call or turn remote error content into trusted diagnostics.
func (s *PublicSession) Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	required, ok := s.allowed[name]
	if !ok {
		return nil, errors.New("tool unavailable or tool list changed, review the current MCP tools")
	}
	var object map[string]json.RawMessage
	if len(args) > MaxPublicInput || json.Unmarshal(args, &object) != nil || object == nil {
		return nil, errors.New("expected one JSON argument object up to 64 KiB")
	}
	for _, field := range required {
		if _, ok := object[field]; !ok {
			return nil, errors.New("required argument missing, inspect the tool input schema")
		}
	}
	if !s.called.CompareAndSwap(false, true) {
		return nil, errors.New("MCP session already used")
	}
	call := &publicCall{name: name, state: "failed"}
	defer s.outcome.Store(call)
	response, err := s.rpc.request(ctx, "tools-call-1", "tools/call", map[string]any{"name": name, "arguments": object}, false)
	if err != nil {
		return nil, err
	}
	var result struct {
		IsError    bool                       `json:"isError"`
		Content    []json.RawMessage          `json:"content"`
		Structured map[string]json.RawMessage `json:"structuredContent,omitempty"`
	}
	if json.Unmarshal(response.Result, &result) != nil || result.IsError || result.Content == nil {
		return nil, errors.New("MCP tool failed or returned malformed content, check the input schema and provider limits")
	}
	data, err := json.Marshal(result)
	if err == nil {
		call.state = "succeeded"
	}
	return data, err
}
