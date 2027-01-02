package mcpcatalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPublicServersRequireExactDefinitions(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.PublicToolServer("gsc"); ok {
		t.Fatal("private server exposed")
	}
	s, ok := c.PublicToolServer("firecrawl")
	if !ok {
		t.Fatal("expected public server")
	}
	for _, change := range []func(*Server){
		func(s *Server) { s.Enabled = false },
		func(s *Server) { s.AllowPublicCalls = false },
		func(s *Server) { s.ID = "custom" },
		func(s *Server) { s.Headers = map[string]string{"Authorization": "private"} },
		func(s *Server) { s.URL = "https://example.invalid" },
		func(s *Server) { s.ExpectedTools = []string{"other"} },
	} {
		copy := s
		change(&copy)
		catalog := Catalog{Servers: []Server{copy}}
		if _, ok := catalog.PublicToolServer(copy.ID); ok {
			t.Fatal("local override admitted")
		}
		if _, err := catalog.OpenPublicTools(t.Context(), copy.ID); err == nil {
			t.Fatal("local override contacted")
		}
	}
}

func TestPublicDiscoveryAndCall(t *testing.T) {
	for _, mode := range []string{"ok", "changed", "destructive", "error", "redirect", "malformed"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID, Method string
					Params     struct {
						Name      string
						Arguments map[string]string
					}
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("invalid request")
					return
				}
				if req.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "session" || r.Header.Get("Mcp-Protocol-Version") != legacyProtocolVersion) {
					t.Error("missing negotiated headers")
				}
				var result any
				switch req.Method {
				case "initialize":
					w.Header().Set("Mcp-Session-Id", "session")
					result = map[string]string{"protocolVersion": legacyProtocolVersion}
				case "notifications/initialized":
					w.WriteHeader(202)
					return
				case "tools/list":
					name := "search"
					if mode == "changed" {
						name = "new_search"
					}
					result = map[string]any{"tools": []any{map[string]any{"name": name, "annotations": map[string]bool{"destructiveHint": mode == "destructive"}, "inputSchema": map[string]any{"type": "object", "required": []string{"query"}}}}}
				case "tools/call":
					calls.Add(1)
					if req.Params.Name != "search" || req.Params.Arguments["query"] != "example" {
						t.Error("wrong tool input")
					}
					if mode == "redirect" {
						http.Redirect(w, r, "/other", 307)
						return
					}
					result = map[string]any{"isError": mode == "error", "content": []any{map[string]string{"type": "text", "text": "provider reply"}}, "_meta": "private"}
					if mode == "malformed" {
						result = map[string]string{"bad": "private"}
					}
				default:
					t.Error("unexpected method")
					return
				}
				writeProbeHTTPMessage(w, "text/event-stream", map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			}))
			defer server.Close()
			rpc, err := newHTTPProbeRPC(Server{URL: server.URL, Transport: "http"})
			if err != nil {
				t.Fatal(err)
			}
			session, err := discoverPublic(t.Context(), rpc, []string{"search"})
			if err != nil || len(session.Tools) != 1 || session.MatchesExpected != (mode != "changed") {
				t.Fatal("discovery failed", err)
			}
			if session.CanCall("search") != (mode != "changed" && mode != "destructive") || session.CanCall("unlisted") || calls.Load() != 0 {
				t.Fatal("preparation did not respect discovery policy")
			}
			for _, input := range []string{"null", "[]", "{}", strings.Repeat(" ", MaxPublicInput+1)} {
				if _, err := session.Call(t.Context(), "search", json.RawMessage(input)); err == nil {
					t.Error("invalid input accepted")
				}
			}
			input := json.RawMessage(`{"query":"example"}`)
			if _, err := session.Call(t.Context(), "other", input); err == nil || calls.Load() != 0 {
				t.Fatal("contacted provider before validation")
			}
			got, err := session.Call(t.Context(), "search", input)
			if mode == "ok" {
				if err != nil || !strings.Contains(string(got), "provider reply") || strings.Contains(string(got), "private") {
					t.Fatal("incorrect result", err)
				}
			} else if err == nil || got != nil || strings.Contains(err.Error(), "provider reply") {
				t.Fatal("failure exposed upstream data")
			}
			if _, err := session.Call(t.Context(), "search", input); err == nil {
				t.Error("session reused")
			}
			want := int32(1)
			if mode == "changed" || mode == "destructive" {
				want = 0
			}
			if calls.Load() != want {
				t.Errorf("expected %d calls, got %d", want, calls.Load())
			}
		})
	}
}

func TestMissingPublicArgumentDiagnostic(t *testing.T) {
	for _, field := range []string{"objective", "unsafe\nmessage", strings.Repeat("x", 65)} {
		s := PublicSession{allowed: map[string][]string{"scrape": {"url", field}}}
		_, err := s.Call(t.Context(), "scrape", json.RawMessage(`{"url":"private-value"}`))
		if err == nil || strings.Contains(err.Error(), field) != (field == "objective") || strings.Contains(err.Error(), "private-value") || s.called.Load() {
			t.Fatalf("unexpected validation error %v", err)
		}
	}
}

func TestFilteredPublicToolBoundary(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"huggingface-hub", "firecrawl-docs", "tavily-docs", "langchain-docs"} {
		s, ok := c.PublicToolServer(id)
		if !ok || len(s.ExcludedTools) == 0 || len(s.ExpectedTools) != 1 {
			t.Fatal(id)
		}
		session := PublicSession{allowed: map[string][]string{}}
		for _, name := range s.inventory() {
			session.allowed[name] = nil
			session.Tools = append(session.Tools, PublicTool{Name: name})
		}
		session.restrictPublic(s)
		if len(session.Tools) != 1 || session.Tools[0].Name != s.ExpectedTools[0] || len(session.allowed) != 1 {
			t.Fatal(id)
		}
		for _, blocked := range s.ExcludedTools {
			if _, err := session.Call(t.Context(), blocked, json.RawMessage("{}")); err == nil {
				t.Fatal(blocked)
			}
		}
		for _, render := range []func([]Server) ([]byte, error){RenderClaudeConfig, RenderCodexConfig} {
			config, err := render([]Server{s})
			if err != nil || strings.Contains(string(config), s.URL) || !strings.Contains(string(config), `"integration-hub"`) || !strings.Contains(string(config), `"serve"`) {
				t.Fatal(string(config), err)
			}
			altered := s
			altered.URL = "https://example.org/"
			if _, err = render([]Server{altered}); err == nil {
				t.Fatal("modified definition accepted")
			}
		}
	}
}

func TestHubSelectionPin(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.Lookup("vrooli-hub")
	if !ok || !s.ReviewedHub() {
		t.Fatal("review public catalog before changing the hub digest")
	}
	for _, client := range []string{"claude", "codex"} {
		p, err := c.ResolveSelection(client, []string{s.ID})
		if err != nil || !strings.Contains(string(p.Config), s.Args[3]) {
			t.Fatal(client, err)
		}
	}
	s.Args = []string{"mcp", "hub", "--account", "firecrawl-oauth"}
	if _, err := RenderCodexConfig([]Server{s}); err == nil {
		t.Fatal("account substitution")
	}
	if _, err := RenderClaudeConfig([]Server{s}); err == nil {
		t.Fatal("account substitution")
	}
}
