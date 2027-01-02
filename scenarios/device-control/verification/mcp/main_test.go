package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestOwnerProtocolAndClosedToolSet(t *testing.T) {
	a, err := newAdapter("", 0)
	if err != nil {
		t.Fatal(err)
	}
	requests := `{"jsonrpc":"2.0","method":"tools/list","id":1}
{"jsonrpc":"2.0","method":"initialize","id":2,"params":{"protocolVersion":"2025-11-25"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","method":"tools/list","id":3}
{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"website-verification","arguments":{"url":"http://127.0.0.1","profile":"standard"}}}
{"jsonrpc":"2.0","method":"tools/call","id":5,"params":{"name":"website-verification-accept","arguments":{}}}
`
	var responses bytes.Buffer
	if err := a.serve(t.Context(), strings.NewReader(requests), &responses); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(responses.String()), "\n")
	if len(lines) != 5 {
		t.Fatal("unexpected protocol replies")
	}
	for i, line := range lines {
		var reply struct {
			Error  json.RawMessage `json:"error"`
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
				Version string `json:"protocolVersion"`
				Failed  bool   `json:"isError"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &reply) != nil {
			t.Fatal("invalid protocol response")
		}
		switch i {
		case 0:
			if reply.Error == nil {
				t.Fatal("premature discovery")
			}
		case 1:
			if reply.Result.Version != "2025-11-25" {
				t.Fatal("legacy client could not initialize")
			}
		case 2:
			if len(reply.Result.Tools) != 3 || reply.Result.Tools[0].Name != tool || reply.Result.Tools[1].Name != readTool || reply.Result.Tools[2].Name != repeatTool {
				t.Fatal("unexpected local tool set")
			}
		case 4:
			if reply.Error == nil {
				t.Fatal("unlisted tool was dispatched")
			}
		default:
			if !reply.Result.Failed {
				t.Fatal("unsupported request succeeded")
			}
		}
	}
}

func TestSandboxLoopbackAndBudget(t *testing.T) {
	for _, candidate := range []string{"https://127.0.0.1:443", "http://127.0.0.1:80/path", "http://localhost:80", "http://0.0.0.0:80", "http://127.0.0.1:80?x", "http://user@127.0.0.1:80", "http://example.com:80", "http://127.0.0.1:0"} {
		if _, err := newAdapter(candidate, 100); err == nil {
			t.Errorf("accepted %s", candidate)
		}
	}
	in := contract.Input{URL: "fixture://healthy", Profile: "standard"}
	capacity := `{"status":"ready","available":1,"slots":2}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == orderPath+"/recover" && r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != "GET" || r.URL.Path != orderPath+"/availability" || r.Header.Get("Authorization") != "" {
			t.Error("sandbox budget was exceeded")
		}
		w.Header().Set("Content-Type", jsonType)
		fmt.Fprintf(w, `{"offer_id":"website-verification","offer_version":1,"amount_minor":100,"currency":"USD","mode":"sandbox","capacity":%s}`, capacity)
	}))
	defer s.Close()
	for _, cap := range []int64{0, 99, 100} {
		a, err := newAdapter(s.URL, cap)
		if err != nil {
			t.Fatal(err)
		}
		if cap == 0 && (len(a.tools()) != 1 || a.tools()[0]["name"] != quoteTool) {
			t.Fatal("zero-budget service must expose only the quote")
		}
		if cap == 100 {
			capacity = `{"status":"busy","available":0,"slots":2}`
		}
		if q, err := a.quote(t.Context()); err != nil || q.Amount != 100 || (q.Capacity.Status == "busy") != (cap == 100) {
			t.Fatalf("wrong sandbox discovery: %+v, %v", q, err)
		}
		if _, err := a.checkout(t.Context(), in, "safe"); err == nil {
			t.Fatal("busy or above-ceiling order authorized")
		}
		if cap == 100 {
			var readiness bytes.Buffer
			if err := a.ready(t.Context(), &readiness); err == nil || !strings.Contains(readiness.String(), `"status":"BUSY"`) {
				t.Fatal("busy worker advertised checkout readiness")
			}
		}
		if _, err := a.accept(t.Context(), "missing", ""); err == nil {
			t.Fatal("unissued order accepted")
		}
	}
}

func TestServiceClientHasNoImplicitLocalAuthority(t *testing.T) {
	for _, origin := range []string{"http://127.0.0.1", "https://127.0.0.1", "https://localhost", "https://service.local", "https://example.com:8443", "https://buyer@example.com", "https://example.com/path"} {
		if _, err := configure(t.Context(), true, origin, "", "", "", 0); err == nil {
			t.Errorf("accepted service origin %s", origin)
		}
	}
	a, err := configure(t.Context(), true, "", "", "", "", 0)
	if err != nil || !a.service || a.client != nil || a.ready(t.Context(), &bytes.Buffer{}) == nil {
		t.Fatal("unconfigured client must allow only offline discovery")
	}
	dir := t.TempDir()
	input, out := filepath.Join(dir, "check.json"), filepath.Join(dir, "result")
	if err := os.WriteFile(input, []byte(`{"url":"fixture://healthy","profile":"standard"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if code, err := a.ci(t.Context(), input, "check", out, "", &bytes.Buffer{}); code != exitIncomplete || err != errNoService {
		t.Fatalf("missing service was mistaken for a checkout problem: %d %v", code, err)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("unconfigured client reserved the CI output directory")
	}
	if _, err := a.run(t.Context(), contract.Input{URL: "fixture://healthy", Profile: "standard"}, "check"); err != errNoService {
		t.Fatal("unconfigured MCP requested a budget")
	}
}

func TestBuyerProofNeverFollowsRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("redirect forwarded a buyer proof") }))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	a, err := newAdapter(origin.URL, 100)
	if err != nil {
		t.Fatal(err)
	}
	secret := a.derive("buyer", "key")
	if len(secret) != 64 || secret == a.derive("buyer", "another") {
		t.Fatal("proof not unique to order")
	}
	_, err = a.request(t.Context(), "POST", orderPath, nil, secret, jsonType, 4096)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("buyer proof was exposed")
	}
}

func newAdapter(origin string, cap int64) (*adapter, error) {
	return configure(context.Background(), false, "", origin, "", "", cap)
}

// Importing the service principal into the report contract transitively
// linked Bridge RPCs and every generated descriptor into the portable CLI.
func TestStandaloneClientDependencyBoundary(t *testing.T) {
	build, ok := debug.ReadBuildInfo()
	if !ok || len(build.Deps) == 0 {
		t.Fatal("client module inventory unavailable")
	}
	for _, m := range build.Deps {
		if m.Path == "github.com/vrooli/vrooli/packages/proto" || m.Path == "connectrpc.com/connect" {
			t.Fatalf("standalone client links %s through a server dependency", m.Path)
		}
	}
}
