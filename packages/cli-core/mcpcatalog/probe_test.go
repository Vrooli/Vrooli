package mcpcatalog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProbeStdioModern(t *testing.T) {
	result, requests := runProbeFixture(t, "modern", 3*time.Second)
	if result.ProtocolVersion != modernProtocolVersion || result.ToolCount != 2 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if strings.Join(result.ToolNames, ",") != "hidden-tool-1,hidden-tool-2" {
		t.Fatalf("tool names = %v", result.ToolNames)
	}
	if len(requests) != 2 || requests[0]["method"] != "server/discover" || requests[1]["method"] != "tools/list" {
		t.Fatalf("unexpected requests: %#v", requests)
	}
	params, ok := requests[1]["params"].(map[string]any)
	meta, _ := params["_meta"].(map[string]any)
	if !ok || meta["io.modelcontextprotocol/protocolVersion"] != modernProtocolVersion || meta["io.modelcontextprotocol/clientInfo"] == nil || meta["io.modelcontextprotocol/clientCapabilities"] == nil {
		t.Fatalf("modern tools/list omitted request metadata: %#v", requests[1])
	}
	assertNoToolCall(t, requests)
}

func TestProbeStdioLegacyFallbackAndPagination(t *testing.T) {
	result, requests := runProbeFixture(t, "legacy", 3*time.Second)
	if result.ProtocolVersion != legacyProtocolVersion || result.ToolCount != 3 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if strings.Join(result.ToolNames, ",") != "hidden-tool-1,hidden-tool-2,hidden-tool-3" {
		t.Fatalf("tool names = %v", result.ToolNames)
	}
	methods := requestMethods(requests)
	want := []string{"server/discover", "initialize", "notifications/initialized", "tools/list", "tools/list"}
	if strings.Join(methods, ",") != strings.Join(want, ",") {
		t.Fatalf("methods = %v, want %v", methods, want)
	}
	assertNoToolCall(t, requests)
}

func TestProbeStdioFallsBackWhenDiscoveryReportsOnlyLegacy(t *testing.T) {
	result, requests := runProbeFixture(t, "mismatch", 3*time.Second)
	if result.ProtocolVersion != legacyProtocolVersion {
		t.Fatalf("protocol = %s, want legacy fallback", result.ProtocolVersion)
	}
	if got := strings.Join(requestMethods(requests), ","); got != "server/discover,initialize,notifications/initialized,tools/list" {
		t.Fatalf("methods = %s, want discovery then legacy lifecycle", got)
	}
}

func TestProbeStdioHonorsNegotiatedOlderLegacyVersion(t *testing.T) {
	result, _ := runProbeFixture(t, "legacy-older", 3*time.Second)
	if result.ProtocolVersion != "2025-06-18" {
		t.Fatalf("protocol = %s, want server-negotiated legacy version", result.ProtocolVersion)
	}
}

func TestProbeStdioRejectsMalformedAndNoisyStdout(t *testing.T) {
	for _, mode := range []string{"malformed", "noisy"} {
		t.Run(mode, func(t *testing.T) {
			_, err := callProbe(t, mode, 3*time.Second)
			if err == nil || !strings.Contains(err.Error(), "MCP server") {
				t.Fatalf("error = %v, want safe protocol error", err)
			}
			if strings.Contains(err.Error(), "secret-output") {
				t.Fatalf("error leaked server output: %v", err)
			}
		})
	}
}

func TestProbeStdioJSONRPCErrorDoesNotLeakDetails(t *testing.T) {
	_, err := callProbe(t, "rpc-error", 3*time.Second)
	if !errors.Is(err, errProbeRPC) || strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestProbeStdioTimeoutAndEarlyExit(t *testing.T) {
	_, err := callProbe(t, "hang", 40*time.Millisecond)
	if !errors.Is(err, errProbeTimeout) {
		t.Fatalf("timeout error = %v", err)
	}
	_, err = callProbe(t, "early-exit", 3*time.Second)
	if !errors.Is(err, errProbeExit) {
		t.Fatalf("early exit error = %v", err)
	}
}

func TestProbeStdioRequiresStdio(t *testing.T) {
	_, err := ProbeStdio(context.Background(), Server{Transport: "http"})
	if !errors.Is(err, errProbeStdioRequired) {
		t.Fatalf("error = %v", err)
	}
}

func runProbeFixture(t *testing.T, mode string, timeout time.Duration) (ProbeResult, []map[string]any) {
	t.Helper()
	result, err := callProbe(t, mode, timeout)
	if err != nil {
		t.Fatalf("ProbeStdio(%s): %v", mode, err)
	}
	data, err := os.ReadFile(os.Getenv("MCP_PROBE_REQUEST_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var request map[string]any
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, request)
	}
	return result, requests
}

func callProbe(t *testing.T, mode string, timeout time.Duration) (ProbeResult, error) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "requests.jsonl")
	t.Setenv("MCP_PROBE_REQUEST_LOG", logPath)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return ProbeStdio(ctx, Server{
		ID: "fixture", Transport: "stdio", Command: os.Args[0],
		Args: []string{"-test.run=TestProbeHelperProcess"},
		Env:  map[string]string{"MCP_PROBE_HELPER": mode, "MCP_PROBE_REQUEST_LOG": "${MCP_PROBE_REQUEST_LOG}"},
	})
}

