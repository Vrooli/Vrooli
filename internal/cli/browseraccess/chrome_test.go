package browseraccess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChromeOpenAutoPrefersAvailableChrome(t *testing.T) {
	var probe, connect, navigate, managed int
	console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Identity-Token") != "identity" {
			t.Error("missing identity")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/browser/hosts/agent":
			probe++
			io.WriteString(w, `{"available":true,"mode":"user_attached","reused":false}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/hosts/agent":
			connect++
			io.WriteString(w, `{"session_id":"chrome-1","mode":"user_attached","reused":false}`)
		default:
			t.Errorf("unexpected console request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer console.Close()
	bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/browser/sessions/chrome-1/task":
			navigate++
			io.WriteString(w, `{"session_id":"chrome-1","outcome":{"success":true}}`)
		case "/api/v1/browser/sessions":
			managed++
			io.WriteString(w, `{"session_id":"managed-1"}`)
		default:
			t.Errorf("unexpected Device Control request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer bas.Close()
	env := map[string]string{"VROOLI_AGENT_IDENTITY_TOKEN": "identity", "VROOLI_BROWSER_GRANT_RECEIPT": "grant", "DEVICE_CONTROL_API_BASE_URL": bas.URL}
	var out strings.Builder
	h := Handler(Config{Stdout: &out, Client: bas.Client(), LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }, ResolveConsole: func(context.Context) (string, error) { return console.URL, nil }})
	if err := h(context.Background(), []string{"open", "--start-url", "https://example.org"}); err != nil {
		t.Fatal(err)
	}
	if probe != 1 || connect != 1 || navigate != 1 || managed != 0 {
		t.Fatalf("probe=%d connect=%d navigate=%d managed=%d", probe, connect, navigate, managed)
	}
	if !strings.Contains(out.String(), `"session_id":"chrome-1"`) {
		t.Fatalf("output = %s", out.String())
	}
}

func TestChromeOpenAutoFallsBackToManagedWhenChromeUnavailable(t *testing.T) {
	var connect, managed int
	console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/browser/hosts/agent" {
			t.Errorf("unexpected console request %s %s", r.Method, r.URL.Path)
			return
		}
		io.WriteString(w, `{"available":false,"reason":"chrome_offline"}`)
	}))
	defer console.Close()
	bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/browser/hosts/agent" {
			connect++
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/sessions" {
			t.Errorf("unexpected Device Control request %s %s", r.Method, r.URL.Path)
			return
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["backend"] != nil || body["start_url"] != "https://example.org" {
			t.Errorf("open body = %#v", body)
		}
		managed++
		io.WriteString(w, `{"session_id":"managed-1"}`)
	}))
	defer bas.Close()
	env := map[string]string{"VROOLI_AGENT_IDENTITY_TOKEN": "identity", "VROOLI_BROWSER_GRANT_RECEIPT": "grant", "DEVICE_CONTROL_API_BASE_URL": bas.URL}
	var out strings.Builder
	h := Handler(Config{Stdout: &out, Client: bas.Client(), LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }, ResolveConsole: func(context.Context) (string, error) { return console.URL, nil }})
	if err := h(context.Background(), []string{"open", "--start-url", "https://example.org"}); err != nil {
		t.Fatal(err)
	}
	if connect != 0 || managed != 1 {
		t.Fatalf("connect=%d managed=%d", connect, managed)
	}
}

func TestChromeOpenWithoutStartURL(t *testing.T) {
	console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/browser/hosts/agent" || r.Method != "POST" || r.Header.Get("X-Agent-Identity-Token") != "identity" {
			t.Error("unexpected conversation request")
		}
		io.WriteString(w, `{"session_id":"s1","mode":"user_attached","reused":false}`)
	}))
	defer console.Close()
	env := map[string]string{
		"VROOLI_AGENT_IDENTITY_TOKEN":  "identity",
		"VROOLI_BROWSER_GRANT_RECEIPT": "grant",
		"DEVICE_CONTROL_API_BASE_URL":  console.URL,
	}
	var out strings.Builder
	h := Handler(Config{Stdout: &out, Client: console.Client(), LookupEnv: func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}, ResolveConsole: func(context.Context) (string, error) { return console.URL, nil }})
	if err := h(context.Background(), []string{"open", "--backend", "chrome"}); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != `{"session_id":"s1","mode":"user_attached","reused":false}` {
		t.Fatalf("unexpected result %s", out.String())
	}
	if err := h(context.Background(), []string{"open", "--backend", "managed"}); err == nil || !strings.Contains(err.Error(), "open requires --start-url") {
		t.Fatalf("non-chrome open without start URL was accepted: %v", err)
	}
}

func TestChromeOpen(t *testing.T) {
	for _, tc := range []struct{ name, url, expected string }{
		{"success", "https://example.org", ""},
		{"offline", "https://example.org", "chrome_offline"},
		{"pending", "https://example.org", "Retry only after the person approves and shares the intended tab"},
		{"redirect", "https://example.org", "HTTP 307"},
		{"bad session", "https://example.org", "did not confirm"},
		{"failed action", "https://example.org", "not confirmed"},
		{"invalid", "file:///test", "absolute HTTP"},
		{"userinfo", "https://user:secret@example.org", "absolute HTTP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.name != "success" && tc.name != "failed action" {
					t.Error("unexpected Device Control request")
				}
				var task map[string]string
				if r.URL.Path != "/api/v1/browser/sessions/s1/task" || r.Method != "POST" || r.Header.Get("X-Agent-Identity-Token") != "identity" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "grant" || json.NewDecoder(r.Body).Decode(&task) != nil || len(task) != 2 || task["operation"] != "navigate" || task["url"] != tc.url {
					t.Error("invalid task")
				}
				if tc.name == "failed action" {
					io.WriteString(w, `{"session_id":"s1","outcome":{"success":false}}`)
					return
				}
				io.WriteString(w, `{"session_id":"s1","outcome":{"success":true},"extra":"grant"}`)
			}))
			defer bas.Close()
			console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/api/v1/browser/hosts/agent" || r.Method != "POST" || r.Header.Get("X-Agent-Identity-Token") != "identity" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "" || string(data) != "{}" {
					t.Error("unexpected console request")
				}
				switch tc.name {
				case "pending":
					w.WriteHeader(409)
					io.WriteString(w, `{"error":"chrome_opt_in_required","approval_pending":true,"detail":"identity"}`)
				case "offline":
					w.WriteHeader(409)
					io.WriteString(w, `{"error":"chrome_offline","detail":"identity"}`)
				case "redirect":
					http.Redirect(w, r, bas.URL, 307)
				case "bad session":
					io.WriteString(w, `{"session_id":"..","mode":"user_attached"}`)
				default:
					io.WriteString(w, `{"session_id":"s1","mode":"user_attached","reused":true,"extra":"identity"}`)
				}
			}))
			defer console.Close()
			env := map[string]string{"VROOLI_AGENT_IDENTITY_TOKEN": "identity", "VROOLI_BROWSER_GRANT_RECEIPT": "grant", "DEVICE_CONTROL_API_BASE_URL": bas.URL}
			var out strings.Builder
			h := Handler(Config{Stdout: &out, Client: console.Client(), LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }, ResolveConsole: func(context.Context) (string, error) {
				if tc.expected == "absolute HTTP" {
					t.Fatal("discovery before URL validation")
				}
				return console.URL, nil
			}})
			err := h(context.Background(), []string{"open", "--backend", "chrome", "--start-url", tc.url})
			if tc.expected != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expected) || strings.Contains(err.Error(), "identity") || out.Len() != 0 {
					t.Fatalf("unexpected result %v %s", err, out.String())
				}
			} else if err != nil || strings.TrimSpace(out.String()) != `{"session_id":"s1","mode":"user_attached","reused":true}` {
				t.Fatalf("unexpected result %v %s", err, out.String())
			}
		})
	}
}

func TestBrowserHandlerUsesCurrentResolvedIdentityToken(t *testing.T) {
	var gotToken string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Agent-Identity-Token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"granted_backend":"managed","required":["observe"],"modes":[]}`)
	}))
	defer server.Close()
	env := map[string]string{
		"VROOLI_AGENT_IDENTITY_TOKEN":  "stale-env-token",
		"VROOLI_BROWSER_GRANT_RECEIPT": "grant",
		"DEVICE_CONTROL_API_BASE_URL":  server.URL,
	}
	var out strings.Builder
	h := Handler(Config{
		Stdout: &out, Client: server.Client(),
		LookupEnv: func(key string) (string, bool) { value, ok := env[key]; return value, ok },
		ResolveToken: func(context.Context) (string, error) {
			return "fresh-broker-token", nil
		},
	})
	if err := h(context.Background(), []string{"capabilities"}); err != nil {
		t.Fatal(err)
	}
	if gotToken != "fresh-broker-token" {
		t.Fatalf("resolved token = %q, want fresh broker identity", gotToken)
	}
}

