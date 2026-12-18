package mcpcatalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
)

func TestProbeHTTPStreamableSessionListsToolsWithoutCallingTools(t *testing.T) {
	for _, responseType := range []string{"application/json", "text/event-stream"} {
		t.Run(responseType, func(t *testing.T) {
			var toolCalls atomic.Int32
			var listCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.Header.Get("Accept") != "application/json, text/event-stream" {
					t.Errorf("unexpected request method/accept: %s %q", r.Method, r.Header.Get("Accept"))
				}
				var request struct {
					ID     string         `json:"id"`
					Method string         `json:"method"`
					Params map[string]any `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode MCP request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch request.Method {
				case "initialize":
					if r.Header.Get("Mcp-Session-Id") != "" {
						t.Error("initialize unexpectedly carried a session ID")
					}
					w.Header().Set("Mcp-Session-Id", "fixture-session")
					writeProbeHTTPMessage(w, responseType, map[string]any{
						"jsonrpc": "2.0", "id": request.ID,
						"result": map[string]any{
							"protocolVersion": "2025-03-26",
							"capabilities":    map[string]any{"tools": map[string]any{}},
							"serverInfo":      map[string]string{"name": "fixture", "version": "1"},
						},
					})
				case "notifications/initialized":
					if r.Header.Get("Mcp-Session-Id") != "fixture-session" || r.Header.Get("Mcp-Protocol-Version") != "2025-03-26" {
						t.Errorf("notification missed negotiated headers: %v", r.Header)
					}
					w.WriteHeader(http.StatusAccepted)
				case "tools/list":
					listCalls.Add(1)
					if r.Header.Get("Mcp-Session-Id") != "fixture-session" || r.Header.Get("Mcp-Protocol-Version") != "2025-03-26" {
						t.Errorf("tools/list missed negotiated headers: %v", r.Header)
					}
					if cursor, _ := request.Params["cursor"].(string); cursor == "next" {
						writeProbeHTTPMessage(w, responseType, map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": map[string]any{"tools": []any{map[string]string{"name": "fixture-tool"}}}})
					} else {
						writeProbeHTTPMessage(w, responseType, map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": map[string]any{"tools": []any{}, "nextCursor": "next"}})
					}
				case "tools/call":
					toolCalls.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
				default:
					t.Errorf("unexpected MCP method %q", request.Method)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer server.Close()

			result, err := ProbeHTTP(t.Context(), Server{ID: "fixture", Transport: "http", URL: server.URL})
			if err != nil {
				t.Fatalf("HTTP probe failed: %v", err)
			}
			if result.ProtocolVersion != "2025-03-26" || result.ToolCount != 1 {
				t.Fatalf("unexpected probe result: %+v", result)
			}
			if len(result.ToolNames) != 1 || result.ToolNames[0] != "fixture-tool" {
				t.Fatalf("unexpected tool names: %+v", result.ToolNames)
			}
			if listCalls.Load() != 2 || toolCalls.Load() != 0 {
				t.Fatalf("list calls=%d tool calls=%d", listCalls.Load(), toolCalls.Load())
			}
		})
	}
}

func TestProbeHTTPExpandsCredentialReferencesAndRefusesRedirects(t *testing.T) {
	t.Setenv("VROOLI_TEST_MCP_TOKEN", "secret-token")
	t.Setenv("VROOLI_TEST_MCP_QUERY", "query-secret")
	var redirected atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer second.Close()
	secondURL, err := url.Parse(second.URL)
	if err != nil {
		t.Fatal(err)
	}
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-token" || r.URL.Query().Get("api_key") != "query-secret" {
			t.Errorf("credential references not resolved: authorization=%q query=%q", r.Header.Get("Authorization"), r.URL.Query().Get("api_key"))
		}
		http.Redirect(w, r, secondURL.String(), http.StatusFound)
	}))
	defer first.Close()

	result, err := ProbeHTTP(t.Context(), Server{
		ID: "fixture", Transport: "http", URL: first.URL + "?api_key=${VROOLI_TEST_MCP_QUERY}",
		Headers: map[string]string{"Authorization": "Bearer ${VROOLI_TEST_MCP_TOKEN}"},
	})
	if err == nil || result.ToolCount != 0 {
		t.Fatalf("redirect should not produce a successful probe: result=%+v err=%v", result, err)
	}
	if redirected.Load() != 0 {
		t.Fatal("probe followed a redirect and sent configured credentials to another host")
	}
}

func TestProbeHTTPRejectsMissingCredentialReferencesWithoutSending(t *testing.T) {
	const envName = "VROOLI_TEST_MCP_MISSING"
	previous, existed := os.LookupEnv(envName)
	_ = os.Unsetenv(envName)
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(envName, previous)
		} else {
			_ = os.Unsetenv(envName)
		}
	})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	_, err := ProbeHTTP(t.Context(), Server{ID: "fixture", Transport: "http", URL: server.URL, Headers: map[string]string{"Authorization": "Bearer ${" + envName + "}"}})
	if !errors.Is(err, errProbeStart) {
		t.Fatalf("expected missing credential reference error, got %v", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("endpoint was contacted with a missing credential: requests=%d", requests.Load())
	}
}

func TestProbeHTTPRejectsEmptyCredentialReferencesWithoutSending(t *testing.T) {
	const envName = "VROOLI_TEST_MCP_EMPTY"
	t.Setenv(envName, " \t")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	tests := []struct {
		name   string
		server Server
	}{
		{
			name: "header",
			server: Server{ID: "fixture", Transport: "http", URL: server.URL,
				Headers: map[string]string{"Authorization": "Bearer ${" + envName + "}"}},
		},
		{
			name:   "query",
			server: Server{ID: "fixture", Transport: "http", URL: server.URL + "?api_key=${" + envName + "}"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := ProbeHTTP(t.Context(), test.server)
			if !errors.Is(err, errProbeStart) {
				t.Fatalf("expected empty credential reference error, got %v", err)
			}
		})
	}
	if requests.Load() != 0 {
		t.Fatalf("endpoint was contacted with an empty credential: requests=%d", requests.Load())
	}
}

func writeProbeHTTPMessage(w http.ResponseWriter, contentType string, message any) {
	data, _ := json.Marshal(message)
	writeProbeHTTPRaw(w, contentType, data)
}

func writeProbeHTTPRaw(w http.ResponseWriter, contentType string, data []byte) {
	if contentType == "text/event-stream" {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}