// TestProbeHelperProcess is re-executed as a deliberately tiny fake MCP server.
func TestProbeHelperProcess(t *testing.T) {
	mode := os.Getenv("MCP_PROBE_HELPER")
	if mode == "" {
		return
	}
	if len(os.Args) == 0 || !strings.HasSuffix(os.Args[0], filepath.Base(os.Args[0])) {
		t.Fatalf("unexpected helper invocation")
	}
	log, err := os.OpenFile(os.Getenv("MCP_PROBE_REQUEST_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(2)
	}
	defer log.Close()
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var request map[string]any
		if json.Unmarshal(line, &request) != nil {
			os.Exit(3)
		}
		_, _ = log.Write(append(line, '\n'))
		method, _ := request["method"].(string)
		id, hasID := request["id"]
		if !hasID {
			continue
		}
		switch mode {
		case "hang":
			time.Sleep(time.Second)
			return
		case "early-exit":
			os.Exit(0)
		case "malformed":
			_, _ = os.Stdout.WriteString("not-json\n")
			return
		case "noisy":
			_, _ = os.Stdout.WriteString("secret-output\n")
			return
		}
		if method == "server/discover" {
			if mode == "legacy" || mode == "legacy-older" {
				writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": "unknown"}})
			} else if mode == "mismatch" {
				writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32022, "message": "unsupported", "data": map[string]any{"supported": []string{"2025-11-25"}}}})
			} else {
				writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"resultType": "complete", "supportedVersions": []string{modernProtocolVersion}}})
			}
		} else if method == "initialize" {
			version := legacyProtocolVersion
			if mode == "legacy-older" {
				version = "2025-06-18"
			}
			writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"protocolVersion": version, "capabilities": map[string]any{}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}})
		} else if method == "tools/list" {
			if mode == "rpc-error" {
				writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": "private detail"}})
			} else {
				params, _ := request["params"].(map[string]any)
				if params["cursor"] == "next" {
					writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"tools": []any{map[string]any{"name": "hidden-tool-3", "inputSchema": map[string]any{}}}}})
				} else if mode == "legacy" {
					writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"tools": []any{map[string]any{"name": "hidden-tool-1"}, map[string]any{"name": "hidden-tool-2"}}, "nextCursor": "next"}})
				} else {
					writeFixtureMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"tools": []any{map[string]any{"name": "hidden-tool-1"}, map[string]any{"name": "hidden-tool-2"}}}})
				}
			}
		} else if method == "tools/call" {
			os.Exit(4)
		}
	}
}

func writeFixtureMessage(message any) {
	data, _ := json.Marshal(message)
	_, _ = os.Stdout.Write(append(data, '\n'))
}

func requestMethods(requests []map[string]any) []string {
	methods := make([]string, 0, len(requests))
	for _, request := range requests {
		method, _ := request["method"].(string)
		methods = append(methods, method)
	}
	return methods
}

func assertNoToolCall(t *testing.T, requests []map[string]any) {
	t.Helper()
	for _, request := range requests {
		if request["method"] == "tools/call" {
			t.Fatal("probe emitted tools/call")
		}
	}
}

func TestProbeEnvironmentIsScopedToTheServer(t *testing.T) {
	t.Setenv("CF_ACCESS_JWT_ASSERTION", "owner-only")
	t.Setenv("UNRELATED_API_KEY", "unrelated")
	t.Setenv("GSC_TOKEN_FILE", "credential-location")
	t.Setenv("FIXTURE_INPUT", "parent")
	s := Server{Env: map[string]string{"FIXTURE_INPUT": "override", "EXPLICIT": "${FIXTURE_INPUT}"}}
	for _, declared := range []bool{false, true} {
		if declared {
			s.Auth.CredentialFiles = []CredentialFileProbe{{Environment: "GSC_TOKEN_FILE"}}
		}
		env, err := probeEnvironment(s)
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]string{}
		for _, entry := range env {
			k, v, _ := strings.Cut(entry, "=")
			values[k] = v
		}
		if values["EXPLICIT"] != "parent" || values["FIXTURE_INPUT"] != "override" || values["PATH"] == "" || (values["GSC_TOKEN_FILE"] != "") != declared {
			t.Fatal("missing or incorrect probe environment")
		}
		if values["CF_ACCESS_JWT_ASSERTION"] != "" || values["UNRELATED_API_KEY"] != "" {
			t.Fatal("unrelated credential inherited")
		}
	}
}
