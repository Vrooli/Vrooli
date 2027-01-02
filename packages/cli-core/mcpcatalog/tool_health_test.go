package mcpcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type healthRPC struct{ fail bool }

func (r healthRPC) notify(context.Context, string) error { return nil }
func (r healthRPC) request(_ context.Context, _ string, method string, _ any, _ bool) (probeResponse, error) {
	var result string
	switch method {
	case "initialize":
		result = `{"protocolVersion":"2025-11-25"}`
	case "tools/list":
		result = `{"tools":[{"name":"firecrawl_search","inputSchema":{"type":"object","required":["query"],"description":"fixture-private"}},{"name":"firecrawl_scrape","inputSchema":{"type":"object"}},{"name":"firecrawl_parse","inputSchema":{"type":"object"}}]}`
	case "tools/call":
		if r.fail {
			return probeResponse{}, errors.New("fixture-private failure")
		}
		result = `{"content":[{"type":"text","text":"fixture-private response"}]}`
	default:
		return probeResponse{}, errors.New("unknown method")
	}
	return probeResponse{Result: json.RawMessage(result)}, nil
}

func TestPublicCallEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.PublicToolServer("firecrawl")
	if !ok {
		t.Fatal("missing server")
	}
	at := time.Unix(1700000000, 0).UTC()
	open := func(fail bool) *PublicSession {
		t.Helper()
		session, err := discoverPublic(t.Context(), healthRPC{fail}, s.ExpectedTools)
		if err != nil {
			t.Fatal(err)
		}
		if err := SavePublicDiscovery(path, s, session, at); err != nil {
			t.Fatal(err)
		}
		return session
	}
	check := func(want string) {
		t.Helper()
		rows, err := c.ToolHealth(path, s.ID, at)
		if err != nil || len(rows) != 3 {
			t.Fatal(rows, err)
		}
		for _, row := range rows {
			if row.Name == "firecrawl_search" {
				if row.State != want || (row.CheckedAt == "") != (want == "not_called") {
					t.Fatalf("want %s got %+v", want, row)
				}
			} else if row.State != "not_called" {
				t.Fatalf("unrelated tool changed: %+v", row)
			}
		}
	}
	attempt := func(session *PublicSession, query string, fail bool) {
		t.Helper()
		_, err := session.Call(t.Context(), "firecrawl_search", json.RawMessage(query))
		if (err != nil) != fail {
			t.Fatalf("call outcome %v", err)
		}
		if err := session.SaveCallReceipt(path, s, at); err != nil {
			t.Fatal(err)
		}
	}
	const input = `{"query":"fixture-private query"}`
	session := open(true)
	check("not_called")
	attempt(session, input, true)
	check("failed")
	session = open(false)
	check("failed")
	attempt(session, `{}`, true)
	check("failed")
	attempt(session, input, false)
	check("succeeded")
	session = open(false)
	session.Tools[0].InputSchema = json.RawMessage(`{ "description":"fixture-private", "required":["query"], "type":"object" }`)
	if err := SavePublicDiscovery(path, s, session, at); err != nil {
		t.Fatal(err)
	}
	check("succeeded")
	session.Tools[0].InputSchema = json.RawMessage(`{"type":"object","required":["query","objective"]}`)
	if err := SavePublicDiscovery(path, s, session, at); err != nil {
		t.Fatal(err)
	}
	check("schema_changed")
	session.Tools[0].Annotations = &struct {
		Destructive bool `json:"destructiveHint"`
	}{true}
	if err := SavePublicDiscovery(path, s, session, at); err != nil {
		t.Fatal(err)
	}
	check("blocked")
	open(false)
	at = at.Add(25 * time.Hour)
	open(false)
	check("stale")
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "tool-health", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || strings.Contains(string(b), "fixture-private") || strings.Contains(string(b), "https://") {
			t.Fatal("receipt leaked data")
		}
		info, err := os.Stat(f)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal("unsafe permissions")
		}
	}
	if err := os.WriteFile(files[0], []byte(`{"state":"succeeded"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ToolHealth(path, s.ID, at); err == nil {
		t.Fatal("corrupt evidence accepted")
	}
}