func TestOpenExactSharedChromeTab(t *testing.T) {
	const id = "d8f00353-a125-40e4-bbdb-2ea7d7c3c536"
	calls := 0
	console := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/api/v1/browser/hosts/agent" || string(data) != `{"shared_tab":"`+id+`"}` || r.Header.Get("X-Agent-Identity-Token") != "identity" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "" {
			t.Errorf("unexpected request %s %s %s", r.Method, r.URL, data)
		}
		if calls == 1 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if calls == 2 {
			io.WriteString(w, `{"session_id":"other","mode":"user_attached"}`)
			return
		}
		io.WriteString(w, `{"shared_tab":"`+id+`","session_id":"exact","mode":"user_attached","reused":true}`)
	}))
	defer console.Close()
	env := map[string]string{"VROOLI_AGENT_IDENTITY_TOKEN": "identity", "VROOLI_BROWSER_GRANT_RECEIPT": "grant", "DEVICE_CONTROL_API_BASE_URL": console.URL}
	var out strings.Builder
	h := Handler(Config{Stdout: &out, Client: console.Client(), LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok }, ResolveConsole: func(context.Context) (string, error) { return console.URL, nil }})
	ctx := context.Background()
	args := []string{"open", "--backend", "chrome", "--shared-tab", id}
	for _, invalid := range [][]string{append(args, "--start-url", "https://example.org"), {"open", "--shared-tab", id}, {"open", "--backend", "chrome", "--shared-tab="}, {"open", "--backend", "chrome", "--shared-tab", "bad"}} {
		if h(ctx, invalid) == nil {
			t.Errorf("accepted %v", invalid)
		}
	}
	if calls != 0 {
		t.Fatal("invalid flags reached the host")
	}
	if h(ctx, args) == nil || calls != 1 {
		t.Fatal("missing share should fail without fallback")
	}
	if h(ctx, args) == nil || calls != 2 || out.Len() != 0 {
		t.Fatal("unconfirmed share should fail without exposing another session")
	}
	if err := h(ctx, args); err != nil || calls != 3 || !strings.Contains(out.String(), `"session_id":"exact"`) {
		t.Fatalf("open failed %v %s", err, out.String())
	}
}
