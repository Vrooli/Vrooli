package mcpcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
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
	session, err := discoverPublic(ctx, rpc, s.inventory())
	if err == nil && len(s.ExcludedTools) > 0 {
		session.restrictPublic(s)
	}
	return session, err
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

// Schema names are untrusted. Only display short identifiers in diagnostics.
var publicArgumentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)

// Call sends one explicit tool request on the discovery session. Never retry
// a call or turn remote error content into trusted diagnostics.
func (s *PublicSession) Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if err := s.ValidateInput(name, args); err != nil {
		return nil, err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(args, &object); err != nil {
		return nil, errors.New("invalid argument object")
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

func (s Server) inventory() []string {
	if len(s.ExcludedTools) == 0 {
		return s.ExpectedTools
	}
	return append(append([]string(nil), s.ExpectedTools...), s.ExcludedTools...)
}
func (s Server) ReviewedPublic() bool {
	c, err := accountBuiltins()
	if err != nil {
		return false
	}
	trusted, ok := c.Lookup(s.ID)
	return ok && s.Enabled && s.Transport == "http" && s.AllowPublicCalls && !s.Auth.Required && len(s.Headers) == 0 && reflect.DeepEqual(s, trusted)
}
func (s Server) AllowsPublicTool(name string) bool {
	return containsString(s.ExpectedTools, name) && s.ReviewedPublic()
}
func (session *PublicSession) restrictPublic(s Server) {
	tools := session.Tools[:0]
	for _, tool := range session.Tools {
		if _, ok := session.allowed[tool.Name]; ok && s.AllowsPublicTool(tool.Name) {
			tools = append(tools, tool)
		} else {
			delete(session.allowed, tool.Name)
		}
	}
	session.Tools = tools
}
func (s Server) OpenReviewedPublic(ctx context.Context) (*PublicSession, error) {
	if !s.ReviewedPublic() {
		return nil, errors.New("unreviewed public server")
	}
	c, err := accountBuiltins()
	if err != nil {
		return nil, err
	}
	return c.OpenPublicTools(ctx, s.ID)
}

// CanCall reports whether discovery and local policy permit this tool in
// the current session. It makes no request and cannot prove account access.
func (s *PublicSession) CanCall(name string) bool {
	_, ok := s.allowed[name]
	return ok && !s.called.Load()
}

// ReviewedHub pins the whole public catalog in the selection definition.
// Local disables may narrow the runtime surface but cannot expand it.
func (s Server) ReviewedHub() bool {
	if s.ID != "vrooli-hub" || !s.Enabled || len(s.Args) != 4 {
		return false
	}
	c, err := accountBuiltins()
	if err != nil {
		return false
	}
	trusted, ok := c.Lookup(s.ID)
	if !ok || !reflect.DeepEqual(s, trusted) {
		return false
	}
	var routes []Server
	for _, candidate := range c.Servers {
		if candidate.ReviewedPublic() {
			routes = append(routes, candidate)
		}
	}
	digest, err := Digest(routes)
	return err == nil && digest == s.Args[3]
}
